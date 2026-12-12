package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/user"
)

// fakeCloudflareAPI accepts every setup call and keeps the secrets the Worker
// was deployed with
func fakeCloudflareAPI(t *testing.T) (secrets map[string]string, tokens *[]string) {
	t.Helper()
	var mu sync.Mutex
	secrets = map[string]string{}
	tokens = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		*tokens = append(*tokens, tok)
		if tok == "bad-token" {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 9109, "message": "Invalid access token"}}})
			return
		}
		var result any = map[string]any{}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			if name := r.URL.Query().Get("name"); name != "" {
				result = []map[string]any{{"id": "z1", "name": name, "status": "active", "account": map[string]string{"id": "a1"}}}
			} else {
				result = []map[string]any{
					{"id": "z1", "name": "example.com", "status": "active", "account": map[string]string{"id": "a1", "name": "Main"}},
					{"id": "z2", "name": "fresh.test", "status": "active", "account": map[string]string{"id": "a1", "name": "Main"}},
				}
			}
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/accounts/a1/workers/scripts/"):
			r.ParseMultipartForm(1 << 20)
			var meta struct {
				Bindings []struct{ Name, Text string }
			}
			json.Unmarshal([]byte(r.FormValue("metadata")), &meta)
			for _, b := range meta.Bindings {
				secrets[b.Name] = b.Text
			}
		case strings.HasSuffix(r.URL.Path, "/email/routing"), strings.HasSuffix(r.URL.Path, "/email/routing/dns"):
			result = map[string]any{"enabled": true, "status": "ready"}
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/email/routing/rules"):
			result = []any{}
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "result": result})
	}))
	t.Cleanup(srv.Close)

	old := cloudflareAPI
	cloudflareAPI = srv.URL
	t.Cleanup(func() { cloudflareAPI = old })
	return secrets, tokens
}

func TestConnectCloudflare(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	alice, _ := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "example.com")
	secrets, tokens := fakeCloudflareAPI(t)

	path := "/api/domains/" + d.ID + "/cloudflare"
	body := map[string]string{"api_token": "cf-token", "inbound_url": "https://mail.example.com/api/inbound/email"}

	// Admins only, and never through an agent token
	e.expect(e.do(http.MethodPost, path, alice, body), http.StatusForbidden, nil)
	adminAgent := e.newToken(admin, apitoken.ScopeRead, apitoken.ScopeModify)
	e.expect(e.do(http.MethodPost, path, adminAgent, body), http.StatusForbidden, nil)

	// The inbound URL must be this server's https inbound route
	for _, bad := range []string{
		"http://mail.example.com/api/inbound/email",
		"https://mail.example.com/somewhere",
		"https://user:pw@mail.example.com/api/inbound/email",
		"https://mail.example.com/api/inbound/email?x=1",
	} {
		e.expect(e.do(http.MethodPost, path, admin, map[string]string{"api_token": "cf-token", "inbound_url": bad}), http.StatusBadRequest, nil)
	}
	e.expect(e.do(http.MethodPost, path, admin, map[string]string{"api_token": "", "inbound_url": body["inbound_url"]}), http.StatusBadRequest, nil)
	if len(*tokens) != 0 {
		t.Fatal("Cloudflare was called for a refused request")
	}

	var res connectCloudflareResponse
	e.expect(e.do(http.MethodPost, path, admin, body), http.StatusOK, &res)
	if !res.OK || len(res.Steps) != 5 || res.Worker != "mailservice-inbound" {
		t.Fatalf("response = %+v", res)
	}
	if secrets["HMAC_KEY_EXAMPLE_COM"] != d.HMACSecret || secrets["INBOUND_API"] != body["inbound_url"] {
		t.Fatalf("worker secrets = %v", secrets)
	}
	for _, tok := range *tokens {
		if tok != "cf-token" {
			t.Fatalf("Cloudflare got token %q", tok)
		}
	}

	// The token is used, not kept: it appears in no response
	rec := e.do(http.MethodGet, "/api/domains", admin, nil)
	if strings.Contains(rec.Body.String(), "cf-token") {
		t.Fatal("the Cloudflare token was stored")
	}
}

