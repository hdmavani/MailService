package cftoken

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/db"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func TestSealerRoundTripAndBinding(t *testing.T) {
	s, err := NewSealer(testKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := s.Seal("row-1", "cf-secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "cf-secret-token") {
		t.Fatal("sealed value contains the token")
	}
	if got, err := s.Open("row-1", sealed); err != nil || got != "cf-secret-token" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	// Copied onto another row, it doesn't open
	if _, err := s.Open("row-2", sealed); !errors.Is(err, ErrCannotOpen) {
		t.Fatalf("opened under another id: %v", err)
	}
	// Nor under another key
	other, _ := NewSealer(strings.Repeat("ab", 32))
	if _, err := other.Open("row-1", sealed); !errors.Is(err, ErrCannotOpen) {
		t.Fatalf("opened under another key: %v", err)
	}
	for _, bad := range []string{"", "abc", strings.Repeat("zz", 32), strings.Repeat("ab", 16)} {
		if _, err := NewSealer(bad); err == nil {
			t.Errorf("key %q accepted", bad)
		}
	}
}

func openDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.New("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	database := openDB(t)
	sealer, _ := NewSealer(testKey)
	s := NewStore(database, sealer)

	tok, err := s.Create(ctx, "Main account", "cf-secret-abcd", "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	if tok.Hint != "…abcd" {
		t.Errorf("hint = %q", tok.Hint)
	}

	// The token is stored encrypted, not as written
	var sealed string
	database.QueryRow(`SELECT sealed FROM cloudflare_tokens WHERE id = ?`, tok.ID).Scan(&sealed)
	if sealed == "" || strings.Contains(sealed, "cf-secret") {
		t.Fatalf("stored value = %q", sealed)
	}
	if got, err := s.Secret(ctx, tok.ID); err != nil || got != "cf-secret-abcd" {
		t.Fatalf("Secret = %q, %v", got, err)
	}

	// A store with a different key can list but not read it
	wrong, _ := NewSealer(strings.Repeat("ab", 32))
	if _, err := NewStore(database, wrong).Secret(ctx, tok.ID); !errors.Is(err, ErrCannotOpen) {
		t.Fatalf("read with the wrong key: %v", err)
	}

	// Without a key nothing is saved or read, but deleting still works
	off := NewStore(database, nil)
	if _, err := off.Create(ctx, "x", "y-token", "a"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("saved without a key: %v", err)
	}
	if _, err := off.Secret(ctx, tok.ID); !errors.Is(err, ErrDisabled) {
		t.Fatalf("read without a key: %v", err)
	}
	if err := off.Delete(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Secret(ctx, tok.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted token still readable: %v", err)
	}

	// The cap holds
	for i := 0; i < MaxTokens; i++ {
		if _, err := s.Create(ctx, "t", "cf-token-xxxx", "a"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(ctx, "t", "cf-token-xxxx", "a"); !errors.Is(err, ErrLimit) {
		t.Fatalf("over the cap: %v", err)
	}
}
