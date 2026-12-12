// Package mailbox maps email addresses to the accounts that read them.
//
// An admin assigns addresses such as alice@example.com to a user. Mail that
// arrives for an address belongs to its user; mail for an address nobody holds
// is still stored, and only admins see it.
package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/db"
)

var (
	ErrNotFound       = errors.New("mailbox not found")
	ErrTaken          = errors.New("address is already assigned")
	ErrInvalidAddress = errors.New("enter an address like name@example.com")
)

// Mailbox is one address assigned to one account
type Mailbox struct {
	Address   string    `json:"address"`
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

// Domain returns the part of the address after the @
func (m Mailbox) Domain() string { return DomainOf(m.Address) }

// Normalize trims and lowercases an address. It returns ErrInvalidAddress
// unless the result is a bare local@domain address.
func Normalize(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || strings.Count(s, "@") != 1 {
		return "", ErrInvalidAddress
	}
	at := strings.IndexByte(s, '@')
	if at < 1 || at == len(s)-1 {
		return "", ErrInvalidAddress
	}
	return s, nil
}

// DomainOf returns the lowercase domain of an address, or "" if it has none
func DomainOf(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return ""
	}
	return strings.ToLower(address[at+1:])
}

// Repository stores address assignments
type Repository struct {
	db *db.DB
}

// NewRepository creates a mailbox repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

func (r *Repository) query(ctx context.Context, where string, args ...any) ([]Mailbox, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT address, user_id, created_at FROM mailboxes`+where+` ORDER BY address`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query mailboxes: %w", err)
	}
	defer rows.Close()

	out := []Mailbox{}
	for rows.Next() {
		var m Mailbox
		if err := rows.Scan(&m.Address, &m.UserID, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan mailbox: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// List returns every assigned address
func (r *Repository) List(ctx context.Context) ([]Mailbox, error) {
	return r.query(ctx, "")
}

// ListByUser returns the addresses assigned to one account
func (r *Repository) ListByUser(ctx context.Context, userID string) ([]Mailbox, error) {
	return r.query(ctx, " WHERE user_id = ?", userID)
}

// OwnerOf returns the account an address is assigned to, or "" if none
func (r *Repository) OwnerOf(ctx context.Context, address string) (string, error) {
	var userID string
	err := r.db.QueryRowContext(ctx,
		`SELECT user_id FROM mailboxes WHERE address = ?`, strings.ToLower(address)).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to look up mailbox: %w", err)
	}
	return userID, nil
}

// Assign gives an address to an account. The address must already be
// normalized; ErrTaken is returned if anyone holds it. An inbox no one holds
// (user_id "", managed by admins) is taken over. An empty userID creates such
// an unassigned inbox.
func (r *Repository) Assign(ctx context.Context, address, userID string) (*Mailbox, error) {
	m := &Mailbox{Address: address, UserID: userID, CreatedAt: time.Now()}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO mailboxes (address, user_id, created_at) VALUES (?, ?, ?)
		 ON CONFLICT(address) DO UPDATE SET user_id = excluded.user_id
		 WHERE mailboxes.user_id = '' AND excluded.user_id != ''`,
		m.Address, m.UserID, m.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to assign mailbox: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrTaken
	}
	return m, nil
}

// Remove unassigns an address. Mail it already received stays with its account.
func (r *Repository) Remove(ctx context.Context, address string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM mailboxes WHERE address = ?`, strings.ToLower(address))
	if err != nil {
		return fmt.Errorf("failed to remove mailbox: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteByUser unassigns every address an account holds
func (r *Repository) DeleteByUser(ctx context.Context, userID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM mailboxes WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to remove mailboxes: %w", err)
	}
	return nil
}

// DeleteByDomain unassigns every address on a domain
func (r *Repository) DeleteByDomain(ctx context.Context, domainName string) error {
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM mailboxes WHERE address LIKE ? ESCAPE '\'`, "%@"+escapeLike(strings.ToLower(domainName))); err != nil {
		return fmt.Errorf("failed to remove mailboxes: %w", err)
	}
	return nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
