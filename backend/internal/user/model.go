package user

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// Roles
const (
	RoleAdmin = "admin" // operator: manages accounts, domains and addresses; reads all mail
	RoleUser  = "user"  // reads and sends only as the addresses assigned to them
)

// Account statuses
const (
	StatusActive    = "active"
	StatusSuspended = "suspended" // cannot sign in; existing sessions are rejected
)

// Password length bounds (bcrypt ignores everything past 72 bytes).
const (
	MinPasswordLength = 8
	MaxPasswordLength = 72
)

var (
	ErrInvalidUsername = errors.New("username must be 3-32 characters: lowercase letters, digits, '.', '_' or '-'")
	ErrInvalidEmail    = errors.New("email address is not valid")
	ErrWeakPassword    = errors.New("password must be between 8 and 72 characters")
	ErrInvalidRole     = errors.New("role must be 'admin' or 'user'")
	ErrInvalidStatus   = errors.New("status must be 'active' or 'suspended'")
)

// User represents a system user
type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Email        string `json:"email"`
	PasswordHash string `json:"-"` // Never expose password hash
	// TokenVersion is embedded in login tokens and bumped on every password
	// change, which invalidates all tokens issued before it
	TokenVersion int    `json:"-"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	// TwoFactor: sign-in also asks for a code from an authenticator app.
	// The secret itself is never loaded into User (see TOTPSecret).
	TwoFactor   bool       `json:"two_factor"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// IsAdmin reports whether the user can manage other accounts.
func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }

// IsActive reports whether the user may sign in and use the API.
func (u *User) IsActive() bool { return u.Status == StatusActive }

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// NormalizeUsername trims and lowercases a username so lookups are case-insensitive.
func NormalizeUsername(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// ValidateUsername checks a normalized username.
func ValidateUsername(s string) error {
	if !usernamePattern.MatchString(s) {
		return ErrInvalidUsername
	}
	return nil
}

// ValidateEmail accepts an empty value (email is optional) or a bare address.
func ValidateEmail(s string) error {
	if s == "" {
		return nil
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return ErrInvalidEmail
	}
	return nil
}

// ValidatePassword enforces the account password policy.
func ValidatePassword(s string) error {
	if len(s) < MinPasswordLength || len(s) > MaxPasswordLength {
		return ErrWeakPassword
	}
	return nil
}

// ValidateRole checks a role value.
func ValidateRole(s string) error {
	if s != RoleAdmin && s != RoleUser {
		return ErrInvalidRole
	}
	return nil
}

// ValidateStatus checks a status value.
func ValidateStatus(s string) error {
	if s != StatusActive && s != StatusSuspended {
		return ErrInvalidStatus
	}
	return nil
}
