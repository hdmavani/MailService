package filter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

var (
	ErrNotFound       = errors.New("blocked sender not found")
	ErrInvalidPattern = errors.New("enter an email address (name@example.com) or a domain (example.com)")
)

// MaxBlocks is how many senders one account may block
const MaxBlocks = 1000

// Block is one sender an account doesn't want in its inbox: an address
// ("news@shop.example") or a whole domain ("@shop.example", which also
// covers its subdomains)
type Block struct {
	ID        string    `json:"id"`
	Pattern   string    `json:"pattern"`
	CreatedAt time.Time `json:"created_at"`
}

// NormalizePattern turns what a person typed into a stored pattern:
// "News@Shop.example" → "news@shop.example", "shop.example" or
// "@shop.example" → "@shop.example"
func NormalizePattern(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if a := SenderAddress(s); a != "" {
		s = a
	}
	local, domain, hasAt := strings.Cut(s, "@")
	if !hasAt {
		local, domain = "", s
	}
	domain = strings.TrimSuffix(domain, ".")
	if domain == "" || len(s) > 320 || strings.ContainsAny(s, " \t\r\n<>,;\"") ||
		!strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.Contains(domain, "@") {
		return "", ErrInvalidPattern
	}
	return local + "@" + domain, nil
}

// Matches reports whether a sender address (lowercase) falls under pattern
func Matches(pattern, address string) bool {
	if address == "" {
		return false
	}
	if strings.HasPrefix(pattern, "@") {
		domain := pattern[1:]
		_, senderDomain, _ := strings.Cut(address, "@")
		return senderDomain == domain || strings.HasSuffix(senderDomain, "."+domain)
	}
	return address == pattern
}

// Blocklist stores the senders each account blocked
type Blocklist struct {
	db *db.DB
}

// NewBlocklist creates a block list store
func NewBlocklist(database *db.DB) *Blocklist {
	return &Blocklist{db: database}
}

// List returns an account's blocked senders, newest first
func (b *Blocklist) List(ctx context.Context, userID string) ([]Block, error) {
	rows, err := b.db.QueryContext(ctx,
		`SELECT id, pattern, created_at FROM blocked_senders WHERE user_id = ? ORDER BY created_at DESC, pattern`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list blocked senders: %w", err)
	}
	defer rows.Close()
	out := []Block{}
	for rows.Next() {
		var blk Block
		if err := rows.Scan(&blk.ID, &blk.Pattern, &blk.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, blk)
	}
	return out, rows.Err()
}

// Add blocks a sender for an account. Blocking one already blocked returns
// the existing entry.
func (b *Blocklist) Add(ctx context.Context, userID, pattern string) (*Block, error) {
	p, err := NormalizePattern(pattern)
	if err != nil {
		return nil, err
	}
	var existing Block
	err = b.db.QueryRowContext(ctx,
		`SELECT id, pattern, created_at FROM blocked_senders WHERE user_id = ? AND pattern = ?`, userID, p).
		Scan(&existing.ID, &existing.Pattern, &existing.CreatedAt)
	if err == nil {
		return &existing, nil
	}
	var n int
	if err := b.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocked_senders WHERE user_id = ?`, userID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= MaxBlocks {
		return nil, fmt.Errorf("you can block up to %d senders; remove some first", MaxBlocks)
	}
	blk := &Block{ID: uuid.NewString(), Pattern: p, CreatedAt: time.Now().UTC()}
	if _, err := b.db.ExecContext(ctx,
		`INSERT INTO blocked_senders (id, user_id, pattern, created_at) VALUES (?, ?, ?, ?)`,
		blk.ID, userID, blk.Pattern, blk.CreatedAt); err != nil {
		return nil, fmt.Errorf("failed to block sender: %w", err)
	}
	return blk, nil
}

// Remove unblocks one of an account's entries
func (b *Blocklist) Remove(ctx context.Context, userID, id string) error {
	res, err := b.db.ExecContext(ctx, `DELETE FROM blocked_senders WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("failed to unblock sender: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Blocked reports whether mail from address, for the account ownerID, comes
// from a blocked sender. Mail no one holds yet ("") is read by admins, so
// any admin's blocks apply to it.
func (b *Blocklist) Blocked(ctx context.Context, ownerID, address string) (bool, error) {
	if address == "" {
		return false, nil
	}
	query := `SELECT pattern FROM blocked_senders WHERE user_id = ?`
	args := []any{ownerID}
	if ownerID == "" {
		query = `SELECT b.pattern FROM blocked_senders b JOIN users u ON u.id = b.user_id WHERE u.role = 'admin'`
		args = nil
	}
	rows, err := b.db.QueryContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return false, err
		}
		if Matches(p, address) {
			return true, nil
		}
	}
	return false, rows.Err()
}
