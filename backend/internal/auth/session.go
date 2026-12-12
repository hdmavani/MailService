package auth

import (
	"net/http"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/security"
)

// SessionCookie holds the dashboard's login session. It is HttpOnly, so no
// script in the page can read it (an injected one couldn't steal the
// session), and SameSite=Strict, so other sites can't send it. API clients
// keep using the bearer header.
const SessionCookie = "auth_token"

// SessionHeader must accompany every change made with the session cookie.
// Other sites can't add a custom header to a request without CORS, which
// maild doesn't allow, so this blocks cross-site request forgery even where
// SameSite isn't enforced.
const SessionHeader = "X-Requested-With"

// SessionLifetime is how long a login token and its cookie last: 400 days,
// the longest browsers keep a cookie. Tokens are renewed while the dashboard
// is in use (renewAfter), so a session lasts until the person signs out.
const SessionLifetime = 400 * 24 * time.Hour

// renewAfter is how old a token gets before a request renews it
const renewAfter = 24 * time.Hour

// SetSessionCookie stores a login token in the session cookie. It is Secure
// whenever the browser connected over HTTPS.
func SetSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionLifetime.Seconds()),
		HttpOnly: true,
		Secure:   security.IsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearSessionCookie ends the browser's session
func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   security.IsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// safeMethod reports whether a request only reads
func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// HandleLogout ends the session on the server, so its token stops working
// everywhere, and clears the cookie. Changing the password ends every
// session at once.
func (h *Handler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	token := ""
	if scheme, credential, ok := strings.Cut(r.Header.Get("Authorization"), " "); ok && scheme == "Bearer" {
		token = credential
	} else if c, err := r.Cookie(SessionCookie); err == nil {
		token = c.Value
	}
	if claims, err := h.service.ParseToken(token); err == nil && claims.SessionID != "" {
		if err := h.service.userRepo.EndSession(r.Context(), claims.SessionID); err != nil {
			h.logger.Error("failed to end session", "error", err)
		}
	}
	ClearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}
