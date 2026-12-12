package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/cloudflare"
)

// cloudflareAPI is where setup calls go; tests point it at a fake
var cloudflareAPI = cloudflare.DefaultBaseURL

// inboundPath is the route the Worker posts mail to
const inboundPath = "/api/inbound/email"

// connectCloudflareTimeout bounds one setup run: four Cloudflare calls, each
// with its own shorter timeout
const connectCloudflareTimeout = 80 * time.Second

type connectCloudflareRequest struct {
	// A pasted Cloudflare API token. Never logged; kept only when Save is set
	// and a token key is configured. Exactly one of APIToken and TokenID.
	APIToken string `json:"api_token"`
	// A saved token to use instead
	TokenID string `json:"token_id"`
	// Save the pasted token, encrypted, for other domains, under Label
	Save  bool   `json:"save"`
	Label string `json:"label"`
	// Where the Worker posts mail: this server's public origin + /api/inbound/email
	InboundURL string `json:"inbound_url"`
}

type connectCloudflareResponse struct {
	OK     bool              `json:"ok"`
	Worker string            `json:"worker"`
	Steps  []cloudflare.Step `json:"steps"`
	// The token saved by this run, when one was
	Saved *cftoken.Token `json:"saved,omitempty"`
	// Why a requested save didn't happen
	SaveError string `json:"save_error,omitempty"`
}

// validAPIToken reports whether s looks like a Cloudflare API token
func validAPIToken(s string) bool {
	return s != "" && len(s) <= 256 && !strings.ContainsAny(s, " \t\r\n")
}

// tokenLabel is the label a saved token gets when none is given
func tokenLabel(label, fallback string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		label = fallback
	}
	if len(label) > 80 {
		label = label[:80]
	}
	return label
}

// validInboundURL reports whether s is an https URL of this server's inbound
// route, with nothing else that a Worker would mishandle
func validInboundURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.Hostname() != "" &&
		u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == inboundPath
}

// handleConnectCloudflare sets up a domain's inbound path in Cloudflare with
// a token the admin pastes once: it deploys the Email Worker with the
// domain's secret, turns on Email Routing and sends the catch-all to the
// Worker. Cloudflare failures come back as a failed step with 200, so the
// dashboard can show how far it got.
func (s *Server) handleConnectCloudflare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	d, ok := s.domainFromURL(w, r)
	if !ok {
		return
	}

	var req connectCloudflareRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.APIToken = strings.TrimSpace(req.APIToken)
	token := req.APIToken
	switch {
	case req.TokenID != "" && req.APIToken != "":
		http.Error(w, "Use a saved token or paste one, not both", http.StatusBadRequest)
		return
	case req.TokenID != "":
		secret, err := s.cfTokens.Secret(ctx, req.TokenID)
		if !s.savedTokenUsable(w, err) {
			return
		}
		token = secret
	case !validAPIToken(req.APIToken):
		http.Error(w, "Paste a Cloudflare API token", http.StatusBadRequest)
		return
	}
	if req.Save && req.TokenID == "" && !s.cfTokens.Enabled() {
		http.Error(w, cftoken.ErrDisabled.Error(), http.StatusConflict)
		return
	}
	req.InboundURL = strings.TrimSpace(req.InboundURL)
	if !validInboundURL(req.InboundURL) {
		http.Error(w, "The inbound URL must be https://<your mail host>"+inboundPath, http.StatusBadRequest)
		return
	}
	worker := cloudflare.SharedWorker

	allowTime(w, connectCloudflareTimeout+10*time.Second)
	runCtx, cancel := context.WithTimeout(ctx, connectCloudflareTimeout)
	defer cancel()

	steps, ok := cloudflare.Connect(runCtx, cloudflare.NewClient(cloudflareAPI, token), cloudflare.Setup{
		Domain:     d.Name,
		HMACSecret: d.HMACSecret,
		InboundURL: req.InboundURL,
	})

	action := "domain.cloudflare_connect"
	if !ok {
		action += "_failed"
	}
	s.logger.AuditAdmin(ctx, action, actor.ID, d.ID)

	res := connectCloudflareResponse{OK: ok, Worker: worker, Steps: steps}
	if req.TokenID != "" {
		s.cfTokens.MarkUsed(ctx, req.TokenID)
	}
	// Keep a pasted token only once Cloudflare accepted it (the zone step ran)
	if req.Save && req.TokenID == "" && len(steps) > 0 && steps[0].OK {
		saved, err := s.cfTokens.Create(ctx, tokenLabel(req.Label, "Cloudflare ("+d.Name+")"), req.APIToken, actor.ID)
		if err != nil {
			res.SaveError = err.Error()
		} else {
			res.Saved = saved
			s.logger.AuditAdmin(ctx, "cloudflare_token.create", actor.ID, saved.ID)
		}
	}
	respondJSON(w, http.StatusOK, res)
}

