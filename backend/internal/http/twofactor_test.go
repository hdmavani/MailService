package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/totp"
	"github.com/hdmavani/MailService/internal/user"
)

type loginBody struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
}

func TestTwoFactorSignIn(t *testing.T) {
	env := newTestEnv(t)
	token, u := env.account("alice", user.RoleUser)

	var status twoFactorStatus
	env.expect(env.do(http.MethodGet, "/api/me/two-factor", token, nil), http.StatusOK, &status)
	if status.Enabled {
		t.Fatal("on before it was turned on")
	}

	// Setting up needs the password
	if rec := env.do(http.MethodPost, "/api/me/two-factor/setup", token, map[string]string{"password": "wrong"}); rec.Code != http.StatusForbidden {
		t.Fatalf("setup with a wrong password = %d", rec.Code)
	}
	var setup struct{ Secret, URI, QR string }
	env.expect(env.do(http.MethodPost, "/api/me/two-factor/setup", token, map[string]string{"password": testPassword}), http.StatusOK, &setup)
	if setup.Secret == "" || !strings.HasPrefix(setup.URI, "otpauth://totp/") || !strings.HasPrefix(setup.QR, "data:image/png;base64,") {
		t.Fatalf("setup = %+v", setup)
	}

	// Stored encrypted, and not yet on
	var pending string
	env.db.QueryRow(`SELECT totp_pending FROM users WHERE id = ?`, u.ID).Scan(&pending)
	if !strings.HasPrefix(pending, "enc:v1:") || strings.Contains(pending, setup.Secret) {
		t.Errorf("pending secret stored as %q", pending)
	}

	code := func(offset int64) string {
		c, err := totp.Code(setup.Secret, totp.Step(time.Now())+offset)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	var enabled struct {
		RecoveryCodes []string `json:"recovery_codes"`
		Token         string   `json:"token"`
	}
	env.expect(env.do(http.MethodPost, "/api/me/two-factor/enable", token, map[string]string{"code": code(0)}), http.StatusOK, &enabled)
	if len(enabled.RecoveryCodes) != totp.RecoveryCodeCount || enabled.Token == "" {
		t.Fatalf("enable = %+v", enabled)
	}

	// Every session from before is signed out; the new token works
	if rec := env.do(http.MethodGet, "/api/me", token, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("old session after enabling = %d", rec.Code)
	}
	token = enabled.Token
	var me meResponse
	env.expect(env.do(http.MethodGet, "/api/me", token, nil), http.StatusOK, &me)
	if !me.User.TwoFactor {
		t.Error("me.user.two_factor is false")
	}

	// Sign-in now asks for a code
	rec := env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, ""})
	if rec.Code != http.StatusUnauthorized || rec.Header().Get(auth.TwoFactorHeader) != "required" {
		t.Fatalf("login without a code = %d %v", rec.Code, rec.Header())
	}
	// A wrong password still says only that, whatever the code
	rec = env.do(http.MethodPost, "/api/login", "", loginBody{"alice", "wrong-pass", code(1)})
	if rec.Code != http.StatusUnauthorized || rec.Header().Get(auth.TwoFactorHeader) != "" {
		t.Fatalf("wrong password = %d %v", rec.Code, rec.Header())
	}
	rec = env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, "123456"})
	if rec.Code != http.StatusUnauthorized || rec.Header().Get(auth.TwoFactorHeader) != "required" {
		t.Fatalf("wrong code = %d", rec.Code)
	}
	// The code used to turn it on is spent; the next one works, once
	if rec := env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, code(0)}); rec.Code != http.StatusUnauthorized {
		t.Errorf("reused code = %d", rec.Code)
	}
	env.expect(env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, code(1)}), http.StatusOK, nil)
	if rec := env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, code(1)}); rec.Code != http.StatusUnauthorized {
		t.Errorf("same code twice = %d", rec.Code)
	}

	// A recovery code works once, typed any way
	recovery := enabled.RecoveryCodes[0]
	env.expect(env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, strings.ToUpper(recovery)}), http.StatusOK, nil)
	if rec := env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, recovery}); rec.Code != http.StatusUnauthorized {
		t.Errorf("used recovery code = %d", rec.Code)
	}
	env.expect(env.do(http.MethodGet, "/api/me/two-factor", token, nil), http.StatusOK, &status)
	if !status.Enabled || status.RecoveryCodesLeft != totp.RecoveryCodeCount-1 {
		t.Errorf("status = %+v", status)
	}

	// New recovery codes replace the old ones
	var fresh struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	env.expect(env.do(http.MethodPost, "/api/me/two-factor/recovery-codes", token,
		passwordAndCode{testPassword, enabled.RecoveryCodes[1]}), http.StatusOK, &fresh)
	var left int
	env.db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id = ? AND code_hash = ?`,
		u.ID, totp.HashRecoveryCode(enabled.RecoveryCodes[2])).Scan(&left)
	if left != 0 || len(fresh.RecoveryCodes) != totp.RecoveryCodeCount {
		t.Errorf("old recovery codes still there (%d), or %d new ones", left, len(fresh.RecoveryCodes))
	}

	// Turning it off needs the password and a code
	if rec := env.do(http.MethodPost, "/api/me/two-factor/disable", token, passwordAndCode{testPassword, ""}); rec.Code != http.StatusForbidden {
		t.Errorf("disable without a code = %d", rec.Code)
	}
	if rec := env.do(http.MethodPost, "/api/me/two-factor/disable", token, passwordAndCode{testPassword, fresh.RecoveryCodes[0]}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body)
	}
	env.expect(env.do(http.MethodPost, "/api/login", "", loginBody{"alice", testPassword, ""}), http.StatusOK, nil)
}

func TestTwoFactorLimitsAndAdminReset(t *testing.T) {
	env := newTestEnv(t)
	adminToken, _ := env.account("root", user.RoleAdmin)
	token, u := env.account("bob", user.RoleUser)

	var setup struct{ Secret string }
	env.expect(env.do(http.MethodPost, "/api/me/two-factor/setup", token, map[string]string{"password": testPassword}), http.StatusOK, &setup)
	if rec := env.do(http.MethodPost, "/api/me/two-factor/enable", token, map[string]string{"code": "000000"}); rec.Code != http.StatusForbidden {
		t.Fatalf("enable with a wrong code = %d", rec.Code)
	}
	c, _ := totp.Code(setup.Secret, totp.Step(time.Now()))
	var enabled struct{ Token string }
	env.expect(env.do(http.MethodPost, "/api/me/two-factor/enable", token, map[string]string{"code": c}), http.StatusOK, &enabled)
	token = enabled.Token

	// Wrong codes run out fast, even for someone who has the password
	var refused *httptest.ResponseRecorder
	for i := 0; i < 8 && refused == nil; i++ {
		if rec := env.do(http.MethodPost, "/api/login", "", loginBody{"bob", testPassword, "000000"}); rec.Code == http.StatusTooManyRequests {
			refused = rec
		}
	}
	if refused == nil {
		t.Fatal("wrong codes were never refused")
	}
	if refused.Header().Get("Retry-After") == "" || !strings.Contains(refused.Body.String(), "code") {
		t.Errorf("refusal = %v %q", refused.Header(), refused.Body.String())
	}

	// Agent tokens can't touch it
	var agent struct{ Secret string }
	env.expect(env.do(http.MethodPost, "/api/tokens", adminToken, map[string]any{
		"name": "bot", "scopes": []string{"mail:read"}, "password": testPassword,
	}), http.StatusCreated, &agent)
	if rec := env.do(http.MethodGet, "/api/me/two-factor", agent.Secret, nil); rec.Code != http.StatusForbidden {
		t.Errorf("agent token on two-factor = %d", rec.Code)
	}

	// An admin turns it off for someone who lost their phone
	if rec := env.do(http.MethodDelete, "/api/admin/users/"+u.ID+"/two-factor", token, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a user resetting two-factor = %d", rec.Code)
	}
	var out adminUser
	env.expect(env.do(http.MethodDelete, "/api/admin/users/"+u.ID+"/two-factor", adminToken, nil), http.StatusOK, &out)
	if out.TwoFactor {
		t.Error("still on after the admin turned it off")
	}
	var codes int
	env.db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id = ?`, u.ID).Scan(&codes)
	if codes != 0 {
		t.Errorf("%d recovery codes left after reset", codes)
	}
}
