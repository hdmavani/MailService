package http

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/security"
	"rsc.io/qr"
)

// Two-step sign-in, set up from Settings → Account. All session only: an
// agent token never changes how its account signs in.

type twoFactorStatus struct {
	Enabled bool `json:"enabled"`
	// Unused recovery codes; a few left means it's time for new ones
	RecoveryCodesLeft int `json:"recovery_codes_left"`
}

// handleTwoFactorStatus says whether the account uses two-step sign-in
func (s *Server) handleTwoFactorStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	res := twoFactorStatus{Enabled: u.TwoFactor}
	if u.TwoFactor {
		n, err := s.userRepo.RecoveryCodesLeft(r.Context(), u.ID)
		if err != nil {
			s.logger.ErrorContext(r.Context(), "failed to count recovery codes", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		res.RecoveryCodesLeft = n
	}
	respondJSON(w, http.StatusOK, res)
}

// handleTwoFactorSetup makes a new secret for the authenticator app, after
// the password is confirmed. It is kept until a code from it is confirmed.
func (s *Server) handleTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	// The app lists the account under this server's name
	setup, err := s.authService.BeginTwoFactor(r.Context(), u.ID, security.ClientIP(r), req.Password, r.Host)
	if err != nil {
		s.twoFactorError(w, r, err)
		return
	}
	code, err := qr.Encode(setup.URI, qr.M)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to draw QR code", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	code.Scale = 6
	respondJSON(w, http.StatusOK, map[string]string{
		"secret": setup.Secret,
		"uri":    setup.URI,
		// A PNG to scan; the dashboard's CSP allows data: images
		"qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()),
	})
}

// handleTwoFactorEnable turns two-step sign-in on with a code from the app.
// Every other session is signed out; this one continues with a new token.
func (s *Server) handleTwoFactorEnable(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	codes, token, err := s.authService.EnableTwoFactor(r.Context(), u.ID, req.Code)
	if err != nil {
		s.twoFactorError(w, r, err)
		return
	}
	s.logger.InfoContext(r.Context(), "two-step sign-in turned on", "user_id", u.ID)
	if r.Header.Get(auth.SessionHeader) != "" {
		auth.SetSessionCookie(w, r, token)
	}
	respondJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes, "token": token})
}

type passwordAndCode struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// handleTwoFactorDisable turns two-step sign-in off, after the password and a
// code (or recovery code)
func (s *Server) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req passwordAndCode
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.authService.DisableTwoFactor(r.Context(), u.ID, security.ClientIP(r), req.Password, req.Code); err != nil {
		s.twoFactorError(w, r, err)
		return
	}
	s.logger.InfoContext(r.Context(), "two-step sign-in turned off", "user_id", u.ID)
	w.WriteHeader(http.StatusNoContent)
}

// handleTwoFactorRecoveryCodes replaces the recovery codes, after the
// password and a code; the old ones stop working
func (s *Server) handleTwoFactorRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req passwordAndCode
	if !decodeJSON(w, r, &req) {
		return
	}
	codes, err := s.authService.NewRecoveryCodes(r.Context(), u.ID, security.ClientIP(r), req.Password, req.Code)
	if err != nil {
		s.twoFactorError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

// handleAdminDisableTwoFactor turns an account's two-step sign-in off, for
// someone who lost their phone and their recovery codes
func (s *Server) handleAdminDisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	target, ok := s.adminTargetUser(w, r)
	if !ok {
		return
	}
	if err := s.userRepo.DisableTOTP(r.Context(), target.ID); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to turn off two-step sign-in", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(r.Context(), "user.two_factor_off", actor.ID, target.ID)
	target.TwoFactor = false
	s.writeAdminUser(w, r, http.StatusOK, target)
}

// twoFactorError answers the errors the two-step calls share
func (s *Server) twoFactorError(w http.ResponseWriter, r *http.Request, err error) {
	if tooManyPasswordAttempts(w, err) {
		return
	}
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		// 403, not 401: the session is fine, only the confirmation was wrong
		http.Error(w, "Incorrect password", http.StatusForbidden)
	case errors.Is(err, auth.ErrInvalidCode):
		http.Error(w, "That code didn't work. Check it and try again.", http.StatusForbidden)
	case errors.Is(err, auth.ErrTwoFactorOn):
		http.Error(w, "Two-step sign-in is already on", http.StatusConflict)
	case errors.Is(err, auth.ErrTwoFactorOff):
		http.Error(w, "Two-step sign-in is not on", http.StatusConflict)
	case errors.Is(err, auth.ErrNoPendingSetup):
		http.Error(w, "Start setting up two-step sign-in first", http.StatusConflict)
	default:
		s.logger.ErrorContext(r.Context(), "two-step sign-in failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}
