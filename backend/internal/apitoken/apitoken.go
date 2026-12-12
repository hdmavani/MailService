// Package apitoken holds agent access tokens: credentials a user creates so
// an agent harness (an MCP client, a script, another service) can work with
// their mail without the account password.
//
// A token is random, shown once when it is created, and stored only as a
// SHA-256 hash. It carries a fixed set of scopes and an expiry, and it acts
// as its user with a plain user's rights even when that user is an admin:
// it reaches only the mail of the user's own addresses and sends only as them.
package apitoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Prefix starts every token, so it can't be mistaken for a login session and
// secret scanners can spot one that leaked
const Prefix = "mvat_"

// Scopes a token can be given. A token can do nothing beyond its scopes.
const (
	ScopeRead   = "mail:read"   // list, search and read mail
	ScopeDraft  = "mail:draft"  // save drafts for a person to review and send
	ScopeModify = "mail:modify" // mark read or unread, archive, restore, move to trash
	ScopeSend   = "mail:send"   // send mail as the user's own addresses
)

// AllScopes lists every scope, in the order they are shown
var AllScopes = []string{ScopeRead, ScopeDraft, ScopeModify, ScopeSend}

// Limits on tokens
const (
	MaxPerUser      = 20                   // active tokens one account may hold
	MaxLifetime     = 365 * 24 * time.Hour // no token lives longer than this
	DefaultLifetime = 90 * 24 * time.Hour
	MaxNameLength   = 64
	hintLength      = len(Prefix) + 6
	secretBytes     = 32 // 256 bits
)

var (
	ErrNotFound      = errors.New("token not found")
	ErrInvalidName   = fmt.Errorf("name is required, at most %d characters", MaxNameLength)
	ErrInvalidScopes = errors.New("choose at least one scope: " + strings.Join(AllScopes, ", "))
	ErrInvalidExpiry = errors.New("expiry must be between 1 and 365 days")
	ErrTooMany       = fmt.Errorf("an account can hold at most %d active tokens; revoke one first", MaxPerUser)
)

// Token is one agent access token, without its secret
type Token struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"` // the token's first characters
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP string     `json:"last_used_ip,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// Has reports whether the token was given scope
func (t *Token) Has(scope string) bool { return slices.Contains(t.Scopes, scope) }

// Usable reports whether the token is neither revoked nor expired at now
func (t *Token) Usable(now time.Time) bool {
	return t.RevokedAt == nil && now.Before(t.ExpiresAt)
}

// Generate makes a new token secret and returns it with its stored hash
func Generate() (secret, hash string, err error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("failed to generate token: %w", err)
	}
	secret = Prefix + base64.RawURLEncoding.EncodeToString(b)
	return secret, Hash(secret), nil
}

// Hash returns the value stored for a token secret. The secret has 256 bits
// of entropy, so a plain SHA-256 is enough: it can't be guessed from its hash.
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Hint returns the part of a secret that is kept to tell tokens apart
func Hint(secret string) string {
	if len(secret) < hintLength {
		return secret
	}
	return secret[:hintLength]
}

// LooksLike reports whether a bearer credential is an agent token rather than
// a login session
func LooksLike(credential string) bool { return strings.HasPrefix(credential, Prefix) }

// NormalizeName trims a token name and checks it
func NormalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength || strings.ContainsAny(name, "\r\n\t") {
		return "", ErrInvalidName
	}
	return name, nil
}

// NormalizeScopes checks a requested scope list and returns it deduplicated,
// in the order of AllScopes
func NormalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrInvalidScopes
	}
	for _, s := range scopes {
		if !slices.Contains(AllScopes, s) {
			return nil, fmt.Errorf("unknown scope %q: %w", s, ErrInvalidScopes)
		}
	}
	var out []string
	for _, s := range AllScopes {
		if slices.Contains(scopes, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// Lifetime converts a requested expiry in days, 0 meaning the default
func Lifetime(days int) (time.Duration, error) {
	if days == 0 {
		return DefaultLifetime, nil
	}
	d := time.Duration(days) * 24 * time.Hour
	if days < 0 || d > MaxLifetime {
		return 0, ErrInvalidExpiry
	}
	return d, nil
}
