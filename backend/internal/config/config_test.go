package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shipped example must load once the operator fills in a real secret,
// and must be refused while it still carries the placeholder.
func TestExampleConfig(t *testing.T) {
	example, err := os.ReadFile(filepath.Join("..", "..", "configs", "maild.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(body string) string {
		p := filepath.Join(dir, "maild.yaml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv("MAIL_JWT_SECRET", "")

	if _, err := Load(write(string(example))); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("example with placeholder secret: err = %v, want placeholder error", err)
	}

	filled := strings.Replace(string(example), "CHANGE_ME_RUN_openssl_rand_hex_32", strings.Repeat("ab", 32), 1)
	cfg, err := Load(write(filled))
	if err != nil {
		t.Fatalf("example with real secret: %v", err)
	}
	if cfg.Server.Port != 9876 {
		t.Errorf("port = %d, want 9876 (nginx.conf.example proxies there)", cfg.Server.Port)
	}
	if cfg.Web.Root != "" {
		t.Errorf("web.root = %q, want empty: the example serves the embedded dashboard", cfg.Web.Root)
	}

	// MAIL_WEB_ROOT serves a dashboard export from disk instead
	t.Setenv("MAIL_WEB_ROOT", "/srv/dashboard")
	cfg, err = Load(write(filled))
	if err != nil {
		t.Fatalf("MAIL_WEB_ROOT: %v", err)
	}
	if cfg.Web.Root != "/srv/dashboard" {
		t.Errorf("MAIL_WEB_ROOT: web.root = %q, want /srv/dashboard", cfg.Web.Root)
	}
	t.Setenv("MAIL_WEB_ROOT", "")

	// Only SQLite is built in: postgres is refused at load, not at first query
	pg := strings.Replace(filled, `type: "sqlite"`, `type: "postgres"`, 1)
	if _, err := Load(write(pg)); err == nil || !strings.Contains(err.Error(), "only sqlite") {
		t.Errorf("postgres config: err = %v, want only sqlite error", err)
	}

	// MAIL_JWT_SECRET replaces the placeholder without editing the file
	t.Setenv("MAIL_JWT_SECRET", strings.Repeat("cd", 32))
	if _, err := Load(write(string(example))); err != nil {
		t.Fatalf("placeholder overridden by MAIL_JWT_SECRET: %v", err)
	}
}

func TestCloudflareTokenKey(t *testing.T) {
	valid := func(key string) error {
		c := &Config{
			Server:     ServerConfig{Port: 9876},
			Storage:    StorageConfig{Root: "/tmp/m"},
			Database:   DatabaseConfig{DSN: "file:x"},
			Security:   SecurityConfig{CloudflareIPs: []string{"192.0.2.0/24"}},
			Auth:       AuthConfig{JWTSecret: "s"},
			Cloudflare: CloudflareConfig{TokenKey: key},
		}
		return c.Validate()
	}
	if err := valid(""); err != nil {
		t.Errorf("no key: %v", err)
	}
	if err := valid(strings.Repeat("ab", 32)); err != nil {
		t.Errorf("good key: %v", err)
	}
	for _, bad := range []string{"CHANGE_ME", strings.Repeat("ab", 16), strings.Repeat("zz", 32)} {
		if valid(bad) == nil {
			t.Errorf("key %q accepted", bad)
		}
	}
}
