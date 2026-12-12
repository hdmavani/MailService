// Package signature stores each account's email signatures: one per address
// it sends as, added to new messages and replies from that address.
//
// Signatures are private to their account. An admin who sends as an address
// has their own signature for it, not the holder's.
package signature

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/parser"
)

// MaxHTMLBytes bounds one signature. Images belong on a website, not
// inlined in every message, so this is plenty for text and links.
const MaxHTMLBytes = 10_000

// MaxSignatures bounds how many one account keeps
const MaxSignatures = 200

var (
	ErrTooLong = fmt.Errorf("a signature can be up to %d bytes", MaxHTMLBytes)
	ErrTooMany = fmt.Errorf("you can have up to %d signatures; delete one first", MaxSignatures)
)

// Signature is an account's signature for one of its addresses
type Signature struct {
	Address   string    `json:"address"`
	HTML      string    `json:"html"` // as the dashboard's editor wrote it; sanitized again where it is shown
	Text      string    `json:"text"` // the same as plain text, for the mobile apps
	UpdatedAt time.Time `json:"updated_at"`
}

// Repository stores signatures
type Repository struct {
	db *db.DB
}

// NewRepository returns a signature repository on database
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

// List returns an account's signatures, by address
func (r *Repository) List(ctx context.Context, userID string) ([]Signature, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT address, html, updated_at FROM signatures WHERE user_id = ? ORDER BY address`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list signatures: %w", err)
	}
	defer rows.Close()
	out := []Signature{}
	for rows.Next() {
		var s Signature
		if err := rows.Scan(&s.Address, &s.HTML, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.Text = parser.HTMLToText(s.HTML)
		out = append(out, s)
	}
	return out, rows.Err()
}

// Set saves an account's signature for address, replacing the one it had.
// A signature with no text and no image removes it.
func (r *Repository) Set(ctx context.Context, userID, address, html string) (*Signature, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	html = strings.TrimSpace(html)
	if len(html) > MaxHTMLBytes {
		return nil, ErrTooLong
	}
	if Empty(html) {
		return nil, r.Delete(ctx, userID, address)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM signatures WHERE user_id = ? AND address <> ?`, userID, address).Scan(&n); err != nil {
		return nil, fmt.Errorf("failed to count signatures: %w", err)
	}
	if n >= MaxSignatures {
		return nil, ErrTooMany
	}
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `INSERT INTO signatures (user_id, address, html, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, address) DO UPDATE SET html = excluded.html, updated_at = excluded.updated_at`,
		userID, address, html, now); err != nil {
		return nil, fmt.Errorf("failed to save signature: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &Signature{Address: address, HTML: html, Text: parser.HTMLToText(html), UpdatedAt: now}, nil
}

// Delete removes an account's signature for address, if it has one
func (r *Repository) Delete(ctx context.Context, userID, address string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM signatures WHERE user_id = ? AND address = ?`,
		userID, strings.ToLower(strings.TrimSpace(address))); err != nil {
		return fmt.Errorf("failed to delete signature: %w", err)
	}
	return nil
}

// DeleteByUser removes every signature of an account
func (r *Repository) DeleteByUser(ctx context.Context, userID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM signatures WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to delete signatures: %w", err)
	}
	return nil
}

// Empty reports whether a signature has nothing to show: no text and no image
func Empty(html string) bool {
	return parser.HTMLToText(html) == "" && !strings.Contains(strings.ToLower(html), "<img")
}
