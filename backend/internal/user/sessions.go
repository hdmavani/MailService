package user

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// CreateSession starts a dashboard session for an account and returns its ID
func (r *Repository) CreateSession(ctx context.Context, userID string) (string, error) {
	id := uuid.New().String()
	now := time.Now().UTC()
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO sessions (id, user_id, created_at, last_seen_at) VALUES (?, ?, ?, ?)`,
		id, userID, now, now); err != nil {
		return "", fmt.Errorf("failed to create session: %w", err)
	}
	return id, nil
}

// SessionActive reports whether a session exists for the account and hasn't
// been ended
func (r *Repository) SessionActive(ctx context.Context, id, userID string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions WHERE id = ? AND user_id = ? AND revoked_at IS NULL`, id, userID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("failed to check session: %w", err)
	}
	return n == 1, nil
}

// TouchSession records that a session was just used, at most once a minute
func (r *Repository) TouchSession(ctx context.Context, id string) {
	now := time.Now().UTC()
	r.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ? AND last_seen_at < ?`,
		now, id, now.Add(-time.Minute))
}

// EndSession signs one session out
func (r *Repository) EndSession(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
		time.Now().UTC(), id)
	return err
}

// EndAllSessions signs an account out everywhere
func (r *Repository) EndAllSessions(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
		time.Now().UTC(), userID)
	return err
}
