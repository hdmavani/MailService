// Package contact stores each account's address book: the people it writes
// to, saved once and offered again when composing.
//
// Contacts are private to their account. Nobody else sees them, admins
// included.
package contact

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// Limits on an account's contacts
const (
	MaxContacts    = 2000
	MaxNameLength  = 100
	MaxNoteLength  = 500
	maxEmailLength = 254 // the longest address SMTP carries
)

var (
	ErrNotFound     = errors.New("contact not found")
	ErrInvalidEmail = errors.New("enter one email address, like name@example.com")
	ErrInvalidName  = fmt.Errorf("contact name must be one line of up to %d characters", MaxNameLength)
	ErrInvalidNote  = fmt.Errorf("contact note can be up to %d characters", MaxNoteLength)
	ErrDuplicate    = errors.New("you already have a contact with that address")
	ErrTooMany      = fmt.Errorf("you can have up to %d contacts; delete one first", MaxContacts)
)

// Contact is a person an account saved to write to again
type Contact struct {
	ID        string    `json:"id"`
	UserID    string    `json:"-"`
	Name      string    `json:"name"` // may be empty: the address alone
	Email     string    `json:"email"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Normalize tidies what a person typed and checks it. The address is
// lowercased, since that is how an account's contacts are told apart. An
// address pasted with its name ("Ada <ada@example.com>") is taken apart, and
// its name is used when none was given.
func Normalize(name, email, note string) (string, string, string, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil || !strings.Contains(addr.Address, "@") || len(addr.Address) > maxEmailLength {
		return "", "", "", ErrInvalidEmail
	}
	email = strings.ToLower(addr.Address)

	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		name = strings.Join(strings.Fields(addr.Name), " ")
	}
	if utf8.RuneCountInString(name) > MaxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return "", "", "", ErrInvalidName
	}

	// A note may run over a few lines; nothing else unprintable belongs in it
	note = strings.TrimSpace(strings.ReplaceAll(note, "\r\n", "\n"))
	if utf8.RuneCountInString(note) > MaxNoteLength ||
		strings.ContainsFunc(note, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
		return "", "", "", ErrInvalidNote
	}
	return name, email, note, nil
}

// Matches reports whether a contact's name, address or note contains query,
// ignoring case. An empty query matches every contact.
func (c *Contact) Matches(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	return q == "" ||
		strings.Contains(strings.ToLower(c.Name), q) ||
		strings.Contains(c.Email, q) ||
		strings.Contains(strings.ToLower(c.Note), q)
}

// Repository stores contacts
type Repository struct {
	db *db.DB
}

// NewRepository creates a new contact repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

const contactColumns = `id, user_id, name, email, note, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanContact(row rowScanner) (*Contact, error) {
	c := &Contact{}
	if err := row.Scan(&c.ID, &c.UserID, &c.Name, &c.Email, &c.Note, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	return c, nil
}

// List returns an account's contacts by name, those without one by address
func (r *Repository) List(ctx context.Context, userID string) ([]Contact, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+contactColumns+` FROM contacts WHERE user_id = ?
		 ORDER BY CASE WHEN name = '' THEN email ELSE name END COLLATE NOCASE, email`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list contacts: %w", err)
	}
	defer rows.Close()

	out := []Contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan contact: %w", err)
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// Get returns one of an account's contacts
func (r *Repository) Get(ctx context.Context, userID, id string) (*Contact, error) {
	c, err := scanContact(r.db.QueryRowContext(ctx,
		`SELECT `+contactColumns+` FROM contacts WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get contact: %w", err)
	}
	return c, nil
}

// Create saves a contact for an account
func (r *Repository) Create(ctx context.Context, userID, name, email, note string) (*Contact, error) {
	name, email, note, err := Normalize(name, email, note)
	if err != nil {
		return nil, err
	}
	var count int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return nil, fmt.Errorf("failed to count contacts: %w", err)
	}
	if count >= MaxContacts {
		return nil, ErrTooMany
	}

	now := time.Now().UTC()
	c := &Contact{ID: uuid.NewString(), UserID: userID, Name: name, Email: email, Note: note, CreatedAt: now, UpdatedAt: now}
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO contacts (`+contactColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.UserID, c.Name, c.Email, c.Note, c.CreatedAt, c.UpdatedAt); err != nil {
		return nil, uniqueOr(err, "failed to create contact")
	}
	return c, nil
}

// Update changes one of an account's contacts
func (r *Repository) Update(ctx context.Context, userID, id, name, email, note string) (*Contact, error) {
	c, err := r.Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if c.Name, c.Email, c.Note, err = Normalize(name, email, note); err != nil {
		return nil, err
	}
	c.UpdatedAt = time.Now().UTC()
	if _, err := r.db.ExecContext(ctx,
		`UPDATE contacts SET name = ?, email = ?, note = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		c.Name, c.Email, c.Note, c.UpdatedAt, id, userID); err != nil {
		return nil, uniqueOr(err, "failed to update contact")
	}
	return c, nil
}

// uniqueOr reports an address the database refused as a duplicate (the
// account already saved it), and anything else as a failure of what
func uniqueOr(err error, what string) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDuplicate
	}
	return fmt.Errorf("%s: %w", what, err)
}

// Delete removes one of an account's contacts
func (r *Repository) Delete(ctx context.Context, userID, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM contacts WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete contact: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteByUser removes all of an account's contacts
func (r *Repository) DeleteByUser(ctx context.Context, userID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM contacts WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to delete contacts: %w", err)
	}
	return nil
}
