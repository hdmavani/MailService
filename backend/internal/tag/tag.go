// Package tag stores the tags an account makes up to find mail again
// ("Invoices", "Travel") and which messages carry them.
//
// Tags are private to their account. Nobody else sees them, admins included,
// and an admin who tags another account's mail does it with their own tags.
// The email package reads email_tags to list and filter mail; every write to
// it goes through here, except that deleting a message drops its rows.
package tag

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// Limits on an account's tags
const (
	MaxTags       = 100
	MaxNameLength = 40
)

// Colors a tag can have. The dashboard draws each one; anything else it
// would have to guess at, so nothing else is stored.
var Colors = []string{"gray", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink"}

// DefaultColor is what a tag gets when none is asked for
const DefaultColor = "gray"

var (
	ErrNotFound     = errors.New("tag not found")
	ErrInvalidName  = fmt.Errorf("tag name is required (up to %d characters)", MaxNameLength)
	ErrInvalidColor = errors.New("tag color must be one of " + strings.Join(Colors, ", "))
	ErrDuplicate    = errors.New("you already have a tag with that name")
	ErrTooMany      = fmt.Errorf("you can have up to %d tags; delete one first", MaxTags)
)

// Tag is a name with a color that an account puts on messages
type Tag struct {
	ID        string    `json:"id"`
	UserID    string    `json:"-"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}

// NormalizeName tidies what a person typed into a tag name: outer space
// trimmed, runs of space collapsed. Names are one short line of text.
func NormalizeName(s string) (string, error) {
	name := strings.Join(strings.Fields(s), " ")
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrInvalidName
	}
	return name, nil
}

// normalizeColor accepts a known color, or the default for none
func normalizeColor(s string) (string, error) {
	color := strings.ToLower(strings.TrimSpace(s))
	if color == "" {
		return DefaultColor, nil
	}
	if !slices.Contains(Colors, color) {
		return "", ErrInvalidColor
	}
	return color, nil
}

// Repository stores tags and the messages they are on
type Repository struct {
	db *db.DB
}

// NewRepository creates a tag repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

// List returns an account's tags by name
func (r *Repository) List(ctx context.Context, userID string) ([]Tag, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, name, color, created_at FROM tags WHERE user_id = ? ORDER BY name COLLATE NOCASE, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list tags: %w", err)
	}
	defer rows.Close()

	out := []Tag{}
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan tag: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Get returns one of an account's tags. Another account's tag is ErrNotFound.
func (r *Repository) Get(ctx context.Context, userID, id string) (*Tag, error) {
	var t Tag
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, name, color, created_at FROM tags WHERE id = ? AND user_id = ?`, id, userID).
		Scan(&t.ID, &t.UserID, &t.Name, &t.Color, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get tag: %w", err)
	}
	return &t, nil
}

// Find looks up one of an account's tags by ID or, failing that, by name,
// ignoring case. It returns nil when there is no such tag.
func Find(tags []Tag, ref string) *Tag {
	for i := range tags {
		if tags[i].ID == ref {
			return &tags[i]
		}
	}
	name, err := NormalizeName(ref)
	if err != nil {
		return nil
	}
	for i := range tags {
		if strings.EqualFold(tags[i].Name, name) {
			return &tags[i]
		}
	}
	return nil
}

// nameTaken reports whether the account has another tag called name
func (r *Repository) nameTaken(ctx context.Context, userID, name, exceptID string) (taken bool, count int, err error) {
	tags, err := r.List(ctx, userID)
	if err != nil {
		return false, 0, err
	}
	for _, t := range tags {
		if t.ID != exceptID && strings.EqualFold(t.Name, name) {
			return true, len(tags), nil
		}
	}
	return false, len(tags), nil
}

// Create adds a tag to an account
func (r *Repository) Create(ctx context.Context, userID, name, color string) (*Tag, error) {
	name, err := NormalizeName(name)
	if err != nil {
		return nil, err
	}
	if color, err = normalizeColor(color); err != nil {
		return nil, err
	}
	taken, count, err := r.nameTaken(ctx, userID, name, "")
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, ErrDuplicate
	}
	if count >= MaxTags {
		return nil, ErrTooMany
	}

	t := &Tag{ID: uuid.NewString(), UserID: userID, Name: name, Color: color, CreatedAt: time.Now().UTC()}
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO tags (id, user_id, name, color, created_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, t.UserID, t.Name, t.Color, t.CreatedAt); err != nil {
		return nil, uniqueOr(err, "failed to create tag")
	}
	return t, nil
}

// Update renames or recolors one of an account's tags. The messages it is
// on keep it.
func (r *Repository) Update(ctx context.Context, userID, id, name, color string) (*Tag, error) {
	t, err := r.Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if t.Name, err = NormalizeName(name); err != nil {
		return nil, err
	}
	if t.Color, err = normalizeColor(color); err != nil {
		return nil, err
	}
	taken, _, err := r.nameTaken(ctx, userID, t.Name, id)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, ErrDuplicate
	}
	if _, err := r.db.ExecContext(ctx,
		`UPDATE tags SET name = ?, color = ? WHERE id = ? AND user_id = ?`, t.Name, t.Color, id, userID); err != nil {
		return nil, uniqueOr(err, "failed to update tag")
	}
	return t, nil
}

// uniqueOr reports a name the database refused as a duplicate (two requests
// creating the same tag at once), and anything else as a failure of what
func uniqueOr(err error, what string) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDuplicate
	}
	return fmt.Errorf("%s: %w", what, err)
}

// Delete removes one of an account's tags and takes it off every message.
// The messages themselves are untouched.
func (r *Repository) Delete(ctx context.Context, userID, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to delete tag: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `DELETE FROM tags WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete tag: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM email_tags WHERE tag_id = ?`, id); err != nil {
		return fmt.Errorf("failed to untag messages: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to delete tag: %w", err)
	}
	return nil
}

// DeleteByUser removes all of an account's tags, for an account going away
func (r *Repository) DeleteByUser(ctx context.Context, userID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to delete tags: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM email_tags WHERE tag_id IN (SELECT id FROM tags WHERE user_id = ?)`, userID); err != nil {
		return fmt.Errorf("failed to untag messages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tags WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to delete tags: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to delete tags: %w", err)
	}
	return nil
}

// Assign puts one of an account's tags on a message; doing it twice changes
// nothing. The caller checks that the account may read the message.
func (r *Repository) Assign(ctx context.Context, userID, id, emailID string) error {
	if _, err := r.Get(ctx, userID, id); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO email_tags (tag_id, email_id, created_at) VALUES (?, ?, ?)`,
		id, emailID, time.Now().UTC()); err != nil {
		return fmt.Errorf("failed to tag message: %w", err)
	}
	return nil
}

// Unassign takes one of an account's tags off a message
func (r *Repository) Unassign(ctx context.Context, userID, id, emailID string) error {
	if _, err := r.Get(ctx, userID, id); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM email_tags WHERE tag_id = ? AND email_id = ?`, id, emailID); err != nil {
		return fmt.Errorf("failed to untag message: %w", err)
	}
	return nil
}
