package settings

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/hdmavani/MailService/internal/db"
)

// Repository handles database operations for settings
type Repository struct {
	db *db.DB
}

// NewRepository creates a new settings repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

// Get retrieves a setting value by key
func (r *Repository) Get(ctx context.Context, key string) (string, error) {
	query := `SELECT value FROM settings WHERE key = ?`
	row := r.db.QueryRowContext(ctx, query, key)

	var value string
	if err := row.Scan(&value); err != nil {
		if err == sql.ErrNoRows {
			return "", nil // Not found, return empty string
		}
		return "", fmt.Errorf("failed to get setting %s: %w", key, err)
	}
	return value, nil
}

// Set updates or inserts a setting value
func (r *Repository) Set(ctx context.Context, key, value string) error {
	query := `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`
	_, err := r.db.ExecContext(ctx, query, key, value)
	if err != nil {
		return fmt.Errorf("failed to set setting %s: %w", key, err)
	}
	return nil
}
