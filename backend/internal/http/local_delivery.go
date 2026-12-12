package http

import (
	"bytes"
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/outbound"
	"github.com/hdmavani/MailService/internal/parser"
)

// splitRecipients sorts a message's envelope into addresses on domains this
// server hosts, which are delivered straight to their inboxes, and everyone
// else, who is reached through the sending domain's relay.
func (s *Server) splitRecipients(ctx context.Context, envelope []string) (local, external []string, err error) {
	hosted := map[string]bool{}
	for _, address := range envelope {
		name := mailbox.DomainOf(address)
		ok, seen := hosted[name]
		if !seen {
			d, err := s.domainRepo.GetByName(ctx, name)
			if err != nil {
				return nil, nil, err
			}
			ok = d != nil
			hosted[name] = ok
		}
		if ok {
			local = append(local, strings.ToLower(address))
		} else {
			external = append(external, address)
		}
	}
	return local, external, nil
}

// deliverLocally stores one copy of the message in each local recipient's
// inbox, exactly as if it had arrived from outside: on disk first, then its
// metadata, owned by whoever holds the address ("" if no one does, so only
// admins see it). raw must not carry the Bcc header.
func (s *Server) deliverLocally(ctx context.Context, req *outbound.SendRequest, raw []byte, recipients []string) error {
	shown := make([]string, 0, len(req.To)+len(req.Cc))
	for _, a := range append(append([]*mail.Address{}, req.To...), req.Cc...) {
		shown = append(shown, displayAddress(a))
	}

	// The text, for a sign-in code and for rules that test the body; the
	// same for every recipient
	text := parser.ArrivalText(bytes.NewReader(raw))
	code := parser.FindCode(req.Subject, text)

	for _, address := range recipients {
		domainName := mailbox.DomainOf(address)
		owner, err := s.mailboxRepo.OwnerOf(ctx, address)
		if err != nil {
			return fmt.Errorf("looking up %s: %w", address, err)
		}

		stored, err := s.mailStore.Store(ctx, domainName, address, bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("storing for %s: %w", address, err)
		}

		received := &email.Email{
			ID:         stored.ID,
			OwnerID:    owner,
			Domain:     domainName,
			Mailbox:    address,
			MessageID:  req.MessageID,
			References: append([]string{req.InReplyTo}, req.References...),
			Sender:     displayAddress(req.From),
			Recipients: shown,
			Subject:    req.Subject,
			ReceivedAt: time.Now(),
			FilePath:   stored.FilePath,
			SizeBytes:  stored.Size,
			Code:       code,
		}
		// Colleagues' mail has no outside headers to judge; the reader's
		// block list and rules apply
		filing := s.filter.File(ctx, owner, filter.Message{From: received.Sender, To: shown, Subject: req.Subject, Body: text}, nil)
		received.Flags = append([]string{}, filing.Flags...)
		if err := s.emailRepo.Insert(ctx, received); err != nil {
			if rmErr := s.mailStore.Delete(stored.FilePath); rmErr != nil {
				s.logger.ErrorContext(ctx, "failed to remove unrecorded local delivery", "id", stored.ID, "error", rmErr)
			}
			return fmt.Errorf("recording for %s: %w", address, err)
		}
		if err := filing.Mark(ctx, stored.ID); err != nil {
			s.logger.ErrorContext(ctx, "failed to apply rules to local delivery", "id", stored.ID, "error", err)
		}
		s.mailStored(ctx, received)

		s.logger.AuditInbound(ctx, stored.ID, domainName, address, received.Sender, stored.Size)
	}
	return nil
}
