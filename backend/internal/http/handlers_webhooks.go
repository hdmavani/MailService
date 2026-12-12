package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/internal/webhook"
)

// SetWebhooks turns on webhooks
func (s *Server) SetWebhooks(w *webhook.Service) { s.webhooks = w }

// mailStored is called once arriving mail (inbound or local delivery) is
// stored and recorded. A webhook problem never fails the delivery.
func (s *Server) mailStored(ctx context.Context, e *email.Email) {
	s.events.mailArrived(e)
	if s.webhooks == nil {
		return
	}
	if err := s.webhooks.Received(ctx, e); err != nil {
		s.logger.ErrorContext(ctx, "failed to queue webhook events", "email_id", e.ID, "error", err)
	}
}

func (s *Server) webhookError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, webhook.ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, webhook.ErrNotFound):
		http.Error(w, "Webhook not found", http.StatusNotFound)
	default:
		s.logger.ErrorContext(r.Context(), "webhook request failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

func (s *Server) webhooksFor(w http.ResponseWriter, r *http.Request) (*user.User, bool) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return nil, false
	}
	if s.webhooks == nil {
		http.Error(w, "Webhooks are not available", http.StatusNotFound)
		return nil, false
	}
	return u, true
}

// webhookAddressOK reports whether a webhook may be limited to address:
// "" (every inbox it covers), one of the account's addresses, or for admins
// also an inbox no one holds. Mail other accounts hold never reaches an
// admin's webhooks.
func (s *Server) webhookAddressOK(ctx context.Context, u *user.User, address string) (bool, error) {
	if address == "" {
		return true, nil
	}
	owners := []string{u.ID}
	if u.IsAdmin() {
		owners = append(owners, "")
	}
	for _, owner := range owners {
		boxes, err := s.mailboxRepo.ListByUser(ctx, owner)
		if err != nil {
			return false, err
		}
		for _, b := range boxes {
			if strings.EqualFold(b.Address, address) {
				return true, nil
			}
		}
	}
	return false, nil
}

type webhookInput struct {
	URL     string `json:"url"`
	Address string `json:"address"`
	Enabled *bool  `json:"enabled"`
}

func (s *Server) readWebhookInput(w http.ResponseWriter, r *http.Request, u *user.User) (webhookInput, bool) {
	var in webhookInput
	if !decodeJSON(w, r, &in) {
		return in, false
	}
	in.Address = strings.ToLower(strings.TrimSpace(in.Address))
	ok, err := s.webhookAddressOK(r.Context(), u, in.Address)
	if err != nil {
		s.webhookError(w, r, err)
		return in, false
	}
	if !ok {
		http.Error(w, "invalid webhook: you don't read that address", http.StatusBadRequest)
		return in, false
	}
	return in, true
}

// GET /api/webhooks
func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	u, ok := s.webhooksFor(w, r)
	if !ok {
		return
	}
	list, err := s.webhooks.List(r.Context(), u.ID)
	if err != nil {
		s.webhookError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// POST /api/webhooks {"url", "address"} → {"webhook", "secret"}; the
// signing secret is shown only here
func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	u, ok := s.webhooksFor(w, r)
	if !ok {
		return
	}
	in, ok := s.readWebhookInput(w, r, u)
	if !ok {
		return
	}
	h, secret, err := s.webhooks.Create(r.Context(), u.ID, in.URL, in.Address)
	if err != nil {
		s.webhookError(w, r, err)
		return
	}
	s.logger.InfoContext(r.Context(), "webhook created", "user_id", u.ID, "webhook_id", h.ID)
	respondJSON(w, http.StatusCreated, map[string]any{"webhook": h, "secret": secret})
}

// PUT /api/webhooks/{id} {"url", "address", "enabled"}
func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	u, ok := s.webhooksFor(w, r)
	if !ok {
		return
	}
	in, ok := s.readWebhookInput(w, r, u)
	if !ok {
		return
	}
	h, err := s.webhooks.Update(r.Context(), u.ID, chi.URLParam(r, "id"), in.URL, in.Address, in.Enabled == nil || *in.Enabled)
	if err != nil {
		s.webhookError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, h)
}

// DELETE /api/webhooks/{id}
func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	u, ok := s.webhooksFor(w, r)
	if !ok {
		return
	}
	if err := s.webhooks.Delete(r.Context(), u.ID, chi.URLParam(r, "id")); err != nil {
		s.webhookError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/webhooks/{id}/test: sends a ping now and answers its delivery
func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	u, ok := s.webhooksFor(w, r)
	if !ok {
		return
	}
	d, err := s.webhooks.Test(r.Context(), u.ID, chi.URLParam(r, "id"))
	if err != nil {
		s.webhookError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, d)
}

// GET /api/webhooks/{id}/deliveries: the latest 50 events, newest first
func (s *Server) handleWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	u, ok := s.webhooksFor(w, r)
	if !ok {
		return
	}
	list, err := s.webhooks.Deliveries(r.Context(), u.ID, chi.URLParam(r, "id"), 50)
	if err != nil {
		s.webhookError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// deleteWebhooks removes an account's webhooks, for an account going away
func (s *Server) deleteWebhooks(ctx context.Context, userID string) error {
	if s.webhooks == nil {
		return nil
	}
	return s.webhooks.DeleteByUser(ctx, userID)
}
