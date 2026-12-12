package email

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/search"
)

// Repository handles email metadata database operations
type Repository struct {
	db *sql.DB
}

// parseTime tries to parse time from string using multiple formats
// storedTimeLayout is how times are written to the database: UTC, fixed
// width, so sorting the column as text sorts by time. Mixed offsets
// ("14:45 +0530" next to "09:54 +0000") would sort by each sender's clock.
const storedTimeLayout = "2006-01-02T15:04:05.000000000Z"

// formatTime renders t for storage
func formatTime(t time.Time) string {
	return t.UTC().Format(storedTimeLayout)
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	// Go's time.String() adds a monotonic clock reading (" m=+0.020317460")
	// to times from time.Now(); older versions stored that text as is
	if i := strings.Index(s, " m="); i > 0 {
		s = s[:i]
	}
	// Try RFC3339
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	// Try standard SQLite layout (2006-01-02 15:04:05)
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t
	}
	// Try the legacy format seen in DB (2006-01-02 15:04:05 -0700 -0700)
	// It seems to be Go's default String() format which is "2006-01-02 15:04:05.999999999 -0700 MST"
	// The sample was "2026-01-10 00:20:16 -0600 -0600" (MST is -0600?)
	if t, err := time.Parse("2006-01-02 15:04:05 -0700 -0700", s); err == nil {
		return t
	}
	// Try basic space separated
	if t, err := time.Parse("2006-01-02 15:04:05 -0700 MST", s); err == nil {
		return t
	}

	return time.Time{}
}

// NewRepository creates a new email repository
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// Insert stores email metadata in the database
func (r *Repository) Insert(ctx context.Context, email *Email) error {
	// Serialize recipients and flags as JSON
	recipientsJSON, err := json.Marshal(email.Recipients)
	if err != nil {
		return fmt.Errorf("failed to marshal recipients: %w", err)
	}

	flagsJSON, err := json.Marshal(email.Flags)
	if err != nil {
		return fmt.Errorf("failed to marshal flags: %w", err)
	}

	// Insert domain logic removed: Domains must be pre-configured and validated by inbound handler.
	// The inbound handler already checks if the domain exists before verifying HMAC.

	// Insert email
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO emails (
			id, owner_id, domain, mailbox, message_id, upstream_message_id, sender, recipients,
			subject, received_at, file_path, size_bytes, flags, send_at, deleted_at, code
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		email.ID,
		email.OwnerID,
		email.Domain,
		email.Mailbox,
		email.MessageID,
		email.UpstreamMessageID,
		email.Sender,
		string(recipientsJSON),
		email.Subject,
		formatTime(email.ReceivedAt),
		email.FilePath,
		email.SizeBytes,
		string(flagsJSON),
		sendAtUnix(email.SendAt),
		insertedDeletedAt(email.Flags), // a rule can file arriving mail straight into the trash
		email.Code,
	)

	if err != nil {
		return fmt.Errorf("failed to insert email: %w", err)
	}

	// The message is stored either way; one whose thread can't be set now
	// keeps '' and is threaded at the next start (BackfillThreads)
	if email.ThreadID == "" {
		_ = r.AssignThread(ctx, email.ID, email.MessageID, email.References)
	}
	return nil
}

