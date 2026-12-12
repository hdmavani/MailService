package filter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// The server-wide block list is the admins' own: arriving mail whose sender,
// subject or body contains one of its values goes under Spam for whoever
// reads it, before any reader's rules (which can't take it out again, as
// with a reader's own blocked senders). Like everything in this package it
// never drops mail.
const (
	MaxServerBlocks   = 500
	MaxServerBlockLen = 200
)

// ServerBlock is one entry of the server-wide block list
type ServerBlock struct {
	ID        string    `json:"id"`
	Field     string    `json:"field"` // FieldFrom, FieldSubject or FieldBody
	Value     string    `json:"value"` // lowercase; matched as "contains"
	CreatedAt time.Time `json:"created_at"`
}

var (
	ErrInvalidServerBlock  = errors.New("invalid block")
	ErrServerBlockNotFound = errors.New("block not found")
)

// ServerBlocks keeps the server-wide block list. Arriving mail checks it on
// every message, so the list is cached and reloaded after each change.
type ServerBlocks struct {
	db *db.DB

	mu     sync.Mutex
	cached []ServerBlock
	loaded bool
}

// NewServerBlocks creates the server-wide block list store
func NewServerBlocks(database *db.DB) *ServerBlocks {
	return &ServerBlocks{db: database}
}

// List returns the entries, newest first
func (b *ServerBlocks) List(ctx context.Context) ([]ServerBlock, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT id, field, value, created_at FROM server_blocks ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("failed to list server blocks: %w", err)
	}
	defer rows.Close()
	out := []ServerBlock{}
	for rows.Next() {
		var sb ServerBlock
		if err := rows.Scan(&sb.ID, &sb.Field, &sb.Value, &sb.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sb)
	}
	return out, rows.Err()
}

// Add puts a value on the list. Adding one that is already there returns
// the existing entry.
func (b *ServerBlocks) Add(ctx context.Context, field, value, createdBy string) (*ServerBlock, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch field {
	case FieldFrom, FieldSubject, FieldBody:
	default:
		return nil, fmt.Errorf("%w: choose sender, subject or body", ErrInvalidServerBlock)
	}
	if value == "" {
		return nil, fmt.Errorf("%w: enter some text to block", ErrInvalidServerBlock)
	}
	if len([]rune(value)) > MaxServerBlockLen {
		return nil, fmt.Errorf("%w: up to %d characters", ErrInvalidServerBlock, MaxServerBlockLen)
	}
	// A very short value would file half the server's mail under Spam
	if len([]rune(value)) < 3 {
		return nil, fmt.Errorf("%w: use at least 3 characters", ErrInvalidServerBlock)
	}

	var existing ServerBlock
	err := b.db.QueryRowContext(ctx, `SELECT id, field, value, created_at FROM server_blocks WHERE field = ? AND value = ?`, field, value).
		Scan(&existing.ID, &existing.Field, &existing.Value, &existing.CreatedAt)
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var n int
	if err := b.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM server_blocks`).Scan(&n); err != nil {
		return nil, err
	}
	if n >= MaxServerBlocks {
		return nil, fmt.Errorf("%w: the list holds up to %d entries", ErrInvalidServerBlock, MaxServerBlocks)
	}
	sb := &ServerBlock{ID: uuid.NewString(), Field: field, Value: value, CreatedAt: time.Now().UTC()}
	if _, err := b.db.ExecContext(ctx,
		`INSERT INTO server_blocks (id, field, value, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		sb.ID, sb.Field, sb.Value, createdBy, sb.CreatedAt); err != nil {
		return nil, fmt.Errorf("failed to save block: %w", err)
	}
	b.forget()
	return sb, nil
}

// Remove takes an entry off the list. Mail already under Spam stays there.
func (b *ServerBlocks) Remove(ctx context.Context, id string) error {
	res, err := b.db.ExecContext(ctx, `DELETE FROM server_blocks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("failed to remove block: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrServerBlockNotFound
	}
	b.forget()
	return nil
}

func (b *ServerBlocks) forget() {
	b.mu.Lock()
	b.loaded, b.cached = false, nil
	b.mu.Unlock()
}

func (b *ServerBlocks) entries(ctx context.Context) ([]ServerBlock, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.loaded {
		return b.cached, nil
	}
	list, err := b.List(ctx)
	if err != nil {
		return nil, err
	}
	b.cached, b.loaded = list, true
	return list, nil
}

// Blocked reports whether m matches an entry. A list that can't be read
// blocks nothing: mail is never hidden because of a bookkeeping error.
func (b *ServerBlocks) Blocked(ctx context.Context, m Message) bool {
	if b == nil {
		return false
	}
	list, err := b.entries(ctx)
	if err != nil || len(list) == 0 {
		return false
	}
	from, subject, body := strings.ToLower(m.From), strings.ToLower(m.Subject), ""
	for _, sb := range list {
		switch sb.Field {
		case FieldFrom:
			if strings.Contains(from, sb.Value) {
				return true
			}
		case FieldSubject:
			if strings.Contains(subject, sb.Value) {
				return true
			}
		case FieldBody:
			if m.Body == "" {
				continue
			}
			if body == "" {
				body = strings.ToLower(m.Body)
			}
			if strings.Contains(body, sb.Value) {
				return true
			}
		}
	}
	return false
}
