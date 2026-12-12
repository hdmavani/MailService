package domain

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/db"
)

func setup(t *testing.T) (*db.DB, *cftoken.Sealer) {
	t.Helper()
	d, err := db.New("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s, err := cftoken.NewSealer(strings.Repeat("1f", 32))
	if err != nil {
		t.Fatal(err)
	}
	return d, s
}

func raw(t *testing.T, d *db.DB, id string) (secret, config string) {
	t.Helper()
	if err := d.QueryRow(`SELECT hmac_secret, CAST(outbound_config AS TEXT) FROM domains WHERE id = ?`, id).Scan(&secret, &config); err != nil {
		t.Fatal(err)
	}
	return secret, config
}

func TestSecretsEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	database, sealer := setup(t)
	repo := NewRepository(database)
	repo.SetSealer(sealer)

	cfg, _ := json.Marshal(OutboundConfigSMTP{Host: "smtp.relay.test", Port: 587, User: "u", Pass: "relay-secret-pass"})
	d := &Domain{Name: "example.com", HMACSecret: "signing-secret-value", OutboundProvider: "smtp", OutboundConfig: cfg}
	if err := repo.Create(ctx, d); err != nil {
		t.Fatal(err)
	}

	secret, config := raw(t, database, d.ID)
	if !strings.HasPrefix(secret, sealedPrefix) || strings.Contains(secret, "signing-secret") ||
		!strings.HasPrefix(config, sealedPrefix) || strings.Contains(config, "relay-secret") {
		t.Fatalf("stored in the clear: %q %q", secret, config)
	}

	got, err := repo.GetByName(ctx, "example.com")
	if err != nil || got.HMACSecret != "signing-secret-value" || !strings.Contains(string(got.OutboundConfig), "relay-secret-pass") {
		t.Fatalf("read back %+v, %v", got, err)
	}

	// Without the key, or with another one, they can't be read
	if _, err := NewRepository(database).GetByID(ctx, d.ID); !errors.Is(err, ErrNoKey) {
		t.Errorf("read without a key: %v", err)
	}
	other := NewRepository(database)
	wrong, _ := cftoken.NewSealer(strings.Repeat("2e", 32))
	other.SetSealer(wrong)
	if _, err := other.GetByID(ctx, d.ID); err == nil {
		t.Error("read with the wrong key")
	}
}

func TestEncryptStoredUpgradesPlaintext(t *testing.T) {
	ctx := context.Background()
	database, sealer := setup(t)

	// Written by an older version, without a key
	plain := NewRepository(database)
	cfg := json.RawMessage(`{"smtp_host":"h","smtp_pass":"relay-secret-pass"}`)
	a := &Domain{Name: "a.test", HMACSecret: "secret-a", OutboundConfig: cfg}
	b := &Domain{Name: "b.test", HMACSecret: "secret-b", OutboundConfig: json.RawMessage("{}")}
	for _, d := range []*Domain{a, b} {
		if err := plain.Create(ctx, d); err != nil {
			t.Fatal(err)
		}
	}

	repo := NewRepository(database)
	repo.SetSealer(sealer)
	n, err := repo.EncryptStored(ctx)
	if err != nil || n != 2 {
		t.Fatalf("encrypted %d, %v", n, err)
	}
	if n, _ := repo.EncryptStored(ctx); n != 0 {
		t.Errorf("second run changed %d", n)
	}
	for _, d := range []*Domain{a, b} {
		secret, _ := raw(t, database, d.ID)
		if !strings.HasPrefix(secret, sealedPrefix) {
			t.Errorf("%s secret still plain: %q", d.Name, secret)
		}
		got, err := repo.GetByID(ctx, d.ID)
		if err != nil || got.HMACSecret != d.HMACSecret {
			t.Errorf("%s read back %+v, %v", d.Name, got, err)
		}
	}
	if _, config := raw(t, database, a.ID); strings.Contains(config, "relay-secret") {
		t.Errorf("SMTP password still plain: %q", config)
	}
}
