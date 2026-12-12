package domain

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Domain represents a configured email domain
type Domain struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	HMACSecret       string          `json:"hmac_secret"`
	OutboundProvider string          `json:"outbound_provider"` // "smtp" or "" (none)
	OutboundConfig   json.RawMessage `json:"outbound_config"`   // Provider-specific config (SMTP only)
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	DeletedAt        *time.Time      `json:"deleted_at,omitempty"`
}

var hostnamePattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeName trims and lowercases a domain name.
func NormalizeName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

// ValidName reports whether s is a plain hostname. Domain names become
// directory names in the mail store, so anything else is rejected.
func ValidName(s string) bool {
	return len(s) <= 253 && hostnamePattern.MatchString(s)
}

// ValidProvider reports whether p names a supported outbound provider
// ("" and "none" mean inbound only).
func ValidProvider(p string) bool {
	switch p {
	case "", "none", "smtp":
		return true
	}
	return false
}

// DefaultSMTPPort is used when a relay config has no port: submission with
// STARTTLS, which every relay provider offers
const DefaultSMTPPort = 587

// OutboundConfigSMTP defines configuration for SMTP provider
type OutboundConfigSMTP struct {
	Host string `json:"smtp_host"`
	Port int    `json:"smtp_port"`
	User string `json:"smtp_user"`
	Pass string `json:"smtp_pass"`
}
