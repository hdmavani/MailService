package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/importer"
	"github.com/hdmavani/MailService/internal/mailbox"
)

// Importing mail from another provider: admins only, from a dashboard
// session. The dashboard drives it one message per request, so each request
// stays short, a failed message doesn't stop the rest, and nothing about an
// import lives on the server between requests. A Resend API key is sent with
// each request and used for it only: never stored, logged or returned.

// importTimeout is how long one import request may take: one message, which
// may be large and come over a slow link
const importTimeout = 5 * time.Minute

func (s *Server) importer() *importer.Importer {
	return &importer.Importer{
		Store:     s.mailStore,
		Emails:    s.emailRepo,
		Domains:   s.domainRepo,
		Mailboxes: s.mailboxRepo,
		Log:       s.logger,
		MaxSize:   s.config.Storage.MaxSizeBytes,
		Filter:    s.filter,
	}
}

// extendDeadlines gives one import request longer than the server's default
// 30 seconds, for a large upload or download
func extendDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(importTimeout)
	rc.SetReadDeadline(deadline)
	rc.SetWriteDeadline(deadline)
}

// importTarget resolves the mailbox an import writes to, answering the
// request itself when it can't
func (s *Server) importTarget(w http.ResponseWriter, r *http.Request, im *importer.Importer, address string) (importer.Target, bool) {
	t, err := im.Resolve(r.Context(), address)
	switch {
	case errors.Is(err, importer.ErrInvalidAddress), errors.Is(err, importer.ErrUnknownDomain):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return t, false
	case err != nil:
		s.logger.ErrorContext(r.Context(), "failed to resolve import mailbox", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return t, false
	}
	return t, true
}

// importResult answers with what happened to one message
func (s *Server) importResult(w http.ResponseWriter, r *http.Request, res *importer.Result, err error, source string) {
	ctx := r.Context()
	switch {
	case errors.Is(err, importer.ErrTooLarge):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		var re *importer.ResendError
		if errors.As(err, &re) {
			http.Error(w, re.Error(), http.StatusBadGateway)
			return
		}
		s.logger.WarnContext(ctx, "import failed", "source", source, "error", err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if !res.Duplicate {
		if actor, ok := s.currentUser(w, r); ok {
			s.logger.AuditAdmin(ctx, "email.import."+source, actor.ID, res.ID)
		}
	}
	respondJSON(w, http.StatusOK, res)
}

// POST /api/admin/import/eml?address=info@example.com
// Body: one raw RFC-822 message, as uploaded
func (s *Server) handleImportEML(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w)
	im := s.importer()
	t, ok := s.importTarget(w, r, im, r.URL.Query().Get("address"))
	if !ok {
		return
	}
	if im.MaxSize > 0 && r.ContentLength > im.MaxSize {
		http.Error(w, importer.ErrTooLarge.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	res, err := im.Import(r.Context(), t, r.Body, time.Time{})
	s.importResult(w, r, res, err, "eml")
}

// resendSMTPHost is Resend's SMTP relay. Its password is an API key, so a
// domain that sends through Resend already holds a key an import can use.
const resendSMTPHost = "smtp.resend.com"

// resendRelayKey returns the API key a domain's Resend relay uses, or "" when
// the domain doesn't send through Resend
func resendRelayKey(d *domain.Domain) string {
	if d == nil || d.OutboundProvider != "smtp" {
		return ""
	}
	var c domain.OutboundConfigSMTP
	if json.Unmarshal(d.OutboundConfig, &c) != nil || !strings.EqualFold(strings.TrimSpace(c.Host), resendSMTPHost) {
		return ""
	}
	return strings.TrimSpace(c.Pass)
}

// resendClient is a Resend client with the key the request names: typed in
// (api_key), or the saved relay password of a domain that sends through
// Resend (key_domain, a domain ID). The saved key never leaves the server.
func (s *Server) resendClient(w http.ResponseWriter, r *http.Request, apiKey, keyDomain string) (*importer.Resend, bool) {
	keyDomain = strings.TrimSpace(keyDomain)
	if keyDomain == "" {
		return s.newResend(apiKey), true
	}
	d, err := s.domainRepo.GetByID(r.Context(), keyDomain)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to load domain for Resend key", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return nil, false
	}
	key := resendRelayKey(d)
	if key == "" {
		http.Error(w, "That domain doesn't send through Resend, so it has no Resend key to use", http.StatusBadRequest)
		return nil, false
	}
	return s.newResend(key), true
}

// GET /api/admin/import/resend/keys
// Domains whose relay is Resend, whose saved key an import can use. Only
// names; never the key.
func (s *Server) handleResendKeys(w http.ResponseWriter, r *http.Request) {
	domains, err := s.domainRepo.List(r.Context())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list domains", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	type keyDomain struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := []keyDomain{}
	for i := range domains {
		if resendRelayKey(&domains[i]) != "" {
			out = append(out, keyDomain{ID: domains[i].ID, Name: domains[i].Name})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

type resendListRequest struct {
	APIKey    string `json:"api_key"`
	KeyDomain string `json:"key_domain"` // or use this domain's Resend relay key
	Address   string `json:"address"`    // mailbox here to import into
	Domain    string `json:"domain"`     // or every address on this domain, instead of Address
	Source    string `json:"source"`     // address as Resend has it; defaults to Address
	After     string `json:"after"`      // last Resend ID of the previous page
}

type resendListItem struct {
	ID         string    `json:"id"`
	Address    string    `json:"address"` // the mailbox here it goes into
	From       string    `json:"from"`
	Subject    string    `json:"subject"`
	ReceivedAt time.Time `json:"received_at"`
	Imported   bool      `json:"imported"` // the mailbox already holds its Message-ID
}

// POST /api/admin/import/resend/list
// One page (up to 100) of the mail Resend received for an address, marking
// what the mailbox already holds
func (s *Server) handleResendList(w http.ResponseWriter, r *http.Request) {
	var req resendListRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	// One address, filtered by Resend; or a whole domain, where Resend lists
	// everything and each message goes to its recipients on the domain
	var address, domainName, source string
	if d := strings.ToLower(strings.TrimSpace(req.Domain)); d != "" {
		found, err := s.domainRepo.GetByName(r.Context(), d)
		if err != nil {
			s.logger.ErrorContext(r.Context(), "failed to look up import domain", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if found == nil {
			http.Error(w, importer.ErrUnknownDomain.Error(), http.StatusBadRequest)
			return
		}
		domainName = found.Name
	} else {
		t, ok := s.importTarget(w, r, s.importer(), req.Address)
		if !ok {
			return
		}
		address = t.Mailbox
		source = strings.TrimSpace(req.Source)
		if source == "" {
			source = address
		}
	}

	client, ok := s.resendClient(w, r, req.APIKey, req.KeyDomain)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	page, err := client.List(ctx, source, strings.TrimSpace(req.After))
	if err != nil {
		var re *importer.ResendError
		if errors.As(err, &re) {
			http.Error(w, re.Error(), http.StatusBadGateway)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	items := make([]resendListItem, 0, len(page.Emails))
	for _, e := range page.Emails {
		targets := []string{address}
		if domainName != "" {
			targets = recipientsOn(domainName, e.To, e.Cc)
		}
		for _, target := range targets {
			item := resendListItem{ID: e.ID, Address: target, From: e.From, Subject: e.Subject, ReceivedAt: e.CreatedAt}
			if e.MessageID != "" {
				if item.Imported, err = s.emailRepo.HasMessageID(r.Context(), target, e.MessageID); err != nil {
					s.logger.ErrorContext(r.Context(), "failed to check imported message", "error", err)
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
			}
			items = append(items, item)
		}
	}
	next := ""
	if page.HasMore && len(page.Emails) > 0 {
		next = page.Emails[len(page.Emails)-1].ID
	}
	respondJSON(w, http.StatusOK, map[string]any{"emails": items, "next": next})
}

// POST /api/admin/import/resend/email
// Downloads one message Resend received and stores it in the mailbox
func (s *Server) handleResendImport(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w)
	var req struct {
		APIKey    string `json:"api_key"`
		KeyDomain string `json:"key_domain"`
		Address   string `json:"address"`
		ID        string `json:"id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	im := s.importer()
	t, ok := s.importTarget(w, r, im, req.Address)
	if !ok {
		return
	}
	client, ok := s.resendClient(w, r, req.APIKey, req.KeyDomain)
	if !ok {
		return
	}
	raw, receivedAt, err := client.Raw(r.Context(), strings.TrimSpace(req.ID))
	if err != nil {
		s.importResult(w, r, nil, err, "resend")
		return
	}
	defer raw.Close()
	res, err := im.Import(r.Context(), t, raw, receivedAt)
	s.importResult(w, r, res, err, "resend")
}

// recipientsOn returns the distinct addresses on domain among a message's
// recipients ("Name <a@b>" or bare), normalized
func recipientsOn(domain string, lists ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range lists {
		for _, raw := range list {
			addr := raw
			if parsed, err := mail.ParseAddress(raw); err == nil {
				addr = parsed.Address
			}
			norm, err := mailbox.Normalize(addr)
			if err != nil || !strings.EqualFold(mailbox.DomainOf(norm), domain) || seen[norm] {
				continue
			}
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}
