package http

import (
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/internal/update"
	"github.com/hdmavani/MailService/internal/user"
)

// Everyone signed in sees the version; only admins see and run updates
func TestVersionAndUpdateRoutes(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, _ := e.account("alice", user.RoleUser)

	// Without the service the version reads "dev" and updates are absent
	var about map[string]string
	e.expect(e.do(http.MethodGet, "/api/about", alice, nil), http.StatusOK, &about)
	if about["version"] != "dev" {
		t.Errorf("about = %v", about)
	}

	e.srv.SetUpdater(update.New("v1.1.0", t.TempDir(), false, settings.NewRepository(e.db), slog.New(slog.NewTextHandler(io.Discard, nil))))
	e.expect(e.do(http.MethodGet, "/api/about", alice, nil), http.StatusOK, &about)
	if about["version"] != "v1.1.0" {
		t.Errorf("about = %v", about)
	}
	if rec := e.do(http.MethodGet, "/api/about", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("about signed out = %d", rec.Code)
	}

	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/update"},
		{http.MethodPost, "/api/admin/update/check"},
		{http.MethodPost, "/api/admin/update/install"},
		{http.MethodPut, "/api/admin/update/auto"},
	} {
		if rec := e.do(r.method, r.path, alice, map[string]any{"version": "v1.2.0", "auto": true}); rec.Code != http.StatusForbidden {
			t.Errorf("user %s %s = %d", r.method, r.path, rec.Code)
		}
	}

	var st update.Status
	e.expect(e.do(http.MethodGet, "/api/admin/update", admin, nil), http.StatusOK, &st)
	if st.Current != "v1.1.0" || st.Supported || st.Reason == "" {
		t.Errorf("status = %+v", st)
	}
	// No updater on this server: installing and automatic updates say why
	if rec := e.do(http.MethodPost, "/api/admin/update/install", admin, map[string]string{"version": "v1.2.0"}); rec.Code != http.StatusConflict {
		t.Errorf("install = %d", rec.Code)
	}
	if rec := e.do(http.MethodPut, "/api/admin/update/auto", admin, map[string]bool{"auto": true}); rec.Code != http.StatusConflict {
		t.Errorf("auto = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/admin/update/install", admin, map[string]string{}); rec.Code != http.StatusBadRequest {
		t.Errorf("install without version = %d", rec.Code)
	}
}
