package http

import (
	"net/http"
	"strings"

	"github.com/hdmavani/MailService/internal/security"
)

// dashboardCSP limits what the dashboard's pages may load and where they may
// send data. Next.js's static export bootstraps with inline scripts, hence
// 'unsafe-inline' for scripts; everything else is same-origin. Messages are
// shown in a sandboxed srcdoc frame that inherits this policy, so images,
// styles and fonts may come from the web, but only once the reader allows
// remote content (the frame adds its own stricter policy until then).
// connect-src 'self' keeps any injected script from sending data elsewhere.
const dashboardCSP = "default-src 'self'; " +
	"script-src 'self' 'unsafe-inline'; " +
	"style-src 'self' 'unsafe-inline' https: http:; " +
	"img-src 'self' data: blob: https: http:; " +
	"font-src 'self' data: https: http:; " +
	"connect-src 'self'; " +
	"frame-src 'self' blob: data:; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// apiCSP: API responses are data, never pages to render
const apiCSP = "default-src 'none'; frame-ancestors 'none'; sandbox"

// securityHeaders sets headers every response gets, so they hold even
// without the nginx example in front
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Links opened from mail don't tell the site which page you were on
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" {
			h.Set("Content-Security-Policy", apiCSP)
		} else {
			h.Set("Content-Security-Policy", dashboardCSP)
		}
		if security.IsHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
