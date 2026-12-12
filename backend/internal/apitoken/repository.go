package apitoken

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// Repository stores agent access tokens
type Repository struct {
	db *db.DB
}

// NewRepository creates a token repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

const tokenColumns = `id, user_id, name, token_hint, scopes, created_at, expires_at, last_used_at, last_used_ip, revoked_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanToken(row rowScanner) (*Token, error) {
	t := &Token{}
	var scopes string
	var lastUsed, revoked sql.NullTime
	if err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.Hint, &scopes, &t.CreatedAt, &t.ExpiresAt,
		&lastUsed, &t.LastUsedIP, &revoked); err != nil {
		return nil, err
	}
	t.Scopes = strings.Fields(scopes)
	if lastUsed.Valid {
		v := lastUsed.Time
		t.LastUsedAt = &v
	}
	if revoked.Valid {
		v := revoked.Time
		t.RevokedAt = &v
	}
	return t, nil
}

// Create stores a new token for userID and returns it with its secret, which
// is never available again. Accounts hold at most MaxPerUser usable tokens.
func (r *Repository) Create(ctx context.Context, userID, name string, scopes []string, lifetime time.Duration) (*Token, string, error) {
	secret, hash, err := Generate()
	if err != nil {
		return nil, "", err
	}
	now := time.Now().UTC()
	t := &Token{
		ID:        uuid.New().String(),
		UserID:    userID,
		Name:      name,
		Hint:      Hint(secret),
		Scopes:    scopes,
		CreatedAt: now,
		ExpiresAt: now.Add(lifetime),
	}

	// The count and the insert are one statement, so two requests at once
	// can't both slip under the limit
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_hash, token_hint, scopes, created_at, expires_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM api_tokens WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?) < ?`,
		t.ID, t.UserID, t.Name, hash, t.Hint, strings.Join(scopes, " "), t.CreatedAt, t.ExpiresAt,
		userID, now, MaxPerUser,
	)
	if err != nil {
		return nil, "", fmt.Errorf("failed to create token: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, "", fmt.Errorf("failed to create token: %w", err)
	} else if n == 0 {
		return nil, "", ErrTooMany
	}
	return t, secret, nil
}

// GetBySecret finds the token a secret belongs to, usable or not
func (r *Repository) GetBySecret(ctx context.Context, secret string) (*Token, error) {
	t, err := scanToken(r.db.QueryRowContext(ctx,
		`SELECT `+tokenColumns+` FROM api_tokens WHERE token_hash = ?`, Hash(secret)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to look up token: %w", err)
	}
	return t, nil
}

func (r *Repository) list(ctx context.Context, where string, args ...any) ([]Token, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+tokenColumns+` FROM api_tokens`+where+` ORDER BY created_at DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list tokens: %w", err)
	}
	defer rows.Close()

	out := []Token{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan token: %w", err)
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// ListByUser returns an account's tokens that are still usable, newest first
func (r *Repository) ListByUser(ctx context.Context, userID string) ([]Token, error) {
	return r.list(ctx, ` WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?`, userID, time.Now().UTC())
}

// ListActive returns every usable token on the server, newest first
func (r *Repository) ListActive(ctx context.Context) ([]Token, error) {
	return r.list(ctx, ` WHERE revoked_at IS NULL AND expires_at > ?`, time.Now().UTC())
}

// Revoke ends a token at once. With userID set, only that account's token
// is revoked; any other ID answers ErrNotFound.
func (r *Repository) Revoke(ctx context.Context, id, userID string) error {
	query := `UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`
	args := []any{time.Now().UTC(), id}
	if userID != "" {
		query += ` AND user_id = ?`
		args = append(args, userID)
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to revoke token: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("failed to revoke token: %w", err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeAllForUser ends every token of an account, after its password changes
func (r *Repository) RevokeAllForUser(ctx context.Context, userID string) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE api_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, time.Now().UTC(), userID)
	if err != nil {
		return 0, fmt.Errorf("failed to revoke tokens: %w", err)
	}
	return res.RowsAffected()
}

// DeleteByUser removes an account's tokens, when the account is deleted
func (r *Repository) DeleteByUser(ctx context.Context, userID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to delete tokens: %w", err)
	}
	return nil
}

// Touch records that a token was used from ip
func (r *Repository) Touch(ctx context.Context, id, ip string, at time.Time) error {
	if _, err := r.db.ExecContext(ctx,
		`UPDATE api_tokens SET last_used_at = ?, last_used_ip = ? WHERE id = ?`, at.UTC(), ip, id); err != nil {
		return fmt.Errorf("failed to record token use: %w", err)
	}
	return nil
}
