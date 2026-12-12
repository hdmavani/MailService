package http

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/outbound"
)

// Mail held for later (undo send, scheduled send) is stored and recorded
// under "sent" with a send time, exactly as it will go out. The outbox
// checks every few seconds and sends what is due; cancelling turns a waiting
// message into a draft. Both take the message out of the queue atomically
// (email.ClaimScheduled), so a message is never both sent and cancelled.

// OutboxInterval is how often the outbox looks for mail that is due
const OutboxInterval = 5 * time.Second

// RunOutbox sends held mail as it falls due, until ctx ends
func (s *Server) RunOutbox(ctx context.Context) {
	ticker := time.NewTicker(OutboxInterval)
	defer ticker.Stop()
	for {
		s.SendDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SendDue sends every held message whose time has come, oldest first
func (s *Server) SendDue(ctx context.Context) {
	for {
		ids, err := s.emailRepo.DueScheduled(ctx, time.Now(), 50)
		if err != nil {
			s.logger.ErrorContext(ctx, "outbox: failed to list due mail", "error", err)
			return
		}
		if len(ids) == 0 {
			return
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return
			}
			s.sendHeld(ctx, id)
		}
	}
}

// sendHeld sends one held message, if it is still waiting
func (s *Server) sendHeld(ctx context.Context, id string) {
	claimed, err := s.emailRepo.ClaimScheduled(ctx, id, "sent", []string{flagSending, "read", "seen"})
	if err != nil {
		s.logger.ErrorContext(ctx, "outbox: failed to claim", "id", id, "error", err)
		return
	}
	if !claimed {
		return // cancelled a moment ago
	}
	failed := func(why string, err error) {
		s.logger.ErrorContext(ctx, "outbox: "+why, "id", id, "error", err)
		if err := s.emailRepo.UpdateFlags(ctx, id, []string{flagFailed, "read", "seen"}); err != nil {
			s.logger.ErrorContext(ctx, "outbox: failed to mark email as failed", "id", id, "error", err)
		}
	}

	e, err := s.emailRepo.GetByID(ctx, id)
	if err != nil {
		failed("held message vanished", err)
		return
	}
	raw, err := os.ReadFile(s.mailStore.Get(e.FilePath))
	if err != nil {
		failed("held message file can't be read", err)
		return
	}
	req, err := outbound.RequestFromMessage(raw)
	if err != nil {
		failed("held message can't be sent", err)
		return
	}
	d, err := s.domainRepo.GetByName(ctx, e.Domain)
	if err != nil || d == nil {
		if err == nil {
			err = errors.New("domain was removed")
		}
		failed("held message's domain is gone", err)
		return
	}

	sendCtx, cancel := context.WithTimeout(ctx, outbound.MaxSendTime+time.Minute)
	defer cancel()
	if _, err := s.deliverSent(sendCtx, d, id, req); err != nil {
		// deliverSent logged it and marked the message failed; it shows
		// as "Not sent" in Sent, like a send that failed at once
		return
	}
}

// handleCancelSend stops a held message from going out and keeps it as a
// draft, which it returns
func (s *Server) handleCancelSend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	e, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}
	claimed, err := s.emailRepo.ClaimScheduled(ctx, e.ID, "drafts", []string{"read", "seen"})
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to cancel send", "id", e.ID, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if !claimed {
		http.Error(w, "It's too late to cancel: this message has already gone out", http.StatusConflict)
		return
	}
	draft, err := s.emailRepo.GetByID(ctx, e.ID)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to load cancelled message", "id", e.ID, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.InfoContext(ctx, "scheduled email cancelled", "id", e.ID)
	respondJSON(w, http.StatusOK, draft)
}

// unscheduleForTrash cancels a held message that is being moved to the
// trash, so it doesn't go out from there: it becomes a draft in the trash
func (s *Server) unscheduleForTrash(ctx context.Context, e *email.Email) error {
	_, err := s.emailRepo.ClaimScheduled(ctx, e.ID, "drafts", []string{"read", "seen"})
	return err
}
