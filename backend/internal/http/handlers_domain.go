package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/security"
)

// domainView is a domain as the API shows it. Users only see the name and
// whether it can send; secrets and relay credentials stay with admins.
type domainView struct {
	domain.Domain
	CanSend bool `json:"can_send"`
}

func viewDomain(d domain.Domain, full bool) domainView {
	v := domainView{Domain: d, CanSend: canSend(d)}
	if !full {
		v.HMACSecret = ""
		v.OutboundConfig = nil
	} else {
		v.OutboundConfig = redactOutbound(d.OutboundConfig)
	}
	return v
}

// redactOutbound removes the SMTP password from a relay config before it
// leaves the server, even for admins: the dashboard only needs to know one is
// set (smtp_pass_set). Leaving the password empty in an update keeps it.
func redactOutbound(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return json.RawMessage("{}")
	}
	if pass, _ := cfg["smtp_pass"].(string); pass != "" {
		cfg["smtp_pass_set"] = true
	}
	delete(cfg, "smtp_pass")
	out, err := json.Marshal(cfg)
	if err != nil {
		return json.RawMessage("{}")
	}
	return out
}

// errNewRelayPassword: the relay changed but no password came with it
var errNewRelayPassword = errors.New("enter the SMTP password again: the host, port or username changed")

// keepSMTPPassword turns an update's relay config into what is stored. The
// update is decoded once into the typed config; the same-relay check runs on
// that value and exactly that value is saved, so differently-cased or
// repeated keys can't make the checked host differ from the stored one.
// An empty smtp_pass keeps the saved password, since the dashboard never
// receives it, but only for the same relay (host, port and username):
// otherwise pointing the host at another server would hand it the password.
func keepSMTPPassword(update, stored json.RawMessage) (json.RawMessage, error) {
	var now domain.OutboundConfigSMTP
	if err := json.Unmarshal(update, &now); err != nil {
		return nil, errors.New("invalid SMTP settings")
	}
	now.Host = strings.TrimSpace(now.Host)
	now.User = strings.TrimSpace(now.User)
	if now.Port == 0 {
		now.Port = domain.DefaultSMTPPort
	}
	if now.Port < 1 || now.Port > 65535 {
		return nil, errors.New("the SMTP port must be between 1 and 65535 (usually 587, or 465 for TLS)")
	}

	if now.Pass == "" {
		var old domain.OutboundConfigSMTP
		if json.Unmarshal(stored, &old) == nil && old.Pass != "" && now.Host != "" {
			if old.Port == 0 {
				old.Port = domain.DefaultSMTPPort // saved without one, used as 587
			}
			sameRelay := strings.EqualFold(now.Host, strings.TrimSpace(old.Host)) &&
				now.Port == old.Port && now.User == strings.TrimSpace(old.User)
			if !sameRelay {
				return nil, errNewRelayPassword
			}
			now.Pass = old.Pass
		}
	}
	if now.Host == "" {
		// No relay: nothing worth keeping
		return json.RawMessage("{}"), nil
	}
	out, err := json.Marshal(now)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// canSend reports whether a domain has an SMTP relay configured
func canSend(d domain.Domain) bool {
	if d.OutboundProvider != "smtp" {
		return false
	}
	var cfg domain.OutboundConfigSMTP
	return json.Unmarshal(d.OutboundConfig, &cfg) == nil && cfg.Host != ""
}

// domainFromURL loads the domain named by the {id} URL parameter
func (s *Server) domainFromURL(w http.ResponseWriter, r *http.Request) (*domain.Domain, bool) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, "Domain ID is required", http.StatusBadRequest)
		return nil, false
	}

	d, err := s.domainRepo.GetByID(r.Context(), id)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to get domain", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return nil, false
	}
	if d == nil {
		http.Error(w, "Domain not found", http.StatusNotFound)
		return nil, false
	}
	return d, true
}

// handleListDomains returns every domain to admins, and to users the domains
// their addresses are on
func (s *Server) handleListDomains(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	var domains []domain.Domain
	var err error
	if u.IsAdmin() {
		domains, err = s.domainRepo.List(ctx)
	} else {
		var boxes []mailbox.Mailbox
		if boxes, err = s.mailboxRepo.ListByUser(ctx, u.ID); err == nil {
			domains, err = s.domainRepo.ListByNames(ctx, domainNames(boxes))
		}
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to list domains", "error", err)
		http.Error(w, "Failed to list domains", http.StatusInternalServerError)
		return
	}

	out := make([]domainView, 0, len(domains))
	for _, d := range domains {
		out = append(out, viewDomain(d, u.IsAdmin()))
	}
	respondJSON(w, http.StatusOK, out)
}

