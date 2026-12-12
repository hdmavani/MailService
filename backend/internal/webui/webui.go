// Package webui serves the dashboard: the static export of frontend/
// (Next.js `output: 'export'`), embedded in the binary at build time. maild
// then serves the dashboard and the API on one port, and the dashboard calls
// /api on its own origin, so there is no API URL to configure.
package webui

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

// dist holds the built dashboard. A source checkout has only a README here;
// scripts/build.sh fills it before building maild.
//
//go:embed all:dist
var dist embed.FS

// Handler serves the dashboard's files. Page paths map to the exported HTML
// (/sent → sent.html, /settings/domains → settings/domains.html).
type Handler struct {
	files fs.FS
	built bool
}

// New returns a handler for the dashboard. With root empty it serves the
// copy embedded in the binary; otherwise the export in that directory, which
// must exist.
func New(root string) (*Handler, error) {
	var files fs.FS
	if root == "" {
		sub, err := fs.Sub(dist, "dist")
		if err != nil {
			return nil, err
		}
		files = sub
	} else {
		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("web root: %w", err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("web root %s is not a directory", root)
		}
		files = os.DirFS(root)
	}
	return &Handler{files: files, built: isFile(files, "index.html")}, nil
}

// Built reports whether a dashboard is present. A binary built without
// scripts/build.sh serves only the API.
func (h *Handler) Built() bool { return h.built }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if !h.built {
		http.Error(w, "The dashboard is not included in this build of maild. "+
			"Build it with scripts/build.sh, or set web.root to an exported dashboard.",
			http.StatusNotFound)
		return
	}

	name, ok := h.resolve(r.URL.Path)
	status := http.StatusOK
	if !ok {
		if !isFile(h.files, "404.html") {
			http.NotFound(w, r)
			return
		}
		name, status = "404.html", http.StatusNotFound
	}

	// Next.js puts a content hash in every file name under _next/static, so
	// those never change. Pages and their payloads must be revalidated so an
	// upgrade takes effect on the next load.
	if strings.HasPrefix(name, "_next/static/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	h.serveFile(w, r, name, status)
}

// resolve maps a request path to a file in the export: the file itself
// (assets, payloads), then the page's .html, then a directory index.
func (h *Handler) resolve(urlPath string) (string, bool) {
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" {
		return "index.html", isFile(h.files, "index.html")
	}
	for _, candidate := range []string{name, name + ".html", name + "/index.html"} {
		if isFile(h.files, candidate) {
			return candidate, true
		}
	}
	return "", false
}

func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, name string, status int) {
	f, err := h.files.Open(name)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	if status != http.StatusOK {
		// ServeContent always answers 200, so write the error page directly
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			io.Copy(w, f)
		}
		return
	}

	// Embedded and os.DirFS files both support seeking, which ServeContent
	// needs for range requests and HEAD
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	var modTime time.Time // embedded files have none
	if info, err := f.Stat(); err == nil {
		modTime = info.ModTime()
	}
	http.ServeContent(w, r, name, modTime, rs)
}

func isFile(files fs.FS, name string) bool {
	info, err := fs.Stat(files, name)
	return err == nil && info.Mode().IsRegular()
}