// HasMessageID reports whether a mailbox already holds a message with this
// RFC-822 Message-ID, so an import run twice stores nothing twice
func (r *Repository) HasMessageID(ctx context.Context, mailbox, messageID string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM emails WHERE mailbox = ? AND message_id = ?`,
		mailbox, messageID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("failed to look up message id: %w", err)
	}
	return n > 0, nil
}

// IDByMessageID returns the ID of a message with this RFC-822 Message-ID in
// the mailbox, or "" when it holds none. Inbound uses it to answer a
// Worker's retry of a message it already stored.
func (r *Repository) IDByMessageID(ctx context.Context, mailbox, messageID string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx,
		`SELECT id FROM emails WHERE mailbox = ? AND message_id = ? ORDER BY received_at LIMIT 1`,
		mailbox, messageID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to look up message id: %w", err)
	}
	return id, nil
}

// viewerMarks selects one account's marks on the message e: whether it is a
// favorite of theirs, and the IDs of their tags on it, comma-separated. It
// takes the account's ID twice.
const viewerMarks = `EXISTS (SELECT 1 FROM email_favorites f WHERE f.email_id = e.id AND f.user_id = ?),
		       COALESCE((SELECT GROUP_CONCAT(et.tag_id) FROM email_tags et JOIN tags t ON t.id = et.tag_id
		                 WHERE et.email_id = e.id AND t.user_id = ?), '')`

// setMarks fills in what viewerMarks selected
func (e *Email) setMarks(favorite bool, tagIDs string) {
	e.Favorite = favorite
	e.Tags = []string{}
	if tagIDs != "" {
		e.Tags = strings.Split(tagIDs, ",")
		sort.Strings(e.Tags)
	}
}

// GetByID retrieves an email by its ID, without anyone's favorites or tags
func (r *Repository) GetByID(ctx context.Context, id string) (*Email, error) {
	return r.get(ctx, id, "")
}

// get retrieves an email with the marks of the account viewerID
func (r *Repository) get(ctx context.Context, id, viewerID string) (*Email, error) {
	var email Email
	var recipientsJSON, flagsJSON string
	var favorite bool
	var tagIDs string

	var receivedAtStr, createdAtStr string
	err := r.db.QueryRowContext(ctx, `
		SELECT e.id, e.owner_id, e.domain, e.mailbox, e.message_id, COALESCE(e.upstream_message_id, ''), e.sender, e.recipients,
		       e.subject, e.received_at, e.file_path, e.size_bytes, e.flags, e.created_at, e.thread_id, e.code,
		       `+viewerMarks+`
		FROM emails e
		WHERE e.id = ?
	`, viewerID, viewerID, id).Scan(
		&email.ID,
		&email.OwnerID,
		&email.Domain,
		&email.Mailbox,
		&email.MessageID,
		&email.UpstreamMessageID,
		&email.Sender,
		&recipientsJSON,
		&email.Subject,
		&receivedAtStr,
		&email.FilePath,
		&email.SizeBytes,
		&flagsJSON,
		&createdAtStr,
		&email.ThreadID,
		&email.Code,
		&favorite,
		&tagIDs,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get email: %w", err)
	}

	// Parse timestamps
	email.ReceivedAt = parseTime(receivedAtStr)
	email.CreatedAt = parseTime(createdAtStr)
	email.setMarks(favorite, tagIDs)

	// Deserialize JSON fields
	if err := json.Unmarshal([]byte(recipientsJSON), &email.Recipients); err != nil {
		return nil, fmt.Errorf("failed to unmarshal recipients: %w", err)
	}
	if err := json.Unmarshal([]byte(flagsJSON), &email.Flags); err != nil {
		return nil, fmt.Errorf("failed to unmarshal flags: %w", err)
	}

	return &email, nil
}

// GetVisible retrieves an email only if the viewer may read it, with the
// viewer's own favorite and tags on it. Messages the viewer can't see are
// reported as ErrNotFound so their IDs can't be probed.
func (r *Repository) GetVisible(ctx context.Context, id string, v Viewer) (*Email, error) {
	email, err := r.get(ctx, id, v.UserID)
	if err != nil {
		return nil, err
	}
	if !v.CanSee(email) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return email, nil
}

// folderReceived is every received message not in the trash, whatever
// folder it's in; for filing, never offered as a listing
const folderReceived = "\x00received"

const (
	isDeleted   = `e.flags LIKE '%"deleted"%'`
	notDeleted  = `e.flags NOT LIKE '%"deleted"%'`
	notArchived = `e.flags NOT LIKE '%"archived"%'`
	isArchived  = `(e.mailbox = 'archive' OR e.flags LIKE '%"archived"%')` // 'archive' mailbox is the legacy form
	notRead     = `e.flags NOT LIKE '%"read"%'`
	isSpam      = `e.flags LIKE '%"spam"%'`
	notSpam     = `e.flags NOT LIKE '%"spam"%'`
	isPromotion = `e.flags LIKE '%"promotion"%'`
	notPromo    = `e.flags NOT LIKE '%"promotion"%'`

	// The viewer's own marks; each takes the viewer's ID, hasTag after the tag's
	// Messages whose indexed words match an FTS5 query (search.Match)
	fullText = `e.id IN (SELECT i.email_id FROM email_fts JOIN email_index i ON i.doc = email_fts.rowid
	                     WHERE email_fts MATCH ?)`

	isFavorite = `EXISTS (SELECT 1 FROM email_favorites f WHERE f.email_id = e.id AND f.user_id = ?)`
	hasTag     = `EXISTS (SELECT 1 FROM email_tags et JOIN tags t ON t.id = et.tag_id
	                      WHERE et.email_id = e.id AND et.tag_id = ? AND t.user_id = ?)`
)

// scope builds the FROM ... WHERE part of a listing for filters. ok is false
// when the viewer can see nothing at all.
func scope(filters Filters) (from string, args []interface{}, ok bool) {
	from = " FROM emails e"

	// Every listing is scoped to the viewer; admins may narrow it to one account
	where := []string{}
	switch {
	case !filters.Viewer.All:
		if filters.Viewer.UserID == "" {
			return "", nil, false
		}
		where = append(where, "e.owner_id = ?")
		args = append(args, filters.Viewer.UserID)
	case filters.OwnerID != "":
		where = append(where, "e.owner_id = ?")
		args = append(args, filters.OwnerID)
	case filters.Personal:
		where = append(where, "e.owner_id IN (?, '')")
		args = append(args, filters.Viewer.UserID)
	}

	// If filtering by DomainID, we need to join with domains table
	if filters.DomainID != "" {
		from += " JOIN domains d ON e.domain = d.name"
		where = append(where, "d.id = ?")
		args = append(args, filters.DomainID)
	}

	if filters.Address != "" {
		switch filters.Folder {
		case FolderSent, FolderDrafts, FolderScheduled:
			// e.sender holds the From header, e.g. "Name <a@b>"
			where = append(where, "(LOWER(e.sender) = ? OR LOWER(e.sender) LIKE ?)")
			args = append(args, filters.Address, "%<"+filters.Address+">")
		default:
			where = append(where, "LOWER(e.mailbox) = ?")
			args = append(args, filters.Address)
		}
	}

	switch filters.Folder {
	case FolderSent:
		where = append(where, "e.mailbox = 'sent'", "e.send_at = 0", notDeleted)
	case FolderScheduled:
		where = append(where, "e.mailbox = 'sent'", "e.send_at > 0", notDeleted)
	case FolderDrafts:
		where = append(where, "e.mailbox = 'drafts'", notDeleted)
	case FolderArchive:
		where = append(where, isArchived, notDeleted, notSpam)
	case FolderTrash:
		where = append(where, isDeleted)
	case FolderSpam:
		where = append(where, isSpam, notDeleted)
	case folderReceived:
		where = append(where, "e.mailbox NOT IN ('sent', 'drafts')", notDeleted)
	case FolderPromotions:
		where = append(where, isPromotion, notSpam, notArchived, notDeleted)
	case FolderAll:
		where = append(where, notDeleted)
	default: // inbox
		where = append(where, "e.mailbox NOT IN ('sent', 'drafts', 'archive')", notArchived, notDeleted, notSpam, notPromo)
	}

	if filters.Unread {
		where = append(where, notRead)
	}

	// Marks are per account: an admin listing everyone's mail still filters
	// by the favorites and tags they set themselves
	if filters.Favorite {
		where = append(where, isFavorite)
		args = append(args, filters.Viewer.UserID)
	}
	if filters.TagID != "" {
		where = append(where, hasTag)
		args = append(args, filters.TagID, filters.Viewer.UserID)
	}

	// Search: any part of the subject, sender or recipients (so "@team.ex"
	// works), or every word anywhere in the message, body included, once
	// search.Indexer has indexed it
	if filters.Query != "" {
		cond := "LOWER(e.subject) LIKE LOWER(?) OR LOWER(e.sender) LIKE LOWER(?) OR LOWER(e.recipients) LIKE LOWER(?)"
		searchPattern := "%" + filters.Query + "%"
		args = append(args, searchPattern, searchPattern, searchPattern)
		if match := search.Match(filters.Query); match != "" {
			cond += " OR " + fullText
			args = append(args, match)
		}
		where = append(where, "("+cond+")")
	}

	return from + " WHERE " + strings.Join(where, " AND "), args, true
}

// listColumns selects what listings return, ending with the viewer's marks
// (viewerMarks takes the viewer's ID twice, first among the arguments)
const listColumns = `SELECT e.id, e.owner_id, e.domain, e.mailbox, e.message_id, e.sender, e.recipients,
	                 e.subject, e.received_at, e.file_path, e.size_bytes, e.flags, e.created_at, e.thread_id, e.code,
	                 ` + viewerMarks

// conversation names a message's thread, or the message itself before it has one
const conversation = `CASE WHEN e.thread_id = '' THEN e.id ELSE e.thread_id END`

// List retrieves emails with pagination and filters
func (r *Repository) List(ctx context.Context, filters Filters, limit, offset int) ([]*Email, int, error) {
	from, args, ok := scope(filters)
	if !ok {
		return []*Email{}, 0, nil
	}
	viewerID := filters.Viewer.UserID

	rest := from + " ORDER BY e.received_at DESC LIMIT ? OFFSET ?"
	countQuery := "SELECT COUNT(*)" + from
	if filters.Threads {
		// The newest message of each conversation in the listing
		newest := `SELECT id FROM (SELECT e.id, ROW_NUMBER() OVER (PARTITION BY ` + conversation +
			` ORDER BY e.received_at DESC, e.id) AS n` + from + `) WHERE n = 1`
		rest = ` FROM emails e WHERE e.id IN (` + newest + `) ORDER BY e.received_at DESC LIMIT ? OFFSET ?`
		countQuery = "SELECT COUNT(DISTINCT " + conversation + ")" + from
	}

	emails, err := r.query(ctx, rest, viewerID, append(append([]interface{}{}, args...), limit, offset))
	if err != nil {
		return nil, 0, err
	}
	if filters.Threads {
		if err := r.threadCounts(ctx, emails, filters.Viewer, filters.OwnerID); err != nil {
			return nil, 0, err
		}
	}

	var total int
	if err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count emails: %w", err)
	}
	return emails, total, nil
}

// query runs listColumns + rest and scans the messages
func (r *Repository) query(ctx context.Context, rest, viewerID string, args []interface{}) ([]*Email, error) {
	rows, err := r.db.QueryContext(ctx, listColumns+rest, append([]interface{}{viewerID, viewerID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("failed to query emails: %w", err)
	}
	defer rows.Close()

	emails := []*Email{}
	for rows.Next() {
		var email Email
		var recipientsJSON, flagsJSON string
		var receivedAtStr, createdAtStr string
		var favorite bool
		var tagIDs string

		if err := rows.Scan(
			&email.ID,
			&email.OwnerID,
			&email.Domain,
			&email.Mailbox,
			&email.MessageID,
			&email.Sender,
			&recipientsJSON,
			&email.Subject,
			&receivedAtStr,
			&email.FilePath,
			&email.SizeBytes,
			&flagsJSON,
			&createdAtStr,
			&email.ThreadID,
			&email.Code,
			&favorite,
			&tagIDs,
		); err != nil {
			return nil, fmt.Errorf("failed to scan email: %w", err)
		}

		email.ReceivedAt = parseTime(receivedAtStr)
		email.CreatedAt = parseTime(createdAtStr)
		email.setMarks(favorite, tagIDs)
		if err := json.Unmarshal([]byte(recipientsJSON), &email.Recipients); err != nil {
			return nil, fmt.Errorf("failed to unmarshal recipients: %w", err)
		}
		if err := json.Unmarshal([]byte(flagsJSON), &email.Flags); err != nil {
			return nil, fmt.Errorf("failed to unmarshal flags: %w", err)
		}
		emails = append(emails, &email)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error: %w", err)
	}
	return emails, nil
}

// UpdateFlags updates the flags for an email
func (r *Repository) UpdateFlags(ctx context.Context, id string, flags []string) error {
	flagsJSON, err := json.Marshal(flags)
	if err != nil {
		return fmt.Errorf("failed to marshal flags: %w", err)
	}

	result, err := r.db.ExecContext(ctx,
		"UPDATE emails SET flags = ?, "+setDeletedAt+" WHERE id = ?",
		append(append([]any{string(flagsJSON)}, deletedAtArgs(flags)...), id)...,
	)
	if err != nil {
		return fmt.Errorf("failed to update flags: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("email not found: %s", id)
	}

	return nil
}

// UpdateUpstreamID updates the upstream message ID for an email
func (r *Repository) UpdateUpstreamID(ctx context.Context, id, upstreamID string) error {
	result, err := r.db.ExecContext(ctx,
		"UPDATE emails SET upstream_message_id = ? WHERE id = ?",
		upstreamID, id,
	)
	if err != nil {
		return fmt.Errorf("failed to update upstream id: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("email not found: %s", id)
	}

	return nil
}

// MarkRead adds the "read" flag to an email
func (r *Repository) MarkRead(ctx context.Context, id string) error {
	// First get current flags
	email, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}

	// Check if already read
	for _, flag := range email.Flags {
		if flag == "read" {
			return nil
		}
	}

	// Add read flag
	newFlags := append(email.Flags, "read")
	return r.UpdateFlags(ctx, id, newFlags)
}

// MarkUnread clears the "read" flag (and the legacy "seen") so the message
// shows as new again
func (r *Repository) MarkUnread(ctx context.Context, id string) error {
	email, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}

	newFlags := []string{}
	for _, flag := range email.Flags {
		if flag != "read" && flag != "seen" {
			newFlags = append(newFlags, flag)
		}
	}
	if len(newFlags) == len(email.Flags) {
		return nil
	}
	return r.UpdateFlags(ctx, id, newFlags)
}

// CountUnread counts the messages matching filters that haven't been read
func (r *Repository) CountUnread(ctx context.Context, filters Filters) (int, error) {
	filters.Unread = true
	from, args, ok := scope(filters)
	if !ok {
		return 0, nil
	}

	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+from, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count unread emails: %w", err)
	}
	return n, nil
}

// MarkDeleted marks an email as deleted by adding the "deleted" flag
func (r *Repository) MarkDeleted(ctx context.Context, id string) error {
	// First get current flags
	email, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}

	// Check if already deleted
	for _, flag := range email.Flags {
		if flag == "deleted" {
			return nil
		}
	}

	// Add deleted flag
	newFlags := append(email.Flags, "deleted")
	return r.UpdateFlags(ctx, id, newFlags)
}

// Archive moves an email to the archive by flagging it. The mailbox column is
// left alone so the original recipient address survives for replies.
func (r *Repository) Archive(ctx context.Context, id string) error {
	email, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}

	for _, flag := range email.Flags {
		if flag == "archived" {
			return nil
		}
	}

	return r.UpdateFlags(ctx, id, append(email.Flags, "archived"))
}

// Restore moves an email back to its folder by clearing the "deleted" and
// "archived" flags
func (r *Repository) Restore(ctx context.Context, id string) error {
	// First get current flags
	email, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}

	// Filter out "deleted" and "archived" flags
	newFlags := []string{}
	for _, flag := range email.Flags {
		if flag != "deleted" && flag != "archived" {
			newFlags = append(newFlags, flag)
		}
	}

	flagsJSON, err := json.Marshal(newFlags)
	if err != nil {
		return fmt.Errorf("failed to marshal flags: %w", err)
	}

	// Mail archived before archiving became a flag lives in the 'archive' mailbox
	mailbox := email.Mailbox
	if mailbox == "archive" {
		mailbox = "inbox"
	}

	_, err = r.db.ExecContext(ctx,
		"UPDATE emails SET flags = ?, mailbox = ?, "+setDeletedAt+" WHERE id = ?",
		append([]any{string(flagsJSON), mailbox}, append(deletedAtArgs(newFlags), id)...)...,
	)
	if err != nil {
		return fmt.Errorf("failed to restore email: %w", err)
	}

	return nil
}

// SetFavorite stars a message for one account, or takes the star off. It is
// that account's mark alone: others who read the message keep their own.
func (r *Repository) SetFavorite(ctx context.Context, userID, emailID string, on bool) error {
	var err error
	if on {
		_, err = r.db.ExecContext(ctx,
			`INSERT OR IGNORE INTO email_favorites (user_id, email_id, created_at) VALUES (?, ?, ?)`,
			userID, emailID, formatTime(time.Now()))
	} else {
		_, err = r.db.ExecContext(ctx,
			`DELETE FROM email_favorites WHERE user_id = ? AND email_id = ?`, userID, emailID)
	}
	if err != nil {
		return fmt.Errorf("failed to update favorite: %w", err)
	}
	return nil
}

// DeleteFavoritesByUser forgets every favorite of an account that is going away
func (r *Repository) DeleteFavoritesByUser(ctx context.Context, userID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM email_favorites WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to delete favorites: %w", err)
	}
	return nil
}

// SetCategory files a message under the inbox (category ""), Spam
// (FlagSpam) or Promotions (FlagPromotion), replacing whichever it had.
// Moving it to the inbox also takes it out of the archive, as a reader who
// says "not spam" expects to find it there.
func (r *Repository) SetCategory(ctx context.Context, id, category string) error {
	if category != "" && category != FlagSpam && category != FlagPromotion {
		return fmt.Errorf("unknown category %q", category)
	}
	e, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}
	flags := []string{}
	for _, f := range e.Flags {
		if f == FlagSpam || f == FlagPromotion || (category == "" && f == "archived") {
			continue
		}
		flags = append(flags, f)
	}
	if category != "" {
		flags = append(flags, category)
	}
	return r.UpdateFlags(ctx, id, flags)
}

// FileFrom files the viewer's received mail whose sender matches under
// category (see SetCategory), leaving trashed mail alone. match gets the
// stored From header. An admin's own mail is their addresses' and mail no
// one holds, not every account's. It returns how many messages moved.
func (r *Repository) FileFrom(ctx context.Context, v Viewer, match func(sender string) bool, category string) (int, error) {
	from, args, ok := scope(Filters{Viewer: v, Personal: v.All, Folder: folderReceived})
	if !ok {
		return 0, nil
	}
	rows, err := r.db.QueryContext(ctx, "SELECT e.id, e.sender "+from, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to find mail from sender: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id, sender string
		if err := rows.Scan(&id, &sender); err != nil {
			rows.Close()
			return 0, err
		}
		if match(sender) {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := r.SetCategory(ctx, id, category); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// DecodeStoredHeaders rewrites senders, subjects and recipients that were
// stored as raw RFC 2047 encoded-words ("=?UTF-8?B?...?=") using decode, and
// returns how many messages changed. Safe to run repeatedly.
func (r *Repository) DecodeStoredHeaders(ctx context.Context, decode func(string) string) (int, error) {
	type stored struct {
		id, sender, subject, recipients string
	}

	// Collect first: the single SQLite connection can't update while a cursor is open
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, COALESCE(sender, ''), COALESCE(subject, ''), COALESCE(recipients, '[]')
		FROM emails
		WHERE sender LIKE '%=?%' OR subject LIKE '%=?%' OR recipients LIKE '%=?%'`)
	if err != nil {
		return 0, fmt.Errorf("failed to find encoded headers: %w", err)
	}
	var pending []stored
	for rows.Next() {
		var s stored
		if err := rows.Scan(&s.id, &s.sender, &s.subject, &s.recipients); err != nil {
			rows.Close()
			return 0, fmt.Errorf("failed to scan email: %w", err)
		}
		pending = append(pending, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("rows iteration error: %w", err)
	}

	changed := 0
	for _, s := range pending {
		var recipients []string
		if err := json.Unmarshal([]byte(s.recipients), &recipients); err != nil {
			recipients = nil
		}
		for i, rcpt := range recipients {
			recipients[i] = decode(rcpt)
		}
		recipientsJSON, err := json.Marshal(recipients)
		if err != nil {
			return changed, fmt.Errorf("failed to marshal recipients: %w", err)
		}

		sender, subject := decode(s.sender), decode(s.subject)
		if sender == s.sender && subject == s.subject && string(recipientsJSON) == s.recipients {
			continue // nothing decodable, e.g. an unsupported charset
		}

		if _, err := r.db.ExecContext(ctx,
			"UPDATE emails SET sender = ?, subject = ?, recipients = ? WHERE id = ?",
			sender, subject, string(recipientsJSON), s.id,
		); err != nil {
			return changed, fmt.Errorf("failed to update headers: %w", err)
		}
		changed++
	}

	return changed, nil
}

