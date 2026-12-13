package config

import (
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config holds all application configuration
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Storage  StorageConfig  `yaml:"storage"`
	Database DatabaseConfig `yaml:"database"`
	Security SecurityConfig `yaml:"security"`
	Logger   LoggerConfig   `yaml:"logger"`
	Auth     AuthConfig     `yaml:"auth"`
	Web      WebConfig      `yaml:"web"`
	// Cloudflare holds settings for setting up domains in Cloudflare
	Cloudflare CloudflareConfig `yaml:"cloudflare"`
	// Backup sets up the daily database snapshot
	Backup BackupConfig `yaml:"backup"`
	// Update is where the dashboard's Updates page finds the updater
	Update UpdateConfig `yaml:"update"`
}

// UpdateConfig defines installing new releases from the dashboard
// (Settings -> Updates). maild never replaces itself: it writes a request
// that the root updater installed by install.sh picks up
// (mailservice-update.path), and reads that updater's state from StateDir.
type UpdateConfig struct {
	StateDir string `yaml:"state_dir"` // default /var/lib/mailservice-update
	Disabled bool   `yaml:"disabled"`  // show the version only, no checks or installs
}

// BackupConfig defines the daily database snapshot. maild writes it next to
// the database by default ("backups" beside mail.db) and keeps the last
// seven. It protects against a bad upgrade or a mistake, not against losing
// the disk: download a full backup (Settings -> Backups) or copy the
// mailstore and a snapshot to another machine for that.
type BackupConfig struct {
	Dir      string `yaml:"dir"`      // where snapshots go; default: "backups" beside the database
	Keep     int    `yaml:"keep"`     // how many to keep (default 7)
	Disabled bool   `yaml:"disabled"` // no snapshots at all
}

// CloudflareConfig defines how stored credentials are kept
type CloudflareConfig struct {
	// TokenKey encrypts the credentials maild stores: saved Cloudflare API
	// tokens, domain signing secrets and SMTP passwords (64 hex characters,
	// openssl rand -hex 32). Without it, tokens can only be used once and
	// domain secrets are stored unencrypted. Changing or losing it makes
	// encrypted values unreadable.
	TokenKey string `yaml:"token_key"`
}

// ServerConfig defines HTTP server settings
type ServerConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

// StorageConfig defines email storage settings
type StorageConfig struct {
	Root         string `yaml:"root"`           // Base directory for .eml files
	MaxSizeBytes int64  `yaml:"max_size_bytes"` // Maximum email size
}

// DatabaseConfig defines database connection settings
type DatabaseConfig struct {
	Type string `yaml:"type"` // "sqlite" (the only one supported)
	DSN  string `yaml:"dsn"`  // Connection string
}

// SecurityConfig defines security settings
type SecurityConfig struct {
	CloudflareIPs []string `yaml:"cloudflare_ips"` // Allowed Cloudflare IP ranges
	// Reverse proxies in front of maild (nginx) whose X-Forwarded-For is
	// trusted. Defaults to loopback; forwarding headers from anywhere else
	// are ignored.
	TrustedProxies    []string `yaml:"trusted_proxies"`
	TimestampSkewSecs int      `yaml:"timestamp_skew_secs"` // Max timestamp skew (default: 300)
}

// WebConfig defines how the dashboard is served. maild serves it on the same
// port as the API, from the copy embedded at build time.
type WebConfig struct {
	// Root, when set, serves the dashboard from this directory (the output of
	// `npm run build` in frontend/) instead of the embedded copy
	Root string `yaml:"root"`
}

// LoggerConfig defines logging settings
type LoggerConfig struct {
	Level string `yaml:"level"` // DEBUG, INFO, WARN, ERROR
}

// AuthConfig defines authentication settings
type AuthConfig struct {
	JWTSecret string `yaml:"jwt_secret"` // Secret key for signing JWTs
}

// Load reads configuration from YAML file with environment variable overrides
func Load(path string) (*Config, error) {
	// Read config file
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	// Parse YAML
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	// Apply environment variable overrides
	applyEnvOverrides(&cfg)

	// Validate configuration
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	return &cfg, nil
}

// applyEnvOverrides allows environment variables to override config values
func applyEnvOverrides(cfg *Config) {
	if envPort := os.Getenv("MAIL_PORT"); envPort != "" {
		fmt.Sscanf(envPort, "%d", &cfg.Server.Port)
	}
	if envHost := os.Getenv("MAIL_HOST"); envHost != "" {
		cfg.Server.Host = envHost
	}
	if envStorageRoot := os.Getenv("MAIL_STORAGE_ROOT"); envStorageRoot != "" {
		cfg.Storage.Root = envStorageRoot
	}
	if envDBDSN := os.Getenv("MAIL_DB_DSN"); envDBDSN != "" {
		cfg.Database.DSN = envDBDSN
	}
	if envLogLevel := os.Getenv("MAIL_LOG_LEVEL"); envLogLevel != "" {
		cfg.Logger.Level = envLogLevel
	}
	if envJWTSecret := os.Getenv("MAIL_JWT_SECRET"); envJWTSecret != "" {
		cfg.Auth.JWTSecret = envJWTSecret
	}
	if envWebRoot := os.Getenv("MAIL_WEB_ROOT"); envWebRoot != "" {
		cfg.Web.Root = envWebRoot
	}
	if key := os.Getenv("MAIL_CLOUDFLARE_TOKEN_KEY"); key != "" {
		cfg.Cloudflare.TokenKey = key
	}
}

// Validate checks if the configuration is valid
func (c *Config) Validate() error {
	// Server validation
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("invalid server port: %d", c.Server.Port)
	}

	// Storage validation
	if c.Storage.Root == "" {
		return fmt.Errorf("storage root path is required")
	}
	if c.Storage.MaxSizeBytes <= 0 {
		c.Storage.MaxSizeBytes = 50 * 1024 * 1024 // Default: 50MB
	}

	// Database validation
	if c.Database.Type == "" {
		c.Database.Type = "sqlite" // Default to SQLite
	}
	if c.Database.Type != "sqlite" {
		return fmt.Errorf("unsupported database type %q: only sqlite is supported", c.Database.Type)
	}
	if c.Database.DSN == "" {
		return fmt.Errorf("database DSN is required")
	}

	// Security validation
	if len(c.Security.CloudflareIPs) == 0 {
		return fmt.Errorf("at least one Cloudflare IP range is required")
	}
	if c.Security.TimestampSkewSecs <= 0 {
		c.Security.TimestampSkewSecs = 300 // Default: 5 minutes
	}

	// Logger validation
	if c.Logger.Level == "" {
		c.Logger.Level = "INFO" // Default log level
	}

	// Auth validation
	if c.Auth.JWTSecret == "" {
		return fmt.Errorf("JWT secret is required")
	}
	// The example config ships a placeholder; anyone who knows it could
	// sign their own admin tokens, so never run with it
	if strings.HasPrefix(c.Auth.JWTSecret, "CHANGE_ME") {
		return fmt.Errorf("auth.jwt_secret is still the example placeholder; generate one with: openssl rand -hex 32")
	}

	// Optional, but when set it must be a usable AES-256 key
	if k := c.Cloudflare.TokenKey; k != "" {
		if b, err := hex.DecodeString(k); err != nil || len(b) != 32 {
			return fmt.Errorf("cloudflare.token_key must be 64 hex characters; generate one with: openssl rand -hex 32")
		}
	}

	return nil
}
