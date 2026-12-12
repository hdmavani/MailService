package db

import (
	"path/filepath"
	"strings"
	"testing"
)

// The shipped DSN once asked for WAL in a form this driver ignores, so mail
// ran in rollback-journal mode with no busy timeout. New must turn both on
// whatever the DSN says, and keep a value the operator set.
func TestSQLiteSettings(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		dsn         string
		busyTimeout int
	}{
		{"file:" + filepath.Join(dir, "plain.db") + "?mode=rwc", 5000},
		{"file:" + filepath.Join(dir, "old.db") + "?mode=rwc&_journal_mode=WAL", 5000},
		{"file:" + filepath.Join(dir, "own.db") + "?mode=rwc&_pragma=busy_timeout(9000)", 9000},
		{filepath.Join(dir, "bare.db"), 5000},
	}
	for _, c := range cases {
		database, err := New("sqlite", c.dsn)
		if err != nil {
			t.Fatalf("%s: %v", c.dsn, err)
		}
		var mode string
		var timeout int
		if err := database.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
			t.Fatal(err)
		}
		if err := database.QueryRow(`PRAGMA busy_timeout`).Scan(&timeout); err != nil {
			t.Fatal(err)
		}
		database.Close()
		if mode != "wal" {
			t.Errorf("%s: journal_mode = %q, want wal", c.dsn, mode)
		}
		if timeout != c.busyTimeout {
			t.Errorf("%s: busy_timeout = %d, want %d", c.dsn, timeout, c.busyTimeout)
		}
	}
}

func TestOnlySQLite(t *testing.T) {
	_, err := New("postgres", "postgres://localhost/mail")
	if err == nil || !strings.Contains(err.Error(), "only sqlite") {
		t.Fatalf("postgres: err = %v, want only sqlite error", err)
	}
}
