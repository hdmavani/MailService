package email

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/hdmavani/MailService/internal/parser"
)

// AssignThread puts a stored message in its conversation: the thread of any
// message it refers to (In-Reply-To, References), of any message that refers
// to it (a reply that arrived first), or of another copy of the same message.
// When it links threads that were apart, they become one. A message with no
// relatives starts a thread of its own, named by its ID.
func (r *Repository) AssignThread(ctx context.Context, id, messageID string, refs []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// A long References header lists the oldest ancestors first; the last
	// ones are enough to find the conversation, and a cap keeps a crafted
	// header from joining every thread it can name
	if len(refs) > maxRefs {
		refs = refs[len(refs)-maxRefs:]
	}
	norm := make([]string, 0, len(refs))
	for _, ref := range refs {
		if n := parser.NormalizeMessageID(ref); n != "" {
			norm = append(norm, n)
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO email_refs (email_id, ref) VALUES (?, ?)`, id, n); err != nil {
				return fmt.Errorf("failed to save references: %w", err)
			}
		}
	}

	found := map[string]bool{}
	collect := func(query string, args ...any) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("failed to find thread: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				return err
			}
			found[t] = true
		}
		return rows.Err()
	}

	// Message-IDs are stored as their header had them, usually "<id>"
	forms := func(ids []string) []any {
		out := make([]any, 0, 2*len(ids))
		for _, n := range ids {
			out = append(out, n, strings.Trim(n, "<>"))
		}
		return out
	}

	// The messages this one answers
	if len(norm) > 0 {
		args := forms(norm)
		if err := collect(`SELECT DISTINCT thread_id FROM emails
			WHERE thread_id <> '' AND message_id IN (`+placeholders(len(args))+`)`, args...); err != nil {
			return err
		}
	}
	if own := parser.NormalizeMessageID(messageID); own != "" {
		// Replies that came first
		if err := collect(`SELECT DISTINCT e.thread_id FROM email_refs x JOIN emails e ON e.id = x.email_id
			WHERE x.ref = ? AND e.thread_id <> '' AND e.id <> ?`, own, id); err != nil {
			return err
		}
		// Other copies: the sent copy and the received one, or one message
		// delivered to two inboxes here
		args := append(forms([]string{own}), id)
		if err := collect(`SELECT DISTINCT thread_id FROM emails
			WHERE thread_id <> '' AND message_id IN (?, ?) AND id <> ?`, args...); err != nil {
			return err
		}
	}

	thread := id
	if len(found) > 0 {
		// Keep the smallest name (any works; this one is deterministic)
		thread = ""
		for t := range found {
			if thread == "" || t < thread {
				thread = t
			}
		}
		for t := range found {
			if t != thread {
				if _, err := tx.ExecContext(ctx, `UPDATE emails SET thread_id = ? WHERE thread_id = ?`, thread, t); err != nil {
					return fmt.Errorf("failed to join threads: %w", err)
				}
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE emails SET thread_id = ? WHERE id = ?`, thread, id); err != nil {
		return fmt.Errorf("failed to set thread: %w", err)
	}
	return tx.Commit()
}

// maxRefs is how many of a message's references are used to thread it
const maxRefs = 20

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// BackfillThreads assigns threads to messages stored before conversations
// existed (or whose assignment failed), oldest first so originals come before
// replies. refsOf reads a message's Message-ID and references back from its
// .eml file. Returns how many were assigned.
func (r *Repository) BackfillThreads(ctx context.Context, refsOf func(filePath string) (messageID string, refs []string, err error)) (int, error) {
	type pending struct{ id, messageID, path string }
	done := 0
	for {
		rows, err := r.db.QueryContext(ctx,
			`SELECT id, message_id, file_path FROM emails WHERE thread_id = '' ORDER BY received_at LIMIT 500`)
		if err != nil {
			return done, fmt.Errorf("failed to list messages without a thread: %w", err)
		}
		var batch []pending
		for rows.Next() {
			var p pending
			if err := rows.Scan(&p.id, &p.messageID, &p.path); err != nil {
				rows.Close()
				return done, err
			}
			batch = append(batch, p)
		}
		rows.Close()
		if len(batch) == 0 {
			return done, nil
		}
		for _, p := range batch {
			if ctx.Err() != nil {
				return done, ctx.Err()
			}
			messageID, refs, err := refsOf(p.path)
			if err != nil || messageID == "" {
				// The file is gone or unreadable: thread it by what the
				// database knows, so it isn't tried again forever
				messageID, refs = p.messageID, nil
			}
			if err := r.AssignThread(ctx, p.id, messageID, refs); err != nil {
				return done, err
			}
			done++
		}
	}
}

// Thread lists the messages in a conversation the viewer may read, oldest
// first, leaving out drafts and (unless include is one of them) the trash
func (r *Repository) Thread(ctx context.Context, threadID, include string, v Viewer) ([]*Email, error) {
	if threadID == "" {
		return nil, nil
	}
	from := ` FROM emails e WHERE e.thread_id = ? AND e.mailbox <> 'drafts' AND (` + notDeleted + ` OR e.id = ?)`
	args := []any{threadID, include}
	if !v.All {
		from += ` AND e.owner_id = ?`
		args = append(args, v.UserID)
	}
	return r.query(ctx, from+` ORDER BY e.received_at`, v.UserID, args)
}

// threadCounts fills ThreadCount and ThreadUnread for listed messages: how
// many messages of each one's conversation the viewer can read (outside the
// trash and drafts), and how many of them are unread
func (r *Repository) threadCounts(ctx context.Context, emails []*Email, v Viewer, ownerID string) error {
	byThread := map[string][]*Email{}
	ids := []any{}
	for _, e := range emails {
		if e.ThreadID == "" {
			continue
		}
		if _, ok := byThread[e.ThreadID]; !ok {
			ids = append(ids, e.ThreadID)
		}
		byThread[e.ThreadID] = append(byThread[e.ThreadID], e)
	}
	if len(ids) == 0 {
		return nil
	}
	query := `SELECT e.thread_id, COUNT(*), SUM(CASE WHEN ` + notRead + ` THEN 1 ELSE 0 END) FROM emails e
		WHERE e.thread_id IN (` + placeholders(len(ids)) + `) AND e.mailbox <> 'drafts' AND ` + notDeleted
	args := ids
	switch {
	case !v.All:
		query += ` AND e.owner_id = ?`
		args = append(args, v.UserID)
	case ownerID != "":
		query += ` AND e.owner_id = ?`
		args = append(args, ownerID)
	}
	rows, err := r.db.QueryContext(ctx, query+` GROUP BY e.thread_id`, args...)
	if err != nil {
		return fmt.Errorf("failed to count threads: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		var n int
		var unread sql.NullInt64
		if err := rows.Scan(&t, &n, &unread); err != nil {
			return err
		}
		for _, e := range byThread[t] {
			e.ThreadCount = n
			e.ThreadUnread = int(unread.Int64)
		}
	}
	return rows.Err()
}
