package db

import (
	"database/sql"
	"embed"
	"fmt"
	"strings"

	_ "modernc.org/sqlite" // SQLite driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// DB wraps the database connection pool
type DB struct {
	*sql.DB
}

// New creates a new database connection and runs migrations
func New(dbType, dsn string) (*DB, error) {
	if dbType != "sqlite" {
		return nil, fmt.Errorf("unsupported database type %q: only sqlite is supported", dbType)
	}
	dsn = sqliteDSN(dsn)

	// Open database connection
	sqlDB, err := sql.Open(dbType, dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Test connection
	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	// SQLite works best with a single connection to avoid SQLITE_BUSY errors
	sqlDB.SetMaxOpenConns(1)

	db := &DB{sqlDB}

	// Run migrations
	if err := db.RunMigrations(); err != nil {
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	return db, nil
}

// sqliteDSN adds the settings maild relies on to a SQLite DSN, unless it
// already sets them: WAL, so readers (backups, the dashboard) don't block
// inbound writes, and a busy timeout, so another process (create-admin,
// import-eml, sqlite3) holding a lock makes a write wait instead of fail.
// The driver (modernc.org/sqlite) reads them only as _pragma=name(value);
// the _journal_mode=WAL parameter older configs carry is ignored by it.
// Both are applied to every new connection.
func sqliteDSN(dsn string) string {
	add := func(dsn, name, value string) string {
		if strings.Contains(dsn, "_pragma="+name+"(") {
			return dsn
		}
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "_pragma=" + name + "(" + value + ")"
	}
	dsn = add(dsn, "journal_mode", "WAL")
	return add(dsn, "busy_timeout", "5000")
}

// migrations are applied in order, each at most once.
var migrations = []string{
	"migrations/000001_initial_schema.up.sql",
	"migrations/000002_add_users.up.sql",
	"migrations/000003_settings_domain_secrets.up.sql",
	"migrations/000004_domain_sender_config.up.sql",
	"migrations/000005_refactor_domains.up.sql",
	"migrations/000006_add_upstream_message_id.up.sql",
	"migrations/000007_multi_user.up.sql",
	"migrations/000008_templates.up.sql",
	"migrations/000009_mailboxes.up.sql",
	"migrations/000010_token_version.up.sql",
	"migrations/000011_api_tokens.up.sql",
	"migrations/000012_cloudflare_tokens.up.sql",
	"migrations/000013_blocked_senders.up.sql",
	"migrations/000014_sessions.up.sql",
	"migrations/000015_favorites_tags.up.sql",
	"migrations/000016_contacts.up.sql",
	"migrations/000017_two_factor.up.sql",
	"migrations/000018_threads.up.sql",
	"migrations/000019_signatures.up.sql",
	"migrations/000020_scheduled_send.up.sql",
	"migrations/000021_retention.up.sql",
	"migrations/000022_search.up.sql",
	"migrations/000023_rules.up.sql",
	"migrations/000024_webhooks.up.sql",
	"migrations/000025_codes_server_blocks.up.sql",
}

// RunMigrations executes database migrations
func (db *DB) RunMigrations() error {
	// 1. Create schema_migrations table
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("failed to create schema_migrations table: %w", err)
	}

	// 2. Record migrations that older deployments applied by hand
	if err := db.markLegacyMigrations(); err != nil {
		return err
	}

	// 3. Run pending migrations
	for _, file := range migrations {
		// Check if already applied
		var applied int
		err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", file).Scan(&applied)
		if err != nil {
			return fmt.Errorf("failed to check migration status for %s: %w", file, err)
		}
		if applied > 0 {
			continue // Skip
		}

		// Read migration file
		migrationSQL, err := migrationsFS.ReadFile(file)
		if err != nil {
			return fmt.Errorf("failed to read migration file %s: %w", file, err)
		}

		if err := db.applyMigration(file, string(migrationSQL)); err != nil {
			return err
		}
	}

	return nil
}

// applyMigration runs one migration and records it in a single transaction,
// so a failure part-way through leaves nothing behind to trip the next start.
func (db *DB) applyMigration(file, migrationSQL string) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin migration %s: %w", file, err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(migrationSQL); err != nil {
		return fmt.Errorf("failed to execute migration %s: %w", file, err)
	}
	if _, err := tx.Exec("INSERT INTO schema_migrations (version) VALUES (?)", file); err != nil {
		return fmt.Errorf("failed to record migration %s: %w", file, err)
	}

	return tx.Commit()
}

// markLegacyMigrations records migrations that were applied before
// schema_migrations existed, detected by the tables and columns they created.
func (db *DB) markLegacyMigrations() error {
	column := func(table, name string) func() (bool, error) {
		return func() (bool, error) { return db.checkColumnExists(table, name) }
	}
	either := func(a, b func() (bool, error)) func() (bool, error) {
		return func() (bool, error) {
			if ok, err := a(); err != nil || ok {
				return ok, err
			}
			return b()
		}
	}

	legacy := []struct {
		file    string
		applied func() (bool, error)
	}{
		{"migrations/000001_initial_schema.up.sql", column("domains", "outbound_provider")},
		{"migrations/000002_add_users.up.sql", func() (bool, error) { return db.checkTableExists("users") }},
		{"migrations/000003_settings_domain_secrets.up.sql", column("domains", "hmac_secret")},
		{"migrations/000004_domain_sender_config.up.sql", either(column("domains", "sender_config"), column("domains", "outbound_provider"))},
		{"migrations/000005_refactor_domains.up.sql", column("domains", "outbound_provider")},
		{"migrations/000006_add_upstream_message_id.up.sql", column("emails", "upstream_message_id")},
	}

	for _, m := range legacy {
		applied, err := m.applied()
		if err != nil {
			return fmt.Errorf("failed to inspect schema for %s: %w", m.file, err)
		}
		if !applied {
			continue
		}
		if _, err := db.Exec("INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)", m.file); err != nil {
			return fmt.Errorf("failed to mark migration %s as done: %w", m.file, err)
		}
	}

	return nil
}

func (db *DB) checkTableExists(table string) (bool, error) {
	var name string
	err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (db *DB) checkColumnExists(table, column string) (bool, error) {
	// SQLite specific check
	var count int
	query := fmt.Sprintf("SELECT count(*) FROM pragma_table_info('%s') WHERE name='%s'", table, column)
	err := db.QueryRow(query).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// Close gracefully closes the database connection
func (db *DB) Close() error {
	return db.DB.Close()
}
