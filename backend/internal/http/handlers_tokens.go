package http

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/security"
)

// Messages one agent token may send per window. People sending from the
// dashboard aren't limited; an agent that has been talked into spamming by a
// message it read is.
const (
	maxAgentSends   = 30
	agentSendWindow = time.Hour
)

type createTokenRequest struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays int      `json:"expires_in_days"` // 1-365; 0 means 90
	// The account password, confirmed again: a stolen dashboard session
	// alone can't mint a long-lived credential
	Password string `json:"password"`
}

type createTokenResponse struct {
	Token  *apitoken.Token `json:"token"`
	Secret string          `json:"secret"` // shown this once, never stored
}

// handleListTokens returns the signed-in account's usable agent tokens
func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	tokens, err := s.tokenRepo.ListByUser(r.Context(), u.ID)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list tokens", "error", err)
		http.Error(w, "Failed to list tokens", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, tokens)
}

// handleCreateToken makes an agent token for the signed-in account
func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req createTokenRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	name, err := apitoken.NormalizeName(req.Name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	scopes, err := apitoken.NormalizeScopes(req.Scopes)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	lifetime, err := apitoken.Lifetime(req.ExpiresInDays)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := s.authService.VerifyPassword(ctx, u.ID, security.ClientIP(r), req.Password); err != nil {
		if tooManyPasswordAttempts(w, err) {
			return
		}
		if errors.Is(err, auth.ErrInvalidCredentials) {
			// 403, not 401: the session is fine, only the confirmation was wrong
			http.Error(w, "Incorrect password", http.StatusForbidden)
			return
		}
		s.logger.ErrorContext(ctx, "failed to verify password", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	t, secret, err := s.tokenRepo.Create(ctx, u.ID, name, scopes, lifetime)
	if err != nil {
		if errors.Is(err, apitoken.ErrTooMany) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.logger.ErrorContext(ctx, "failed to create token", "error", err)
		http.Error(w, "Failed to create token", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAgentToken(ctx, "create", u.ID, t.ID, t.UserID, scopes)
	respondJSON(w, http.StatusCreated, createTokenResponse{Token: t, Secret: secret})
}

// handleRevokeToken ends one of the signed-in account's agent tokens
func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	s.revokeToken(w, r, u.ID, u.ID)
}

// handleAdminListTokens returns every usable agent token on the server
func (s *Server) handleAdminListTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.tokenRepo.ListActive(r.Context())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list tokens", "error", err)
		http.Error(w, "Failed to list tokens", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, tokens)
}

// handleAdminRevokeToken ends any account's agent token
func (s *Server) handleAdminRevokeToken(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	s.revokeToken(w, r, u.ID, "")
}

// revokeToken revokes the token named in the URL; owner "" means any account's
func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request, actorID, owner string) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.tokenRepo.Revoke(ctx, id, owner); err != nil {
		if errors.Is(err, apitoken.ErrNotFound) {
			http.Error(w, "Token not found", http.StatusNotFound)
			return
		}
		s.logger.ErrorContext(ctx, "failed to revoke token", "error", err)
		http.Error(w, "Failed to revoke token", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAgentToken(ctx, "revoke", actorID, id, owner, nil)
	w.WriteHeader(http.StatusNoContent)
}

// limitAgentSends caps how many messages one agent token sends per window.
// Dashboard sessions pass straight through.
func (s *Server) limitAgentSends(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t, ok := auth.TokenFromContext(r.Context()); ok {
			// Every attempt counts, sent or not, so a refused relay can't be
			// retried without end
			if wait := s.agentSends.Begin(t.ID); wait > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				http.Error(w, "This agent token has reached its sending limit. Try again later.", http.StatusTooManyRequests)
				return
			}
			s.agentSends.Done(t.ID, true)
		}
		next.ServeHTTP(w, r)
	})
}