// handleCreateDomain adds a new domain (admins only)
func (s *Server) handleCreateDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	var input struct {
		Name             string          `json:"name"`
		OutboundProvider string          `json:"outbound_provider"`
		OutboundConfig   json.RawMessage `json:"outbound_config"`
		HMACSecret       string          `json:"hmac_secret"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}

	name := domain.NormalizeName(input.Name)
	if name == "" {
		http.Error(w, "Domain name is required", http.StatusBadRequest)
		return
	}
	if !domain.ValidName(name) {
		http.Error(w, "Enter a domain name like example.com", http.StatusBadRequest)
		return
	}
	if !domain.ValidProvider(input.OutboundProvider) {
		http.Error(w, "Unsupported outbound provider", http.StatusBadRequest)
		return
	}

	if input.HMACSecret != "" && len(input.HMACSecret) < security.MinSecretLength {
		http.Error(w, fmt.Sprintf("HMAC secret must be at least %d characters", security.MinSecretLength), http.StatusBadRequest)
		return
	}
	d := &domain.Domain{
		Name:             name,
		HMACSecret:       input.HMACSecret,
		OutboundProvider: input.OutboundProvider,
		OutboundConfig:   input.OutboundConfig,
	}
	if !s.addDomain(w, r, d) {
		return
	}

	s.logger.AuditAdmin(ctx, "domain.create", actor.ID, d.ID)
	respondJSON(w, http.StatusCreated, viewDomain(*d, true))
}

// handleDeleteDomain stops a domain receiving mail and unassigns its
// addresses. Stored messages stay; admins can still read them.
func (s *Server) handleDeleteDomain(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	d, ok := s.domainFromURL(w, r)
	if !ok {
		return
	}

	if err := s.mailboxRepo.DeleteByDomain(r.Context(), d.Name); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to unassign domain addresses", "error", err)
		http.Error(w, "Failed to delete domain", http.StatusInternalServerError)
		return
	}
	if err := s.domainRepo.Delete(r.Context(), d.ID); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to delete domain", "error", err)
		http.Error(w, "Failed to delete domain", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAdmin(r.Context(), "domain.delete", actor.ID, d.ID)
	w.WriteHeader(http.StatusOK)
}

// handleUpdateDomain updates a domain's configuration (admins only)
func (s *Server) handleUpdateDomain(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	var input struct {
		HMACSecret       string          `json:"hmac_secret"`
		OutboundProvider *string         `json:"outbound_provider"`
		OutboundConfig   json.RawMessage `json:"outbound_config"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}

	// Fetch existing domain
	d, ok := s.domainFromURL(w, r)
	if !ok {
		return
	}

	// Update fields
	if input.HMACSecret != "" {
		if len(input.HMACSecret) < security.MinSecretLength {
			http.Error(w, fmt.Sprintf("HMAC secret must be at least %d characters", security.MinSecretLength), http.StatusBadRequest)
			return
		}
		d.HMACSecret = input.HMACSecret
	}
	if input.OutboundProvider != nil {
		if !domain.ValidProvider(*input.OutboundProvider) {
			http.Error(w, "Unsupported outbound provider", http.StatusBadRequest)
			return
		}
		d.OutboundProvider = *input.OutboundProvider
	}
	if input.OutboundConfig != nil {
		cfg, err := keepSMTPPassword(input.OutboundConfig, d.OutboundConfig)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		d.OutboundConfig = cfg
	}
	if err := s.domainRepo.Update(r.Context(), d); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to update domain", "error", err)
		http.Error(w, "Failed to update domain", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAdmin(r.Context(), "domain.update", actor.ID, d.ID)
	respondJSON(w, http.StatusOK, viewDomain(*d, true))
}

// addDomain stores a new domain, generating its signing secret when it has
// none. It answers for failures (409 when the name exists) and reports
// whether the domain was created.
func (s *Server) addDomain(w http.ResponseWriter, r *http.Request, d *domain.Domain) bool {
	ctx := r.Context()
	existing, err := s.domainRepo.GetByName(ctx, d.Name)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to check domain", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return false
	}
	if existing != nil {
		http.Error(w, domain.ErrExists.Error(), http.StatusConflict)
		return false
	}
	if d.HMACSecret == "" {
		if d.HMACSecret, err = security.GenerateRandomString(32); err != nil {
			s.logger.ErrorContext(ctx, "failed to generate hmac secret", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return false
		}
	}
	if d.OutboundConfig == nil {
		d.OutboundConfig = []byte("{}")
	}
	if err := s.domainRepo.Create(ctx, d); err != nil {
		if errors.Is(err, domain.ErrExists) {
			http.Error(w, err.Error(), http.StatusConflict)
			return false
		}
		s.logger.ErrorContext(ctx, "failed to create domain", "error", err)
		http.Error(w, "Failed to create domain", http.StatusInternalServerError)
		return false
	}
	return true
}
