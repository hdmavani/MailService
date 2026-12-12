package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// export writes a small dashboard export, laid out like `next build` with
// output: 'export' lays it out
func export(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"index.html":                  "inbox page",
		"index.txt":                   "inbox payload",
		"login.html":                  "login page",
		"settings.html":               "settings page",
		"settings/domains.html":       "domains page",
		"settings/__next._tree.txt":   "settings segment",
		"404.html":                    "not found page",
		"_next/static/chunks/app.js":  "console.log(1)",
		"_next/static/css/styles.css": "body{}",
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func serve(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestServesPagesAndAssets(t *testing.T) {
	h, err := New(export(t))
	if err != nil {
		t.Fatal(err)
	}
	if !h.Built() {
		t.Fatal("Built() = false for a complete export")
	}

	tests := []struct {
		path, body, contentType, cache string
	}{
		{"/", "inbox page", "text/html", "no-cache"},
		{"/login", "login page", "text/html", "no-cache"},
		{"/login?session=expired", "login page", "text/html", "no-cache"},
		// A page that is also a directory of payloads
		{"/settings", "settings page", "text/html", "no-cache"},
		{"/settings/domains", "domains page", "text/html", "no-cache"},
		{"/index.txt", "inbox payload", "text/plain", "no-cache"},
		{"/settings/__next._tree.txt", "settings segment", "text/plain", "no-cache"},
		{"/_next/static/chunks/app.js", "console.log(1)", "javascript", "immutable"},
		{"/_next/static/css/styles.css", "body{}", "text/css", "immutable"},
	}
	for _, tt := range tests {
		rec := serve(t, h, http.MethodGet, tt.path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status %d, want 200", tt.path, rec.Code)
			continue
		}
		if rec.Body.String() != tt.body {
			t.Errorf("GET %s: body %q, want %q", tt.path, rec.Body.String(), tt.body)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tt.contentType) {
			t.Errorf("GET %s: Content-Type %q, want %s", tt.path, ct, tt.contentType)
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, tt.cache) {
			t.Errorf("GET %s: Cache-Control %q, want %s", tt.path, cc, tt.cache)
		}
	}
}

func TestUnknownPathsGetTheNotFoundPage(t *testing.T) {
	h, err := New(export(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/nope", "/settings/nope", "/_next/static/missing.js", "/../../etc/passwd", "/settings/"} {
		rec := serve(t, h, http.MethodGet, p)
		// "/settings/" cleans to "settings", which is a page
		if p == "/settings/" {
			if rec.Code != http.StatusOK || rec.Body.String() != "settings page" {
				t.Errorf("GET %s: %d %q, want the settings page", p, rec.Code, rec.Body.String())
			}
			continue
		}
		if rec.Code != http.StatusNotFound || rec.Body.String() != "not found page" {
			t.Errorf("GET %s: %d %q, want 404 with the not-found page", p, rec.Code, rec.Body.String())
		}
	}

	// A directory is never served as a file
	if rec := serve(t, h, http.MethodGet, "/_next/static"); rec.Code != http.StatusNotFound {
		t.Errorf("GET a directory: status %d, want 404", rec.Code)
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h, err := New(export(t))
	if err != nil {
		t.Fatal(err)
	}
	if rec := serve(t, h, http.MethodHead, "/login"); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /login: %d with %d body bytes, want 200 and no body", rec.Code, rec.Body.Len())
	}
	rec := serve(t, h, http.MethodPost, "/login")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST /login: %d Allow=%q, want 405 GET, HEAD", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestWithoutADashboard(t *testing.T) {
	h, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if h.Built() {
		t.Fatal("Built() = true for an empty directory")
	}
	rec := serve(t, h, http.MethodGet, "/")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "scripts/build.sh") {
		t.Errorf("GET / without a dashboard: %d %q", rec.Code, rec.Body.String())
	}
}

func TestEmbeddedCopyLoads(t *testing.T) {
	// A source checkout embeds only the README, a release build the whole
	// export; either way New must succeed
	if _, err := New(""); err != nil {
		t.Fatal(err)
	}
}

func TestBadRoot(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("New with a missing directory: no error")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(file); err == nil {
		t.Error("New with a file: no error")
	}
}
