package cftoken

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// MaxTokens caps how many tokens can be saved
const MaxTokens = 20

var (
	// ErrDisabled means no cloudflare.token_key is configured
	ErrDisabled = errors.New("saving Cloudflare tokens is off: set cloudflare.token_key in maild.yaml (openssl rand -hex 32) and restart maild")
	ErrNotFound = errors.New("saved Cloudflare token not found")
	ErrLimit    = fmt.Errorf("at most %d Cloudflare tokens can be saved; delete one first", MaxTokens)
)

// Token describes a saved token. The token itself is never part of it.
type Token struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Hint       string     `json:"hint"` // last characters, to tell tokens apart
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Store keeps saved tokens, encrypted
type Store struct {
	db     *db.DB
	sealer *Sealer // nil when no key is configured
}

// NewStore returns a store; with a nil sealer it lists nothing and saves nothing
func NewStore(database *db.DB, sealer *Sealer) *Store {
	return &Store{db: database, sealer: sealer}
}

// Enabled reports whether tokens can be saved and used
func (s *Store) Enabled() bool { return s != nil && s.sealer != nil }

// Hint is the part of a token shown to tell saved tokens apart
func Hint(token string) string {
	if len(token) <= 4 {
		return ""
	}
	return "…" + token[len(token)-4:]
}

// Create saves token under label
func (s *Store) Create(ctx context.Context, label, token, userID string) (*Token, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	t := &Token{ID: uuid.New().String(), Label: label, Hint: Hint(token), CreatedBy: userID, CreatedAt: time.Now().UTC()}
	sealed, err := s.sealer.Seal(t.ID, token)
	if err != nil {
		return nil, err
	}
	// The count and the insert are one statement, so two saves at once can't
	// both slip under the limit
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO cloudflare_tokens (id, label, hint, sealed, created_by, created_at)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM cloudflare_tokens) < ?`,
		t.ID, t.Label, t.Hint, sealed, t.CreatedBy, t.CreatedAt, MaxTokens)
	if err != nil {
		return nil, fmt.Errorf("failed to save Cloudflare token: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrLimit
	}
	return t, nil
}

// List returns the saved tokens, newest first
func (s *Store) List(ctx context.Context) ([]Token, error) {
	if !s.Enabled() {
		return []Token{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, label, hint, created_by, created_at, last_used_at FROM cloudflare_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		var used sql.NullTime
		if err := rows.Scan(&t.ID, &t.Label, &t.Hint, &t.CreatedBy, &t.CreatedAt, &used); err != nil {
			return nil, err
		}
		if used.Valid {
			v := used.Time
			t.LastUsedAt = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Get returns a saved token's description
func (s *Store) Get(ctx context.Context, id string) (*Token, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// Secret decrypts a saved token for one use. Callers must not log or return it.
func (s *Store) Secret(ctx context.Context, id string) (string, error) {
	if !s.Enabled() {
		return "", ErrDisabled
	}
	var sealed string
	err := s.db.QueryRowContext(ctx, `SELECT sealed FROM cloudflare_tokens WHERE id = ?`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return s.sealer.Open(id, sealed)
}

// MarkUsed records that a saved token was just used
func (s *Store) MarkUsed(ctx context.Context, id string) {
	s.db.ExecContext(ctx, `UPDATE cloudflare_tokens SET last_used_at = ? WHERE id = ?`, time.Now().UTC(), id)
}

// Delete removes a saved token. It works even without a key, so tokens
// saved under a lost key can still be cleared.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM cloudflare_tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
