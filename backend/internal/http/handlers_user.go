package http

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/user"
)

type meResponse struct {
	User *user.User `json:"user"`
	// Addresses this account reads and sends as. Admins read all mail
	// regardless, and may send as any address on a configured domain.
	Mailboxes []mailbox.Mailbox `json:"mailboxes"`
}

// writeMe responds with an account and its addresses
func (s *Server) writeMe(w http.ResponseWriter, r *http.Request, u *user.User) {
	boxes, err := s.mailboxRepo.ListByUser(r.Context(), u.ID)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list mailboxes", "user_id", u.ID, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, meResponse{User: u, Mailboxes: boxes})
}

// handleGetMe returns the signed-in account
func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	s.writeMe(w, r, u)
}

// handleUpdateMe lets an account edit its own profile
func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Email *string `json:"email"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.Email != nil {
		email := strings.TrimSpace(*req.Email)
		if err := user.ValidateEmail(email); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		u.Email = email
	}

	if err := s.userRepo.Update(r.Context(), u); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to update profile", "user_id", u.ID, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	s.writeMe(w, r, u)
}

type updatePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// handleUpdatePassword allows a user to change their password
func (s *Server) handleUpdatePassword(w http.ResponseWriter, r *http.Request) {
	var req updatePasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.OldPassword == "" || req.NewPassword == "" {
		http.Error(w, "Old and new passwords are required", http.StatusBadRequest)
		return
	}

	// Extract user ID from context (set by auth middleware)
	userID, ok := auth.GetUserIDFromContext(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	token, err := s.authService.ChangePassword(r.Context(), userID, security.ClientIP(r), req.OldPassword, req.NewPassword)
	if err != nil {
		if tooManyPasswordAttempts(w, err) {
			return
		}
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			// 403, not 401: the session is fine, only the confirmation was wrong
			http.Error(w, "Incorrect old password", http.StatusForbidden)
		case errors.Is(err, user.ErrWeakPassword):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			s.logger.ErrorContext(r.Context(), "failed to update password", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
		return
	}

	// Every other session for this account is now signed out; this one
	// continues with the new token
	if r.Header.Get(auth.SessionHeader) != "" {
		auth.SetSessionCookie(w, r, token)
	}
	respondJSON(w, http.StatusOK, map[string]string{"message": "Password updated successfully", "token": token})
}

// tooManyPasswordAttempts answers 429 with Retry-After when err says the
// account has failed too many password confirmations, and reports whether it did
func tooManyPasswordAttempts(w http.ResponseWriter, err error) bool {
	var tooMany *auth.TooManyAttemptsError
	if !errors.As(err, &tooMany) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooMany.RetryAfter.Seconds()))))
	if tooMany.Codes {
		http.Error(w, "Too many wrong codes. Try again later.", http.StatusTooManyRequests)
		return true
	}
	http.Error(w, "Too many incorrect passwords. Try again later.", http.StatusTooManyRequests)
	return true
}
