package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type memSettings map[string]string

func (m memSettings) Get(_ context.Context, k string) (string, error) { return m[k], nil }
func (m memSettings) Set(_ context.Context, k, v string) error        { m[k] = v; return nil }

type fixture struct {
	svc     *Service
	state   string
	request string
	release map[string]any
}

// newFixture sets up a server running current, with the updater installed
// (when withUpdater) and GitHub answering with f.release
func newFixture(t *testing.T, current string, withUpdater bool) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{state: filepath.Join(dir, "state"), request: filepath.Join(dir, "data", "update-request")}
	if err := os.MkdirAll(f.state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f.request), 0o755); err != nil {
		t.Fatal(err)
	}
	if withUpdater {
		conf := "repo=acme/MailService\nrequest=" + f.request + "\n"
		if err := os.WriteFile(filepath.Join(f.state, "updater.conf"), []byte(conf), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.release = map[string]any{
		"tag_name":     "v1.2.0",
		"name":         "MailService v1.2.0",
		"body":         "Updates from the dashboard",
		"html_url":     "https://github.com/acme/MailService/releases/tag/v1.2.0",
		"published_at": time.Now().Add(-48 * time.Hour).Format(time.RFC3339),
		"assets": []map[string]string{
			{"name": "mailservice-v1.2.0-linux-amd64.tar.gz"},
			{"name": "mailservice-v1.2.0-linux-arm64.tar.gz"},
			{"name": "SHA256SUMS"},
			{"name": "SHA256SUMS.sig"},
			{"name": "install.sh"},
		},
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/releases/latest") {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(f.release)
	}))
	t.Cleanup(gh.Close)

	f.svc = New(current, f.state, false, memSettings{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.svc.apiBase = gh.URL
	f.svc.arch = "amd64"
	return f
}

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.2.0", "v1.1.0", true},
		{"v1.10.0", "v1.9.9", true},
		{"v2.0.0", "v1.99.99", true},
		{"v1.1.0", "v1.1.0", false},
		{"v1.0.9", "v1.1.0", false},
		{"v1.2.0", "dev", false},
		{"1.2.0", "v1.1.0", false},
		{"v1.2.0-rc1", "v1.1.0", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// A build from source shows its version and never checks or installs
func TestSourceBuildUnsupported(t *testing.T) {
	f := newFixture(t, "v1.1.0-3-gabc123", true)
	st := f.svc.Status(context.Background())
	if st.Supported || !strings.Contains(st.Reason, "built from source") {
		t.Errorf("status = %+v", st)
	}
	if _, err := f.svc.Check(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("check = %v", err)
	}
}

// Without the updater a server still learns of new releases, but can't
// install them or turn on automatic updates
func TestWithoutUpdater(t *testing.T) {
	f := newFixture(t, "v1.1.0", false)
	st, err := f.svc.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Supported || !st.UpdateAvailable || !strings.Contains(st.Reason, "mailservice-update") {
		t.Errorf("status = %+v", st)
	}
	if _, err := f.svc.Install(context.Background(), "v1.2.0"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("install = %v", err)
	}
	if err := f.svc.SetAuto(context.Background(), true); !errors.Is(err, ErrUnsupported) {
		t.Errorf("auto = %v", err)
	}
}

func TestCheckAndInstall(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "v1.1.0", true)

	// Nothing can be installed before a check has found it
	if _, err := f.svc.Install(ctx, "v1.2.0"); !errors.Is(err, ErrUnknown) {
		t.Errorf("install before check = %v", err)
	}
	st, err := f.svc.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Supported || !st.UpdateAvailable || st.Latest == nil || !st.Latest.Installable || st.Latest.Version != "v1.2.0" {
		t.Fatalf("status = %+v latest %+v", st, st.Latest)
	}
	if _, err := f.svc.Install(ctx, "v9.9.9"); !errors.Is(err, ErrUnknown) {
		t.Errorf("install of another version = %v", err)
	}

	st, err = f.svc.Install(ctx, "v1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.request)
	if err != nil || string(b) != "v1.2.0\n" {
		t.Fatalf("request = %q, %v", b, err)
	}
	if st.Job == nil || st.Job.State != "requested" || st.Job.To != "v1.2.0" {
		t.Errorf("job = %+v", st.Job)
	}
	if _, err := f.svc.Install(ctx, "v1.2.0"); !errors.Is(err, ErrBusy) {
		t.Errorf("second install = %v", err)
	}

	// A request the updater never picks up is reported, with what to check
	f.svc.now = func() time.Time { return time.Now().Add(5 * time.Minute) }
	if j := f.svc.Status(ctx).Job; j == nil || j.State != "failed" || !strings.Contains(j.Message, "mailservice-update.path") {
		t.Errorf("stale request = %+v", j)
	}
}

// The updater's report is read back; a failure carries the end of its log
func TestUpdaterReport(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "v1.1.0", true)
	started := time.Now().Add(-time.Minute).Unix()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(f.state, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("status", "state=failed\nfrom=v1.1.0\nto=v1.2.0\nstarted="+itoa(started)+"\nfinished="+itoa(started+30)+"\nmessage=upgrade failed; still on v1.1.0\n")
	write("last.log", "==> Downloading\nerror: checksum mismatch\n")
	j := f.svc.Status(ctx).Job
	if j == nil || j.State != "failed" || j.To != "v1.2.0" || !strings.Contains(j.Log, "checksum mismatch") || j.FinishedAt == nil {
		t.Errorf("job = %+v", j)
	}

	// An install that never finished is reported as interrupted
	write("status", "state=running\nfrom=v1.1.0\nto=v1.2.0\nstarted="+itoa(time.Now().Add(-time.Hour).Unix())+"\n")
	if j := f.svc.Status(ctx).Job; j == nil || j.State != "failed" || !strings.Contains(j.Message, "didn't finish") {
		t.Errorf("interrupted job = %+v", j)
	}

	// A garbled state file is ignored
	write("status", "state=pwned\n")
	if j := f.svc.Status(ctx).Job; j != nil {
		t.Errorf("garbled job = %+v", j)
	}
}

func TestReleaseWithoutThisBuild(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "v1.1.0", true)
	f.svc.arch = "riscv64"
	st, err := f.svc.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Latest.Installable || !strings.Contains(st.Latest.Problem, "riscv64") {
		t.Errorf("latest = %+v", st.Latest)
	}
	if _, err := f.svc.Install(ctx, "v1.2.0"); !errors.Is(err, ErrNoBuild) {
		t.Errorf("install = %v", err)
	}

	// A release nobody signed is never installed
	f.svc.arch = "amd64"
	f.release["assets"] = []map[string]string{
		{"name": "mailservice-v1.2.0-linux-amd64.tar.gz"},
		{"name": "SHA256SUMS"},
		{"name": "install.sh"},
	}
	st, err = f.svc.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Latest.Installable || !strings.Contains(st.Latest.Problem, "SHA256SUMS.sig") {
		t.Errorf("unsigned latest = %+v", st.Latest)
	}
	if _, err := f.svc.Install(ctx, "v1.2.0"); !errors.Is(err, ErrNoBuild) {
		t.Errorf("unsigned install = %v", err)
	}

	// Pre-releases and odd tags are never offered
	f.release["prerelease"] = true
	if _, err := f.svc.Check(ctx); err == nil {
		t.Error("pre-release offered")
	}
	f.release["prerelease"] = false
	f.release["tag_name"] = "v1.2.0;rm -rf /"
	if _, err := f.svc.Check(ctx); err == nil {
		t.Error("odd tag offered")
	}
}

func TestAutomaticUpdate(t *testing.T) {
	ctx := context.Background()

	// Off: nothing is installed
	f := newFixture(t, "v1.1.0", true)
	f.svc.autoOnce(ctx)
	if _, err := os.Stat(f.request); err == nil {
		t.Error("installed with automatic updates off")
	}

	// On, and the release has been out two days: it is requested
	if err := f.svc.SetAuto(ctx, true); err != nil {
		t.Fatal(err)
	}
	f.svc.autoOnce(ctx)
	if b, _ := os.ReadFile(f.request); string(b) != "v1.2.0\n" {
		t.Errorf("request = %q", b)
	}

	// A release out for less than a day waits
	f = newFixture(t, "v1.1.0", true)
	f.svc.SetAuto(ctx, true)
	f.release["published_at"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	f.svc.autoOnce(ctx)
	if _, err := os.Stat(f.request); err == nil {
		t.Error("installed a release out for an hour")
	}

	// A release whose install failed isn't retried on its own
	f = newFixture(t, "v1.1.0", true)
	f.svc.SetAuto(ctx, true)
	os.WriteFile(filepath.Join(f.state, "status"), []byte("state=failed\nfrom=v1.1.0\nto=v1.2.0\nstarted="+itoa(time.Now().Unix())+"\n"), 0o644)
	f.svc.autoOnce(ctx)
	if _, err := os.Stat(f.request); err == nil {
		t.Error("retried a failed release")
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
