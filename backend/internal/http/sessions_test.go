package http

import (
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/user"
)

// testClaims decodes a login token signed with the test secret
func testClaims(t *testing.T, token string) *auth.Claims {
	t.Helper()
	c := &auth.Claims{}
	if _, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return []byte("test-secret"), nil }); err != nil {
		t.Fatalf("parse token: %v", err)
	}
	return c
}

// signTestToken issues a login token with chosen claims
func signTestToken(t *testing.T, c *auth.Claims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSessionsLastUntilSignOut(t *testing.T) {
	e := newTestEnv(t)
	_, alice := e.account("alice", user.RoleUser)
	creds := map[string]string{"username": "alice", "password": testPassword}

	rec := e.cookieRequest(http.MethodPost, "/api/login", nil, true, creds)
	c := sessionCookie(t, rec)
	// No automatic sign-out: the cookie lasts as long as browsers allow
	if c.MaxAge < int((399 * 24 * time.Hour).Seconds()) {
		t.Fatalf("cookie MaxAge = %d", c.MaxAge)
	}
	claims := testClaims(t, c.Value)
	if claims.SessionID == "" || claims.ExpiresAt.Time.Before(time.Now().Add(399*24*time.Hour)) {
		t.Fatalf("claims = %+v", claims)
	}

	// A day-old token is renewed for the same session while it's used
	old := *claims
	old.IssuedAt = jwt.NewNumericDate(time.Now().Add(-48 * time.Hour))
	oldToken := signTestToken(t, &old)
	rec = e.cookieRequest(http.MethodGet, "/api/me", &http.Cookie{Name: "auth_token", Value: oldToken}, false, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("me with day-old token = %d", rec.Code)
	}
	renewed := sessionCookie(t, rec)
	if rc := testClaims(t, renewed.Value); rc.SessionID != claims.SessionID || !rc.IssuedAt.After(old.IssuedAt.Time) {
		t.Errorf("renewed claims = %+v", rc)
	}
	// A fresh one isn't reissued on every request
	if rec := e.cookieRequest(http.MethodGet, "/api/me", c, false, nil); len(rec.Result().Cookies()) != 0 {
		t.Errorf("fresh token reissued")
	}

	// Signing out ends the session on the server: the token stops working
	// everywhere, not just in this browser
	if rec := e.cookieRequest(http.MethodPost, "/api/logout", c, true, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	for _, tok := range []string{c.Value, renewed.Value} {
		if got := e.do(http.MethodGet, "/api/me", tok, nil).Code; got != http.StatusUnauthorized {
			t.Errorf("token after sign-out = %d, want 401", got)
		}
	}

	// Other sessions of the account aren't affected
	other := e.login("alice", testPassword)
	if got := e.do(http.MethodGet, "/api/me", other, nil).Code; got != http.StatusOK {
		t.Errorf("other session = %d", got)
	}

	// A token from before sessions existed works until its own expiry, but
	// is never renewed into a long-lived session
	legacy := signTestToken(t, &auth.Claims{UserID: alice.ID, Username: "alice", Role: user.RoleUser,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now().Add(-23 * time.Hour))}})
	rec = e.cookieRequest(http.MethodGet, "/api/me", &http.Cookie{Name: "auth_token", Value: legacy}, false, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy token = %d", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("legacy token renewed into a session")
	}
}

// A password change signs out every other session
func TestPasswordChangeEndsSessions(t *testing.T) {
	e := newTestEnv(t)
	e.account("alice", user.RoleUser)
	first := e.login("alice", testPassword)
	second := e.login("alice", testPassword)

	var res struct {
		Token string `json:"token"`
	}
	e.expect(e.do(http.MethodPost, "/api/user/password", second, map[string]string{"old_password": testPassword, "new_password": "brand-new-pass-123"}), http.StatusOK, &res)
	if got := e.do(http.MethodGet, "/api/me", first, nil).Code; got != http.StatusUnauthorized {
		t.Errorf("other session after password change = %d", got)
	}
	if got := e.do(http.MethodGet, "/api/me", res.Token, nil).Code; got != http.StatusOK {
		t.Errorf("new token = %d", got)
	}
}