// testSealer encrypts saved Cloudflare tokens in tests
func testSealer(t *testing.T) *cftoken.Sealer {
	t.Helper()
	s, err := cftoken.NewSealer(strings.Repeat("0f", 32))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSavedCloudflareTokens(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	alice, _ := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "example.com")
	_, tokens := fakeCloudflareAPI(t)
	inbound := "https://mail.example.com/api/inbound/email"

	// Admins only, and never through an agent token
	e.expect(e.do(http.MethodGet, "/api/cloudflare/tokens", alice, nil), http.StatusForbidden, nil)
	adminAgent := e.newToken(admin, apitoken.ScopeRead, apitoken.ScopeModify)
	e.expect(e.do(http.MethodPost, "/api/cloudflare/tokens", adminAgent, map[string]string{"api_token": "cf-saved-1234"}), http.StatusForbidden, nil)

	// A token Cloudflare refuses isn't saved
	e.expect(e.do(http.MethodPost, "/api/cloudflare/tokens", admin, map[string]string{"api_token": "bad-token"}), http.StatusBadRequest, nil)

	var saved cftoken.Token
	e.expect(e.do(http.MethodPost, "/api/cloudflare/tokens", admin, map[string]string{"label": "Main", "api_token": "cf-saved-1234"}), http.StatusCreated, &saved)
	if saved.Hint != "…1234" || saved.Label != "Main" {
		t.Fatalf("saved = %+v", saved)
	}

	// Listing never returns the token
	rec := e.do(http.MethodGet, "/api/cloudflare/tokens", admin, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "cf-saved-1234") || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}

	// The saved token is offered for a domain its account holds
	var match struct{ Token *cftoken.Token }
	e.expect(e.do(http.MethodGet, "/api/domains/"+d.ID+"/cloudflare/token", admin, nil), http.StatusOK, &match)
	if match.Token == nil || match.Token.ID != saved.ID {
		t.Fatalf("match = %+v", match.Token)
	}

	// Connecting with it sends the saved token to Cloudflare, not the ID
	*tokens = nil
	var res connectCloudflareResponse
	e.expect(e.do(http.MethodPost, "/api/domains/"+d.ID+"/cloudflare", admin, map[string]string{"token_id": saved.ID, "inbound_url": inbound}), http.StatusOK, &res)
	if !res.OK || len(*tokens) == 0 {
		t.Fatalf("res = %+v", res)
	}
	for _, tok := range *tokens {
		if tok != "cf-saved-1234" {
			t.Fatalf("Cloudflare got %q", tok)
		}
	}
	if strings.Contains(e.do(http.MethodGet, "/api/cloudflare/tokens", admin, nil).Body.String(), "last_used_at") == false {
		t.Error("use not recorded")
	}

	// Not both at once, and an unknown ID is refused
	e.expect(e.do(http.MethodPost, "/api/domains/"+d.ID+"/cloudflare", admin, map[string]string{"token_id": saved.ID, "api_token": "x-token", "inbound_url": inbound}), http.StatusBadRequest, nil)
	e.expect(e.do(http.MethodPost, "/api/domains/"+d.ID+"/cloudflare", admin, map[string]string{"token_id": "nope", "inbound_url": inbound}), http.StatusNotFound, nil)

	// A pasted token can be saved as part of a run
	res = connectCloudflareResponse{}
	e.expect(e.do(http.MethodPost, "/api/domains/"+d.ID+"/cloudflare", admin, map[string]any{"api_token": "cf-pasted-9999", "save": true, "label": "Second", "inbound_url": inbound}), http.StatusOK, &res)
	if res.Saved == nil || res.Saved.Hint != "…9999" {
		t.Fatalf("not saved: %+v", res)
	}

	// Deleting forgets it
	e.expect(e.do(http.MethodDelete, "/api/cloudflare/tokens/"+saved.ID, admin, nil), http.StatusNoContent, nil)
	e.expect(e.do(http.MethodPost, "/api/domains/"+d.ID+"/cloudflare", admin, map[string]string{"token_id": saved.ID, "inbound_url": inbound}), http.StatusNotFound, nil)
}

