package http

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/parser"
)

// classify files a message arriving from outside (inbound or imported) for
// the account that will read it: Spam, Promotions, or nothing for the inbox
func (s *Server) classify(ctx context.Context, ownerID string, h *parser.Headers, body string) filter.Filing {
	if h == nil {
		return filter.Filing{}
	}
	return s.filter.File(ctx, ownerID, filter.Message{From: h.From, To: h.To, Subject: h.Subject, Body: body}, h.Header)
}

// storedText reads a stored message's text, for rules on the body ("" when
// it can't be read)
func (s *Server) storedText(filePath string) string {
	f, err := os.Open(s.mailStore.Get(filePath))
	if err != nil {
		return ""
	}
	defer f.Close()
	return parser.ArrivalText(f)
}

// handleFileEmail moves one message under Spam (email.FlagSpam), Promotions
// (email.FlagPromotion) or back to the inbox ("")
func (s *Server) handleFileEmail(category string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, ok := s.ownedEmail(w, r)
		if !ok {
			return
		}
		if err := s.emailRepo.SetCategory(r.Context(), e.ID, category); err != nil {
			s.logger.ErrorContext(r.Context(), "failed to file email", "email_id", e.ID, "error", err)
			http.Error(w, "Failed to move email", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

// GET /api/blocked-senders
func (s *Server) handleListBlocked(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	list, err := s.filter.Blocks.List(r.Context(), u.ID)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list blocked senders", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// POST /api/blocked-senders {"pattern": "news@shop.example" | "shop.example"}
// Blocks a sender for the signed-in account and files the mail it already
// has from them under Spam. Answers with the entry and how many moved.
func (s *Server) handleBlockSender(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Pattern string `json:"pattern"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	blk, err := s.filter.Blocks.Add(r.Context(), u.ID, req.Pattern)
	if err != nil {
		if errors.Is(err, filter.ErrInvalidPattern) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.logger.ErrorContext(r.Context(), "failed to block sender", "error", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	moved, err := s.emailRepo.FileFrom(r.Context(), viewerFor(u), func(sender string) bool {
		return filter.Matches(blk.Pattern, filter.SenderAddress(sender))
	}, email.FlagSpam)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to file blocked sender's mail", "error", err)
	}
	respondJSON(w, http.StatusCreated, map[string]any{"block": blk, "moved": moved})
}

// DELETE /api/blocked-senders/{id}
// Unblocks a sender. Mail already filed under Spam stays there; the reader
// moves back what they want.
func (s *Server) handleUnblockSender(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	switch err := s.filter.Blocks.Remove(r.Context(), u.ID, chi.URLParam(r, "id")); {
	case errors.Is(err, filter.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		s.logger.ErrorContext(r.Context(), "failed to unblock sender", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
