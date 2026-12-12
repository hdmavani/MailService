package auth

import "github.com/golang-jwt/jwt/v5"

// Claims represents the JWT claims
type Claims struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	// TokenVersion must equal the account's current token_version; a
	// password change bumps it and so revokes this token. Tokens issued
	// before versions existed decode as 0, matching untouched accounts.
	TokenVersion int `json:"tv"`
	// SessionID names the dashboard session this token belongs to; signing
	// out ends it. Empty in tokens issued before sessions existed.
	SessionID string `json:"sid,omitempty"`
	jwt.RegisteredClaims
}