func TestAddDomainFromCloudflare(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	alice, _ := e.account("alice", user.RoleUser)
	e.addDomain(admin, "example.com")
	secrets, _ := fakeCloudflareAPI(t)
	inbound := "https://mail.example.com/api/inbound/email"

	var saved cftoken.Token
	e.expect(e.do(http.MethodPost, "/api/cloudflare/tokens", admin, map[string]string{"label": "Main", "api_token": "cf-main-0001"}), http.StatusCreated, &saved)
	base := "/api/cloudflare/tokens/" + saved.ID

	// Admins only
	e.expect(e.do(http.MethodGet, base+"/zones", alice, nil), http.StatusForbidden, nil)

	// The account's domains, marked when already added here
	var zones []struct {
		Name        string `json:"name"`
		AccountName string `json:"account_name"`
		Added       bool   `json:"added"`
	}
	e.expect(e.do(http.MethodGet, base+"/zones", admin, nil), http.StatusOK, &zones)
	if len(zones) != 2 || zones[0].Name != "example.com" || !zones[0].Added || zones[1].Added || zones[1].AccountName != "Main" {
		t.Fatalf("zones = %+v", zones)
	}

	// What's set up there today, read only
	var setup struct {
		Zone      string
		Suggested string
		Workers   []struct{ Name string }
	}
	e.expect(e.do(http.MethodGet, base+"/zones/fresh.test/email", admin, nil), http.StatusOK, &setup)
	if setup.Zone != "fresh.test" || setup.Suggested != "mailservice-inbound" {
		t.Fatalf("setup = %+v", setup)
	}

	// Add it and connect it in one go, to a Worker the admin picked
	var res addCloudflareDomainResponse
	e.expect(e.do(http.MethodPost, "/api/domains/cloudflare", admin, map[string]string{
		"token_id": saved.ID, "name": "fresh.test", "worker": "existing-mail", "inbound_url": inbound,
	}), http.StatusCreated, &res)
	if !res.Connect.OK || res.Connect.Worker != "existing-mail" {
		t.Fatalf("connect = %+v", res.Connect)
	}
	// The Worker got the new domain's secret
	var domains []struct {
		Name       string `json:"name"`
		HMACSecret string `json:"hmac_secret"`
	}
	e.expect(e.do(http.MethodGet, "/api/domains", admin, nil), http.StatusOK, &domains)
	found := false
	for _, d := range domains {
		if d.Name == "fresh.test" {
			found = true
			if d.HMACSecret == "" || secrets["HMAC_KEY_FRESH_TEST"] != d.HMACSecret {
				t.Errorf("worker secret doesn't match the new domain's")
			}
		}
	}
	if !found {
		t.Fatal("domain not added")
	}

	// Adding it again is refused; so is a bad inbound URL or unknown token
	e.expect(e.do(http.MethodPost, "/api/domains/cloudflare", admin, map[string]string{"token_id": saved.ID, "name": "fresh.test", "inbound_url": inbound}), http.StatusConflict, nil)
	e.expect(e.do(http.MethodPost, "/api/domains/cloudflare", admin, map[string]string{"token_id": saved.ID, "name": "new.test", "inbound_url": "http://x/api/inbound/email"}), http.StatusBadRequest, nil)
	e.expect(e.do(http.MethodPost, "/api/domains/cloudflare", admin, map[string]string{"token_id": "nope", "name": "new.test", "inbound_url": inbound}), http.StatusNotFound, nil)
}
