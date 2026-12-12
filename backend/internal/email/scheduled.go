package email

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// sendAtUnix stores a send time as Unix seconds; 0 when there is none.
// A time in the first second of 1970 still counts as one.
func sendAtUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	if u := t.Unix(); u > 0 {
		return u
	}
	return 1
}

// setDeletedAt keeps emails.deleted_at in step with the "deleted" flag
// whenever flags are written: the moment a message went to the trash, kept
// while it stays there, 0 once it leaves. It takes deletedAtArgs.
const setDeletedAt = `deleted_at = CASE WHEN ? THEN (CASE WHEN deleted_at = 0 THEN ? ELSE deleted_at END) ELSE 0 END`

func deletedAtArgs(flags []string) []any {
	trashed := false
	for _, f := range flags {
		if f == "deleted" {
			trashed = true
		}
	}
	return []any{trashed, time.Now().Unix()}
}

// DueScheduled returns the IDs of messages waiting to go out whose send time
// has come, oldest first. Trashed ones are left out: moving one to the trash
// cancels it (see ClaimScheduled).
func (r *Repository) DueScheduled(ctx context.Context, now time.Time, limit int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT e.id FROM emails e
		WHERE e.send_at > 0 AND e.send_at <= ? AND e.mailbox = 'sent' AND `+notDeleted+`
		ORDER BY e.send_at LIMIT ?`, now.Unix(), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list scheduled mail: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ClaimScheduled takes a waiting message out of the queue, atomically: for
// sending (mailbox "sent", flags "sending") or for cancelling (mailbox
// "drafts"). It reports false when the message wasn't waiting any more, so
// a send and a cancel at the same moment can't both happen.
func (r *Repository) ClaimScheduled(ctx context.Context, id, mailbox string, flags []string) (bool, error) {
	flagsJSON, err := json.Marshal(flags)
	if err != nil {
		return false, err
	}
	res, err := r.db.ExecContext(ctx,
		`UPDATE emails SET send_at = 0, mailbox = ?, flags = ?, `+setDeletedAt+` WHERE id = ? AND send_at > 0`,
		append(append([]any{mailbox, string(flagsJSON)}, deletedAtArgs(flags)...), id)...)
	if err != nil {
		return false, fmt.Errorf("failed to claim scheduled mail: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// insertedDeletedAt is deleted_at for a message stored with flags: now when
// it goes straight into the trash, else 0
func insertedDeletedAt(flags []string) int64 {
	for _, f := range flags {
		if f == "deleted" {
			return time.Now().Unix()
		}
	}
	return 0
}
