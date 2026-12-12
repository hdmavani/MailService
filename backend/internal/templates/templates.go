// Package templates stores reusable message templates for each account.
package templates

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// Limits on what a template may hold
const (
	MaxNameLength    = 100
	MaxSubjectLength = 998 // the RFC 5322 line limit for a header
	MaxBodyBytes     = 512 << 10
)

var (
	ErrNotFound    = errors.New("template not found")
	ErrInvalidName = errors.New("template name is required (up to 100 characters)")
	ErrTooLong     = errors.New("template subject or body is too long")
	ErrLineBreak   = errors.New("template subject must be a single line")
)

// Template is a saved subject and body an account can start a message from
type Template struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"-"`
	Name      string    `json:"name"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"` // HTML
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Validate trims the name and checks every field
func (t *Template) Validate() error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" || utf8.RuneCountInString(t.Name) > MaxNameLength {
		return ErrInvalidName
	}
	if strings.ContainsAny(t.Subject, "\r\n") {
		return ErrLineBreak
	}
	if utf8.RuneCountInString(t.Subject) > MaxSubjectLength || len(t.Body) > MaxBodyBytes {
		return ErrTooLong
	}
	return nil
}

// Repository stores templates
type Repository struct {
	db *db.DB
}

// NewRepository creates a new template repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

const templateColumns = `id, owner_id, name, subject, body, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTemplate(row rowScanner) (*Template, error) {
	t := &Template{}
	if err := row.Scan(&t.ID, &t.OwnerID, &t.Name, &t.Subject, &t.Body, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	return t, nil
}

// ListByOwner returns an account's templates by name
func (r *Repository) ListByOwner(ctx context.Context, ownerID string) ([]Template, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+templateColumns+` FROM templates WHERE owner_id = ? ORDER BY name COLLATE NOCASE`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("failed to list templates: %w", err)
	}
	defer rows.Close()

	out := []Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan template: %w", err)
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetForOwner returns a template only if ownerID owns it
func (r *Repository) GetForOwner(ctx context.Context, id, ownerID string) (*Template, error) {
	t, err := scanTemplate(r.db.QueryRowContext(ctx,
		`SELECT `+templateColumns+` FROM templates WHERE id = ? AND owner_id = ?`, id, ownerID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get template: %w", err)
	}
	return t, nil
}

// Create saves a new template
func (r *Repository) Create(ctx context.Context, t *Template) error {
	t.ID = uuid.New().String()
	now := time.Now()
	t.CreatedAt, t.UpdatedAt = now, now

	_, err := r.db.ExecContext(ctx,
		`INSERT INTO templates (`+templateColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.OwnerID, t.Name, t.Subject, t.Body, t.CreatedAt, t.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to create template: %w", err)
	}
	return nil
}

// Update saves a template's name, subject and body
func (r *Repository) Update(ctx context.Context, t *Template) error {
	t.UpdatedAt = time.Now()
	res, err := r.db.ExecContext(ctx,
		`UPDATE templates SET name = ?, subject = ?, body = ?, updated_at = ? WHERE id = ? AND owner_id = ?`,
		t.Name, t.Subject, t.Body, t.UpdatedAt, t.ID, t.OwnerID)
	if err != nil {
		return fmt.Errorf("failed to update template: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes one of an account's templates
func (r *Repository) Delete(ctx context.Context, id, ownerID string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM templates WHERE id = ? AND owner_id = ?`, id, ownerID)
	if err != nil {
		return fmt.Errorf("failed to delete template: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteByOwner removes all of an account's templates
func (r *Repository) DeleteByOwner(ctx context.Context, ownerID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM templates WHERE owner_id = ?`, ownerID); err != nil {
		return fmt.Errorf("failed to delete templates: %w", err)
	}
	return nil
}
