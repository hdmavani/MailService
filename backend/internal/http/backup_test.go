package http

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/maintenance"
	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/pkg/logger"
)

// Backups and retention are for admins with a session
func TestBackupRoutes(t *testing.T) {
	e := newTestEnv(t)
	snaps := filepath.Join(t.TempDir(), "backups")
	e.srv.SetMaintenance(maintenance.New(e.db, email.NewRepository(e.db.DB), settings.NewRepository(e.db),
		mailstore.New(e.mailRoot), e.mailRoot, snaps, 3, logger.New("ERROR")))
	admin, _ := e.account("root", user.RoleAdmin)
	alice, _ := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.expect(e.deliver(d, "a@team.example", "Kept"), http.StatusAccepted, nil)

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/backups"},
		{http.MethodPost, "/api/admin/backups"},
		{http.MethodGet, "/api/admin/backups/archive"},
		{http.MethodPut, "/api/admin/retention"},
	} {
		if rec := e.do(c.method, c.path, alice, map[string]int{"trash_days": 1}); rec.Code != http.StatusForbidden {
			t.Errorf("user: %s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}

	var snap maintenance.Snapshot
	e.expect(e.do(http.MethodPost, "/api/admin/backups", admin, nil), http.StatusCreated, &snap)
	var st maintenance.Status
	e.expect(e.do(http.MethodGet, "/api/admin/backups", admin, nil), http.StatusOK, &st)
	if len(st.Snapshots) != 1 || st.Snapshots[0].Name != snap.Name || st.Retention.TrashDays != 30 || st.SnapshotDir != snaps {
		t.Errorf("status = %+v", st)
	}

	rec := e.do(http.MethodGet, "/api/admin/backups/"+snap.Name, admin, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "SQLite format 3") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), snap.Name) {
		t.Errorf("download = %d, %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	if rec := e.do(http.MethodGet, "/api/admin/backups/mail.db", admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("download of a non-snapshot = %d, want 404", rec.Code)
	}

	rec = e.do(http.MethodGet, "/api/admin/backups/archive", admin, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/gzip" || rec.Body.Len() < 100 {
		t.Errorf("archive = %d, %s, %d bytes", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	var saved maintenance.Retention
	e.expect(e.do(http.MethodPut, "/api/admin/retention", admin, map[string]int{"trash_days": 7, "spam_days": 0}), http.StatusOK, &saved)
	e.expect(e.do(http.MethodGet, "/api/admin/backups", admin, nil), http.StatusOK, &st)
	if st.Retention != (maintenance.Retention{TrashDays: 7, SpamDays: 0}) {
		t.Errorf("retention = %+v", st.Retention)
	}
	e.expect(e.do(http.MethodPut, "/api/admin/retention", admin, map[string]int{"trash_days": -3}), http.StatusBadRequest, nil)
}
