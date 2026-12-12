package email

import (
	"context"
	"fmt"
	"time"
)

// StoredFile names a message and its .eml file
type StoredFile struct {
	ID       string
	FilePath string
}

// Expired lists messages retention removes for good: those in the trash
// since before trashBefore, and spam received before spamBefore that isn't
// in the trash. A zero time keeps that kind. Scheduled mail is never
// listed (moving it to the trash already made it a draft).
func (r *Repository) Expired(ctx context.Context, trashBefore, spamBefore time.Time, limit int) ([]StoredFile, error) {
	var conds []string
	var args []any
	if !trashBefore.IsZero() {
		conds = append(conds, `(e.deleted_at > 0 AND e.deleted_at < ?)`)
		args = append(args, trashBefore.Unix())
	}
	if !spamBefore.IsZero() {
		conds = append(conds, `(`+isSpam+` AND `+notDeleted+` AND e.received_at < ?)`)
		args = append(args, formatTime(spamBefore))
	}
	if len(conds) == 0 {
		return nil, nil
	}
	where := conds[0]
	if len(conds) == 2 {
		where = conds[0] + ` OR ` + conds[1]
	}
	rows, err := r.db.QueryContext(ctx, `SELECT e.id, e.file_path FROM emails e
		WHERE e.send_at = 0 AND (`+where+`) LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("failed to list expired mail: %w", err)
	}
	defer rows.Close()
	var out []StoredFile
	for rows.Next() {
		var f StoredFile
		if err := rows.Scan(&f.ID, &f.FilePath); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