// savedTokenUsable answers for a saved token that can't be used, and reports
// whether it can
func (s *Server) savedTokenUsable(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, cftoken.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, cftoken.ErrDisabled), errors.Is(err, cftoken.ErrCannotOpen):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
	return false
}

type cloudflareTokensResponse struct {
	// Whether tokens can be saved (cloudflare.token_key is set)
	Enabled bool            `json:"enabled"`
	Tokens  []cftoken.Token `json:"tokens"`
}

// handleListCloudflareTokens lists saved tokens, never the tokens themselves
func (s *Server) handleListCloudflareTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.cfTokens.List(r.Context())
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, cloudflareTokensResponse{Enabled: s.cfTokens.Enabled(), Tokens: tokens})
}

// handleSaveCloudflareToken checks a token with Cloudflare and saves it
func (s *Server) handleSaveCloudflareToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Label    string `json:"label"`
		APIToken string `json:"api_token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !s.cfTokens.Enabled() {
		http.Error(w, cftoken.ErrDisabled.Error(), http.StatusConflict)
		return
	}
	req.APIToken = strings.TrimSpace(req.APIToken)
	if !validAPIToken(req.APIToken) {
		http.Error(w, "Paste a Cloudflare API token", http.StatusBadRequest)
		return
	}
	checkCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if err := cloudflare.NewClient(cloudflareAPI, req.APIToken).CheckToken(checkCtx); err != nil {
		msg := "Cloudflare didn't accept this token: " + err.Error()
		if cloudflare.IsDenied(err) {
			msg += ". It needs at least " + cloudflare.PermZoneRead + " for the domains it should set up"
		}
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	saved, err := s.cfTokens.Create(ctx, tokenLabel(req.Label, "Cloudflare token"), req.APIToken, actor.ID)
	if errors.Is(err, cftoken.ErrLimit) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(ctx, "cloudflare_token.create", actor.ID, saved.ID)
	respondJSON(w, http.StatusCreated, saved)
}

// handleDeleteCloudflareToken forgets a saved token. It stays valid in
// Cloudflare until it is deleted there too.
func (s *Server) handleDeleteCloudflareToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if err := s.cfTokens.Delete(ctx, id); err != nil {
		if errors.Is(err, cftoken.ErrNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(ctx, "cloudflare_token.delete", actor.ID, id)
	w.WriteHeader(http.StatusNoContent)
}

// handleMatchCloudflareToken finds a saved token whose Cloudflare account
// holds the domain, so the dashboard can offer to connect with it
func (s *Server) handleMatchCloudflareToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, ok := s.domainFromURL(w, r)
	if !ok {
		return
	}
	tokens, err := s.cfTokens.List(ctx)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	allowTime(w, 45*time.Second)
	findCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	var match *cftoken.Token
	for i := range tokens {
		secret, err := s.cfTokens.Secret(findCtx, tokens[i].ID)
		if err != nil {
			continue
		}
		zone, err := cloudflare.NewClient(cloudflareAPI, secret).FindZone(findCtx, d.Name)
		if err == nil && zone != nil {
			match = &tokens[i]
			break
		}
	}
	respondJSON(w, http.StatusOK, map[string]any{"token": match})
}