// ClaimMailbox gives an account the mail an address received while no one
// held it. Mail that already belongs to someone is left alone.
func (r *Repository) ClaimMailbox(ctx context.Context, address, ownerID string) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE emails SET owner_id = ? WHERE owner_id = '' AND LOWER(mailbox) = LOWER(?)",
		ownerID, address,
	)
	if err != nil {
		return fmt.Errorf("failed to claim mail: %w", err)
	}
	return nil
}

// Delete permanently removes an email from the database, along with every
// account's favorite and tags on it
func (r *Repository) Delete(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to delete email: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, "DELETE FROM emails WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to delete email: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("email not found: %s", id)
	}

	for _, marks := range []string{"email_favorites", "email_tags", "email_refs"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+marks+" WHERE email_id = ?", id); err != nil {
			return fmt.Errorf("failed to delete email marks: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to delete email: %w", err)
	}
	return nil
}

// NormalizeStoredTimes rewrites received_at values stored in other layouts or
// time zones (older versions kept each sender's own offset) as fixed-width
// UTC, so the newest-first order is right. Returns how many rows changed.
// Safe to run repeatedly; values it can't parse are left alone.
func (r *Repository) NormalizeStoredTimes(ctx context.Context) (int, error) {
	type stored struct{ id, at string }

	// Collect first: the single SQLite connection can't update while a cursor is open
	rows, err := r.db.QueryContext(ctx, `SELECT id, CAST(received_at AS TEXT) FROM emails`)
	if err != nil {
		return 0, fmt.Errorf("failed to read email times: %w", err)
	}
	var pending []stored
	for rows.Next() {
		var s stored
		if err := rows.Scan(&s.id, &s.at); err != nil {
			rows.Close()
			return 0, fmt.Errorf("failed to scan email time: %w", err)
		}
		t := parseTime(s.at)
		if t.IsZero() {
			continue
		}
		if fixed := formatTime(t); fixed != s.at {
			pending = append(pending, stored{id: s.id, at: fixed})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("rows iteration error: %w", err)
	}

	for i, s := range pending {
		if _, err := r.db.ExecContext(ctx, `UPDATE emails SET received_at = ? WHERE id = ?`, s.at, s.id); err != nil {
			return i, fmt.Errorf("failed to update email time: %w", err)
		}
	}
	return len(pending), nil
}

// DB is the database the repository reads, for read-only summaries over
// several tables (the admin statistics)
func (r *Repository) DB() *sql.DB { return r.db }
