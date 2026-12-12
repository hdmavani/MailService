package http

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/cloudflare"
	"github.com/hdmavani/MailService/internal/domain"
)

// cloudflareLookupTimeout bounds read-only calls made while an admin picks a
// domain
const cloudflareLookupTimeout = 40 * time.Second

// savedTokenClient opens a saved token for one request and returns a client
// for it, answering for a token that can't be used
func (s *Server) savedTokenClient(w http.ResponseWriter, r *http.Request, id string) (*cloudflare.Client, bool) {
	secret, err := s.cfTokens.Secret(r.Context(), id)
	if !s.savedTokenUsable(w, err) {
		return nil, false
	}
	s.cfTokens.MarkUsed(r.Context(), id)
	return cloudflare.NewClient(cloudflareAPI, secret), true
}

type cloudflareZone struct {
	cloudflare.Zone
	// Already added to MailService
	Added bool `json:"added"`
}

// handleListCloudflareZones lists the domains a saved token can see, so an
// admin can add one without typing it
func (s *Server) handleListCloudflareZones(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	client, ok := s.savedTokenClient(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	allowTime(w, cloudflareLookupTimeout+5*time.Second)
	listCtx, cancel := context.WithTimeout(ctx, cloudflareLookupTimeout)
	defer cancel()

	zones, err := client.ListZones(listCtx)
	if err != nil {
		msg := "Cloudflare didn't list this token's domains: " + err.Error()
		if cloudflare.IsDenied(err) {
			msg += ". The token needs " + cloudflare.PermZoneRead
		}
		http.Error(w, msg, http.StatusBadGateway)
		return
	}
	added, err := s.domainRepo.List(ctx)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	have := map[string]bool{}
	for _, d := range added {
		have[strings.ToLower(d.Name)] = true
	}
	out := make([]cloudflareZone, 0, len(zones))
	for _, z := range zones {
		out = append(out, cloudflareZone{Zone: z, Added: have[strings.ToLower(z.Name)]})
	}
	respondJSON(w, http.StatusOK, out)
}

// handleInspectCloudflareZone shows how a domain's mail is set up in
// Cloudflare today and which Email Worker MailService would use, without
// changing anything
func (s *Server) handleInspectCloudflareZone(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	client, ok := s.savedTokenClient(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	name := domain.NormalizeName(chi.URLParam(r, "zone"))
	if !domain.ValidName(name) {
		http.Error(w, "Enter a domain name like example.com", http.StatusBadRequest)
		return
	}
	allowTime(w, cloudflareLookupTimeout+5*time.Second)
	lookCtx, cancel := context.WithTimeout(ctx, cloudflareLookupTimeout)
	defer cancel()

	setup, err := cloudflare.Inspect(lookCtx, client, name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	respondJSON(w, http.StatusOK, setup)
}

type addCloudflareDomainResponse struct {
	Domain  any                       `json:"domain"`
	Connect connectCloudflareResponse `json:"connect"`
}

// handleAddCloudflareDomain adds a domain picked from a Cloudflare account and
// connects it in one go: it creates the domain with a new signing secret,
// then deploys the chosen Worker (an existing one is updated with that secret
// and MailService's code) and points routing at it. If Cloudflare fails, the
// domain stays added and its Setup guide can finish the job.
func (s *Server) handleAddCloudflareDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		TokenID    string `json:"token_id"`
		Name       string `json:"name"`
		Worker     string `json:"worker"`
		InboundURL string `json:"inbound_url"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	name := domain.NormalizeName(req.Name)
	if !domain.ValidName(name) {
		http.Error(w, "Enter a domain name like example.com", http.StatusBadRequest)
		return
	}
	req.InboundURL = strings.TrimSpace(req.InboundURL)
	if !validInboundURL(req.InboundURL) {
		http.Error(w, "The inbound URL must be https://<your mail host>"+inboundPath, http.StatusBadRequest)
		return
	}
	req.Worker = strings.TrimSpace(req.Worker)
	if req.Worker == "" {
		req.Worker = cloudflare.SharedWorker
	}
	client, ok := s.savedTokenClient(w, r, req.TokenID)
	if !ok {
		return
	}

	d := &domain.Domain{Name: name}
	if !s.addDomain(w, r, d) {
		return
	}
	s.logger.AuditAdmin(ctx, "domain.create", actor.ID, d.ID)

	allowTime(w, connectCloudflareTimeout+10*time.Second)
	runCtx, cancel := context.WithTimeout(ctx, connectCloudflareTimeout)
	defer cancel()
	steps, connected := cloudflare.Connect(runCtx, client, cloudflare.Setup{
		Domain:     d.Name,
		HMACSecret: d.HMACSecret,
		InboundURL: req.InboundURL,
		Worker:     req.Worker,
	})
	action := "domain.cloudflare_connect"
	if !connected {
		action += "_failed"
	}
	s.logger.AuditAdmin(ctx, action, actor.ID, d.ID)

	respondJSON(w, http.StatusCreated, addCloudflareDomainResponse{
		Domain:  viewDomain(*d, true),
		Connect: connectCloudflareResponse{OK: connected, Worker: req.Worker, Steps: steps},
	})
}
