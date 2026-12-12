package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestFreshInstall(t *testing.T) {
	database, err := New("sqlite", "file:"+filepath.Join(t.TempDir(), "fresh.db")+"?mode=rwc")
	if err != nil {
		t.Fatalf("migrating an empty database: %v", err)
	}
	defer database.Close()

	var mailboxes, applied int
	if err := database.QueryRow(`SELECT COUNT(*) FROM mailboxes`).Scan(&mailboxes); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if mailboxes != 0 {
		t.Errorf("fresh install has %d mailboxes, want 0", mailboxes)
	}
	if applied != len(migrations) {
		t.Errorf("recorded migrations = %d, want %d", applied, len(migrations))
	}
}

// Production databases predate schema_migrations: migrations up to 000006
// were applied by hand and nothing was recorded. Upgrading one must apply
// the later migrations and hand existing mail to the oldest admin.
func TestUpgradeFromUntrackedSchema(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "legacy.db") + "?mode=rwc"

	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	for _, file := range migrations[:6] {
		stmts, err := migrationsFS.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(string(stmts)); err != nil {
			t.Fatalf("building legacy schema with %s: %v", file, err)
		}
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at) VALUES
			('admin-1', 'admin', 'x', 'admin', '2026-01-01 00:00:00'),
			('admin-2', 'second', 'x', 'admin', '2026-02-01 00:00:00')`,
		`INSERT INTO domains (id, name, hmac_secret) VALUES ('d1', 'example.com', 's')`,
		`INSERT INTO emails (id, domain, mailbox, received_at, file_path) VALUES
			('e1', 'example.com', 'hi@example.com', '2026-01-02 00:00:00', 'example.com/hi@example.com/e1.eml')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("seeding legacy data: %v", err)
		}
	}
	raw.Close()

	database, err := New("sqlite", dsn)
	if err != nil {
		t.Fatalf("upgrading legacy database: %v", err)
	}
	defer database.Close()

	var emailOwner, status string
	for query, dest := range map[string]*string{
		`SELECT owner_id FROM emails WHERE id = 'e1'`:   &emailOwner,
		`SELECT status FROM users WHERE id = 'admin-2'`: &status,
	} {
		if err := database.QueryRow(query).Scan(dest); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	if emailOwner != "admin-1" {
		t.Errorf("existing mail owned by %q, want the oldest admin", emailOwner)
	}
	if status != "active" {
		t.Errorf("existing accounts got status %q, want active", status)
	}
	for _, c := range [][2]string{{"domains", "owner_id"}, {"users", "plan_id"}} {
		if ok, err := database.checkColumnExists(c[0], c[1]); err != nil || ok {
			t.Errorf("%s.%s still exists (err %v)", c[0], c[1], err)
		}
	}
	if ok, err := database.checkTableExists("plans"); err != nil || ok {
		t.Errorf("plans table still exists (err %v)", err)
	}

	var applied int
	if err := database.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(migrations) {
		t.Errorf("recorded migrations = %d, want %d", applied, len(migrations))
	}
}

// Before mailboxes, a customer owned whole domains. Upgrading gives them the
// addresses that have received mail on those domains, so their inbox is
// unchanged; admins need none since they read everything.
func TestUpgradeKeepsCustomerAddresses(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "multi.db") + "?mode=rwc"

	// A database at the multi-user schema, before mailboxes
	database, err := New("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`DROP TABLE mailboxes`,
		`DELETE FROM schema_migrations WHERE version = 'migrations/000009_mailboxes.up.sql'`,
		`ALTER TABLE domains ADD COLUMN owner_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN plan_id TEXT NOT NULL DEFAULT 'free'`,
		`CREATE INDEX idx_domains_owner ON domains(owner_id)`,
		`CREATE TABLE plans (id TEXT PRIMARY KEY)`,
		`CREATE TABLE usage_monthly (user_id TEXT, period TEXT)`,
		`INSERT INTO users (id, username, password_hash, role) VALUES ('op', 'op', 'x', 'admin'), ('cust', 'cust', 'x', 'user')`,
		`INSERT INTO domains (id, name, owner_id) VALUES ('d1', 'cust.example', 'cust'), ('d2', 'ops.example', 'op')`,
		`INSERT INTO emails (id, owner_id, domain, mailbox, received_at, file_path) VALUES
			('e1', 'cust', 'cust.example', 'Sales@Cust.example', '2026-01-02', 'a'),
			('e2', 'cust', 'cust.example', 'sales@cust.example', '2026-01-03', 'b'),
			('e3', 'cust', 'cust.example', 'sent', '2026-01-04', 'c'),
			('e4', 'op', 'ops.example', 'root@ops.example', '2026-01-05', 'd')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	raw.Close()

	database, err = New("sqlite", dsn)
	if err != nil {
		t.Fatalf("upgrading: %v", err)
	}
	defer database.Close()

	rows, err := database.Query(`SELECT address, user_id FROM mailboxes ORDER BY address`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var address, userID string
		if err := rows.Scan(&address, &userID); err != nil {
			t.Fatal(err)
		}
		got = append(got, address+"="+userID)
	}
	if len(got) != 1 || got[0] != "sales@cust.example=cust" {
		t.Errorf("mailboxes after upgrade = %v, want only sales@cust.example for the customer", got)
	}
}
