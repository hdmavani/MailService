package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/user"
)

type contextKey string

const (
	userContextKey  contextKey = "user"
	tokenContextKey contextKey = "agent_token"
)

// Agent token limits. Tokens have 256 bits of entropy, so the failure limit
// isn't what keeps them safe; it stops a client hammering the database with
// made-up tokens. The request limit reins in an agent stuck in a loop.
const (
	tokenWindow          = 5 * time.Minute
	maxTokenFailuresByIP = 20
	maxRequestsPerToken  = 600
	touchInterval        = time.Minute // last-used time is recorded at most this often
)

// Middleware validates the bearer credential, a login session or an agent
// token, and loads the account it belongs to. The account is read on every
// request so that suspensions, role changes and password changes (which bump
// token_version and revoke agent tokens) apply immediately.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, credential, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		fromCookie := false
		if !ok || scheme != "Bearer" || credential == "" {
			// The dashboard's session cookie, which only carries login
			// sessions, never agent tokens
			c, err := r.Cookie(SessionCookie)
			if err != nil || c.Value == "" || apitoken.LooksLike(c.Value) {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			credential, fromCookie = c.Value, true
			if !safeMethod(r.Method) && r.Header.Get(SessionHeader) == "" {
				http.Error(w, "Missing "+SessionHeader+" header", http.StatusForbidden)
				return
			}
		}

		if !fromCookie && apitoken.LooksLike(credential) {
			s.authenticateToken(w, r, next, credential)
			return
		}

		claims, err := s.ParseToken(credential)
		if err != nil {
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return
		}

		u, ok := s.activeUser(w, r, claims.UserID)
		if !ok {
			return
		}
		// The password changed after this token was issued
		if claims.TokenVersion != u.TokenVersion {
			http.Error(w, "Session expired", http.StatusUnauthorized)
			return
		}
		// The session was signed out
		if claims.SessionID != "" {
			active, err := s.userRepo.SessionActive(r.Context(), claims.SessionID, u.ID)
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			if !active {
				http.Error(w, "Signed out", http.StatusUnauthorized)
				return
			}
			s.userRepo.TouchSession(r.Context(), claims.SessionID)
		}
		// Keep the dashboard signed in while it's used: renew a cookie token
		// once a day, for the same session. Tokens from before sessions
		// existed are never renewed: they run out at their own (24h) expiry
		// and the person signs in once, so an old, possibly copied token
		// can't turn itself into a long-lived session.
		if fromCookie && claims.SessionID != "" &&
			(claims.IssuedAt == nil || time.Since(claims.IssuedAt.Time) > renewAfter) {
			if token, err := s.signToken(u, claims.SessionID); err == nil {
				SetSessionCookie(w, r, token)
			}
		}

		ctx := context.WithValue(r.Context(), userContextKey, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// activeUser loads an account that may use the API, answering the request
// itself when it can't
func (s *Service) activeUser(w http.ResponseWriter, r *http.Request, id string) (*user.User, bool) {
	u, err := s.userRepo.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return nil, false
		}
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return nil, false
	}
	if !u.IsActive() {
		http.Error(w, "Account suspended", http.StatusUnauthorized)
		return nil, false
	}
	return u, true
}

// authenticateToken signs a request in with an agent token. The account in
// the request context is a copy with the user role: a token never carries
// admin rights, so it reaches only the mail of its account's own addresses
// and sends only as them, whoever created it.
func (s *Service) authenticateToken(w http.ResponseWriter, r *http.Request, next http.Handler, secret string) {
	ctx := r.Context()
	ip := security.ClientIP(r)

	if wait := s.tokenFailures.Begin(ip); wait > 0 {
		tooMany(w, wait, "Too many invalid tokens. Try again later.")
		return
	}
	t, err := s.tokens.GetBySecret(ctx, secret)
	now := time.Now()
	invalid := errors.Is(err, apitoken.ErrNotFound) || (err == nil && !t.Usable(now))
	s.tokenFailures.Done(ip, invalid)
	switch {
	case invalid:
		// One answer for unknown, revoked and expired tokens
		http.Error(w, "Invalid token", http.StatusUnauthorized)
		return
	case err != nil:
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	// Every request counts against the token's budget
	if wait := s.tokenRequests.Begin(t.ID); wait > 0 {
		tooMany(w, wait, "This token has made too many requests. Slow down and try again later.")
		return
	}
	s.tokenRequests.Done(t.ID, true)

	u, ok := s.activeUser(w, r, t.UserID)
	if !ok {
		return
	}

	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= touchInterval || t.LastUsedIP != ip {
		_ = s.tokens.Touch(ctx, t.ID, ip, now) // best effort: never fail a request over it
	}

	agent := *u
	agent.Role = user.RoleUser

	ctx = context.WithValue(ctx, userContextKey, &agent)
	ctx = context.WithValue(ctx, tokenContextKey, t)
	next.ServeHTTP(w, r.WithContext(ctx))
}

func tooMany(w http.ResponseWriter, wait time.Duration, message string) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	http.Error(w, message, http.StatusTooManyRequests)
}

// RequireAdmin rejects requests from accounts that aren't admins.
// It must run after Middleware.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok || !u.IsAdmin() {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireScope lets agent tokens through only when they carry scope. Login
// sessions always pass. It must run after Middleware.
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !Allows(r.Context(), scope) {
				http.Error(w, "This agent token lacks the "+scope+" scope", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SessionOnly rejects agent tokens: account settings, token management,
// templates, permanent deletion and the operator API need a person signed in
// to the dashboard. It must run after Middleware.
func SessionOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := TokenFromContext(r.Context()); ok {
			http.Error(w, "Agent tokens can't use this endpoint; sign in to the dashboard", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Allows reports whether the request may act with scope: always for a login
// session, and for an agent token only if it carries the scope
func Allows(ctx context.Context, scope string) bool {
	t, ok := TokenFromContext(ctx)
	return !ok || t.Has(scope)
}

// UserFromContext retrieves the signed-in account from the request context
func UserFromContext(ctx context.Context) (*user.User, bool) {
	u, ok := ctx.Value(userContextKey).(*user.User)
	return u, ok
}

// TokenFromContext returns the agent token a request was signed in with, if any
func TokenFromContext(ctx context.Context) (*apitoken.Token, bool) {
	t, ok := ctx.Value(tokenContextKey).(*apitoken.Token)
	return t, ok
}

// GetUserIDFromContext retrieves the user ID from the request context
func GetUserIDFromContext(ctx context.Context) (string, bool) {
	u, ok := UserFromContext(ctx)
	if !ok {
		return "", false
	}
	return u.ID, true
}
