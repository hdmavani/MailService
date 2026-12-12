package domain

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

// ErrExists is returned when an active domain already uses the name
var ErrExists = errors.New("domain is already registered")

// Repository handles database operations for domains
type Repository struct {
	db     *db.DB
	sealer Sealer // encrypts secrets at rest when set (SetSealer)
}

// NewRepository creates a new domain repository
func NewRepository(database *db.DB) *Repository {
	return &Repository{db: database}
}

const domainColumns = `id, name, hmac_secret, outbound_provider, outbound_config, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func (r *Repository) scanDomain(row rowScanner) (*Domain, error) {
	var d Domain
	var outboundConfigJSON []byte
	if err := row.Scan(
		&d.ID, &d.Name, &d.HMACSecret, &d.OutboundProvider,
		&outboundConfigJSON, &d.CreatedAt, &d.UpdatedAt,
	); err != nil {
		return nil, err
	}
	var err error
	if d.HMACSecret, err = r.decode(d.ID, "hmac_secret", d.HMACSecret); err != nil {
		return nil, err
	}
	config, err := r.decode(d.ID, "outbound_config", string(outboundConfigJSON))
	if err != nil {
		return nil, err
	}
	d.OutboundConfig = []byte(config)
	return &d, nil
}

// sealed returns d's secret and relay config as they are stored
func (r *Repository) sealed(d *Domain) (secret string, config []byte, err error) {
	if secret, err = r.encode(d.ID, "hmac_secret", d.HMACSecret); err != nil {
		return "", nil, err
	}
	c := string(d.OutboundConfig)
	if c != "" && c != "{}" {
		if c, err = r.encode(d.ID, "outbound_config", c); err != nil {
			return "", nil, err
		}
	}
	return secret, []byte(c), nil
}

func (r *Repository) list(ctx context.Context, where string, args ...any) ([]Domain, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+domainColumns+` FROM domains WHERE deleted_at IS NULL`+where+` ORDER BY created_at DESC`,
		args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query domains: %w", err)
	}
	defer rows.Close()

	domains := []Domain{}
	for rows.Next() {
		d, err := r.scanDomain(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan domain: %w", err)
		}
		domains = append(domains, *d)
	}
	return domains, rows.Err()
}

// List returns all active (non-deleted) domains across every account
func (r *Repository) List(ctx context.Context) ([]Domain, error) {
	return r.list(ctx, "")
}

// ListByNames returns the active domains among names
func (r *Repository) ListByNames(ctx context.Context, names []string) ([]Domain, error) {
	if len(names) == 0 {
		return []Domain{}, nil
	}
	args := make([]any, len(names))
	for i, n := range names {
		args[i] = n
	}
	return r.list(ctx, " AND name IN (?"+strings.Repeat(", ?", len(names)-1)+")", args...)
}

func (r *Repository) get(ctx context.Context, where string, arg string) (*Domain, error) {
	d, err := r.scanDomain(r.db.QueryRowContext(ctx,
		`SELECT `+domainColumns+` FROM domains WHERE `+where+` AND deleted_at IS NULL`, arg))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // Not found
		}
		return nil, fmt.Errorf("failed to get domain: %w", err)
	}
	return d, nil
}

// GetByID retrieves a domain by ID
func (r *Repository) GetByID(ctx context.Context, id string) (*Domain, error) {
	return r.get(ctx, "id = ?", id)
}

// GetByName retrieves a domain by name (case-insensitive)
func (r *Repository) GetByName(ctx context.Context, name string) (*Domain, error) {
	return r.get(ctx, "name = ? COLLATE NOCASE", name)
}

// Get is an alias of GetByName kept for existing callers.
func (r *Repository) Get(ctx context.Context, name string) (*Domain, error) {
	return r.GetByName(ctx, name)
}

// Create adds a new domain. A soft-deleted row with the same name is reused,
// since the name column is UNIQUE.
func (r *Repository) Create(ctx context.Context, domain *Domain) error {
	if domain.ID == "" {
		domain.ID = uuid.New().String()
	}

	now := time.Now()
	if domain.CreatedAt.IsZero() {
		domain.CreatedAt = now
	}
	domain.UpdatedAt = now
	secret, config, err := r.sealed(domain)
	if err != nil {
		return err
	}

	res, err := r.db.ExecContext(ctx, `
		UPDATE domains
		SET id = ?, hmac_secret = ?, outbound_provider = ?, outbound_config = ?,
		    created_at = ?, updated_at = ?, deleted_at = NULL
		WHERE name = ? AND deleted_at IS NOT NULL`,
		domain.ID, secret, domain.OutboundProvider, config,
		domain.CreatedAt, domain.UpdatedAt, domain.Name,
	)
	if err != nil {
		return fmt.Errorf("failed to create domain: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}

	query := `
		INSERT INTO domains (id, name, hmac_secret, outbound_provider, outbound_config, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`

	_, err = r.db.ExecContext(ctx, query,
		domain.ID, domain.Name, secret,
		domain.OutboundProvider, config,
		domain.CreatedAt, domain.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return ErrExists
		}
		return fmt.Errorf("failed to create domain: %w", err)
	}
	return nil
}

// Update updates the configuration for a domain
func (r *Repository) Update(ctx context.Context, domain *Domain) error {
	query := `
		UPDATE domains
		SET hmac_secret = ?, outbound_provider = ?, outbound_config = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL
	`

	domain.UpdatedAt = time.Now()
	secret, config, err := r.sealed(domain)
	if err != nil {
		return err
	}

	_, err = r.db.ExecContext(ctx, query,
		secret, domain.OutboundProvider, config,
		domain.UpdatedAt, domain.ID,
	)
	if err != nil {
		return fmt.Errorf("failed to update domain: %w", err)
	}
	return nil
}

// Delete performs a soft delete on a domain
func (r *Repository) Delete(ctx context.Context, id string) error {
	query := `UPDATE domains SET deleted_at = ? WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, time.Now(), id)
	if err != nil {
		return fmt.Errorf("failed to delete domain: %w", err)
	}
	return nil
}
