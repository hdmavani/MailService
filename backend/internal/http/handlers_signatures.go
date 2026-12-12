package http

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/hdmavani/MailService/internal/signature"
)

// Signatures are an account's own, one per address it sends as. The
// dashboard and the apps add the one for the From address when writing or
// replying; maild never adds them to mail on its own.

type signatureRequest struct {
	Address string `json:"address"`
	HTML    string `json:"html"` // empty removes the signature
}

// handleListSignatures returns the signed-in account's signatures
func (s *Server) handleListSignatures(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	list, err := s.signatureRepo.List(r.Context(), u.ID)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list signatures", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// handleSetSignature saves (or, with no content, removes) the signature for
// one address the account may send as
func (s *Server) handleSetSignature(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req signatureRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(req.Address))
	at := -1
	if err == nil {
		at = strings.LastIndex(addr.Address, "@")
	}
	if at < 1 || addr.Name != "" {
		http.Error(w, "Enter one address, like you@example.com", http.StatusBadRequest)
		return
	}
	address := strings.ToLower(addr.Address)

	d, err := s.domainRepo.GetByName(ctx, address[at+1:])
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to look up domain", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	allowed, err := s.mayUseAddress(ctx, u, address)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to check address", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if d == nil || !allowed {
		http.Error(w, "You can only add signatures to addresses you send from", http.StatusForbidden)
		return
	}

	saved, err := s.signatureRepo.Set(ctx, u.ID, address, req.HTML)
	switch {
	case errors.Is(err, signature.ErrTooLong), errors.Is(err, signature.ErrTooMany):
		http.Error(w, capitalize(err.Error()), http.StatusBadRequest)
		return
	case err != nil:
		s.logger.ErrorContext(ctx, "failed to save signature", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if saved == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	respondJSON(w, http.StatusOK, saved)
}
