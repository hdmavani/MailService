package cloudflare

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeCloudflare answers the few endpoints Connect uses and records what it was sent
type fakeCloudflare struct {
	t *testing.T

	mu             sync.Mutex
	zones          []map[string]any
	routingEnabled bool
	enableStatus   string // what enabling reports; "" means "ready"
	catchAll       map[string]any
	rules          []map[string]any
	denyWorkers    bool
	// Worker scripts in the account and their binding names
	scripts map[string][]string

	calls        []string
	workerMeta   map[string]any
	uploadedTo   string
	workerScript string
	catchAllPut  map[string]any
}

func (f *fakeCloudflare) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer test-token" {
			writeEnvelope(w, http.StatusUnauthorized, nil, 9109, "Invalid access token")
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/client/v4")
		f.calls = append(f.calls, r.Method+" "+path)

		switch {
		case r.Method == http.MethodGet && path == "/zones":
			var out []map[string]any
			for _, z := range f.zones {
				if name := r.URL.Query().Get("name"); name == "" || z["name"] == name {
					out = append(out, z)
				}
			}
			writeEnvelope(w, http.StatusOK, out, 0, "")

		case r.Method == http.MethodGet && path == "/accounts/acc1/workers/scripts":
			var out []map[string]any
			for name := range f.scripts {
				out = append(out, map[string]any{"id": name})
			}
			writeEnvelope(w, http.StatusOK, out, 0, "")

		case r.Method == http.MethodGet && strings.HasPrefix(path, "/accounts/acc1/workers/scripts/") && strings.HasSuffix(path, "/settings"):
			name := strings.TrimSuffix(strings.TrimPrefix(path, "/accounts/acc1/workers/scripts/"), "/settings")
			names, ok := f.scripts[name]
			if !ok {
				writeEnvelope(w, http.StatusNotFound, nil, 10007, "This Worker does not exist")
				return
			}
			var bindings []map[string]any
			for _, n := range names {
				bindings = append(bindings, map[string]any{"name": n, "type": "secret_text"})
			}
			writeEnvelope(w, http.StatusOK, map[string]any{"bindings": bindings}, 0, "")

		case r.Method == http.MethodPut && strings.HasPrefix(path, "/accounts/acc1/workers/scripts/"):
			if f.denyWorkers {
				writeEnvelope(w, http.StatusForbidden, nil, 10000, "Authentication error")
				return
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				f.t.Errorf("worker upload is not multipart: %v", err)
			}
			if err := json.Unmarshal([]byte(r.FormValue("metadata")), &f.workerMeta); err != nil {
				f.t.Errorf("metadata: %v", err)
			}
			file, header, err := r.FormFile("index.js")
			if err != nil {
				f.t.Fatalf("index.js part: %v", err)
			}
			if ct := header.Header.Get("Content-Type"); ct != "application/javascript+module" {
				f.t.Errorf("index.js content type = %q", ct)
			}
			b, _ := io.ReadAll(file)
			f.workerScript = string(b)
			name := strings.TrimPrefix(path, "/accounts/acc1/workers/scripts/")
			if f.scripts == nil {
				f.scripts = map[string][]string{}
			}
			f.scripts[name] = []string{"HMAC_KEY", "INBOUND_API"}
			f.uploadedTo = name
			writeEnvelope(w, http.StatusOK, map[string]any{"id": name}, 0, "")

		case r.Method == http.MethodGet && path == "/zones/zone1/email/routing":
			writeEnvelope(w, http.StatusOK, map[string]any{"enabled": f.routingEnabled, "status": "ready"}, 0, "")

		case r.Method == http.MethodPost && path == "/zones/zone1/email/routing/dns":
			status := f.enableStatus
			if status == "" {
				status = "ready"
				f.routingEnabled = true
			}
			writeEnvelope(w, http.StatusOK, map[string]any{"enabled": f.routingEnabled, "status": status}, 0, "")

		case r.Method == http.MethodGet && path == "/zones/zone1/email/routing/rules/catch_all":
			writeEnvelope(w, http.StatusOK, f.catchAll, 0, "")

		case r.Method == http.MethodPut && path == "/zones/zone1/email/routing/rules/catch_all":
			json.NewDecoder(r.Body).Decode(&f.catchAllPut)
			f.catchAll = f.catchAllPut
			writeEnvelope(w, http.StatusOK, f.catchAll, 0, "")

		case r.Method == http.MethodGet && path == "/zones/zone1/email/routing/rules":
			if r.URL.Query().Get("page") != "1" {
				writeEnvelope(w, http.StatusOK, []any{}, 0, "")
				return
			}
			writeEnvelope(w, http.StatusOK, f.rules, 0, "")

		case r.Method == http.MethodPut && strings.HasPrefix(path, "/zones/zone1/email/routing/rules/"):
			id := strings.TrimPrefix(path, "/zones/zone1/email/routing/rules/")
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			for i, rule := range f.rules {
				if rule["id"] == id {
					body["id"] = id
					f.rules[i] = body
					writeEnvelope(w, http.StatusOK, body, 0, "")
					return
				}
			}
			writeEnvelope(w, http.StatusNotFound, nil, 2020, "Rule not found")

		default:
			writeEnvelope(w, http.StatusNotFound, nil, 7003, "No route for that URI")
		}
	})
}

func writeEnvelope(w http.ResponseWriter, status int, result any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	env := map[string]any{"success": status < 300, "result": result, "errors": []any{}}
	if code != 0 {
		env["errors"] = []map[string]any{{"code": code, "message": msg}}
	}
	json.NewEncoder(w).Encode(env)
}

func newFake(t *testing.T) (*fakeCloudflare, *Client) {
	f := &fakeCloudflare{
		t:     t,
		zones: []map[string]any{{"id": "zone1", "name": "example.com", "status": "active", "account": map[string]any{"id": "acc1"}}},
		catchAll: map[string]any{
			"enabled": true,
			"actions": []map[string]any{{"type": "forward", "value": []string{"me@elsewhere.test"}}},
		},
		rules: []map[string]any{
			rule("r1", "sales@example.com", true, map[string]any{"type": "forward", "value": []string{"boss@elsewhere.test"}}),
			rule("r2", "old@example.com", false, map[string]any{"type": "forward", "value": []string{"x@elsewhere.test"}}),
			rule("r3", "ops@example.com", true, map[string]any{"type": "worker", "value": []string{"mailservice-inbound"}}),
			rule("r4", "void@example.com", true, map[string]any{"type": "drop"}),
		},
	}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return f, NewClient(srv.URL+"/client/v4", "test-token")
}

func rule(id, addr string, enabled bool, action map[string]any) map[string]any {
	return map[string]any{
		"id": id, "name": addr, "enabled": enabled, "priority": 0,
		"matchers": []map[string]any{{"type": "literal", "field": "to", "value": addr}},
		"actions":  []map[string]any{action},
	}
}

// ruleAction returns the first action of the rule with id, as JSON
func (f *fakeCloudflare) ruleAction(id string) string {
	for _, r := range f.rules {
		if r["id"] == id {
			b, _ := json.Marshal(r["actions"])
			return string(b)
		}
	}
	return ""
}

var setup = Setup{Domain: "example.com", HMACSecret: "s3cret", InboundURL: "https://mail.example.com/api/inbound/email"}

func TestConnectSetsUpEverything(t *testing.T) {
	f, c := newFake(t)
	steps, ok := Connect(context.Background(), c, setup)
	if !ok || len(steps) != 5 {
		t.Fatalf("ok=%v steps=%+v", ok, steps)
	}

	// The Worker goes up as a module with both secrets
	if f.workerScript != WorkerScript {
		t.Error("uploaded script differs from the embedded Worker")
	}
	if f.workerMeta["main_module"] != "index.js" || f.workerMeta["compatibility_date"] != CompatibilityDate {
		t.Errorf("metadata = %v", f.workerMeta)
	}
	secrets := map[string]string{}
	for _, b := range f.workerMeta["bindings"].([]any) {
		m := b.(map[string]any)
		if m["type"] != "secret_text" {
			t.Errorf("binding %v is not a secret", m)
		}
		secrets[m["name"].(string)] = m["text"].(string)
	}
	if secrets["HMAC_KEY_EXAMPLE_COM"] != "s3cret" || secrets["INBOUND_API"] != setup.InboundURL || len(secrets) != 2 {
		t.Errorf("secrets = %v", secrets)
	}
	// Other domains' secrets in the shared Worker are kept
	if keep, _ := json.Marshal(f.workerMeta["keep_bindings"]); string(keep) != `["secret_text"]` {
		t.Errorf("keep_bindings = %s", keep)
	}
	if f.uploadedTo != SharedWorker {
		t.Errorf("deployed to %q, want the shared Worker", f.uploadedTo)
	}

	if !f.routingEnabled {
		t.Error("Email Routing was not enabled")
	}

	// The catch-all now hands every message to the Worker
	actions, _ := json.Marshal(f.catchAllPut["actions"])
	if string(actions) != `[{"type":"worker","value":["mailservice-inbound"]}]` || f.catchAllPut["enabled"] != true {
		t.Errorf("catch-all = %v", f.catchAllPut)
	}
	if !strings.Contains(steps[3].Detail, "me@elsewhere.test") {
		t.Errorf("replaced rule not reported: %q", steps[3].Detail)
	}

	// Enabled address rules now hand mail to the Worker too; a disabled one is
	// left alone, and so is one that already sends to the Worker
	toWorker := `[{"type":"worker","value":["mailservice-inbound"]}]`
	for _, id := range []string{"r1", "r3", "r4"} {
		if got := f.ruleAction(id); got != toWorker {
			t.Errorf("rule %s actions = %s", id, got)
		}
	}
	if got := f.ruleAction("r2"); strings.Contains(got, "worker") {
		t.Errorf("disabled rule was changed: %s", got)
	}
	for _, want := range []string{"sales@example.com (used to forward to boss@elsewhere.test)", "void@example.com (used to drop mail)", "old@example.com"} {
		if !strings.Contains(steps[4].Detail, want) {
			t.Errorf("rules step %q doesn't mention %q", steps[4].Detail, want)
		}
	}
	for _, call := range f.calls {
		if call == "PUT /zones/zone1/email/routing/rules/r3" || call == "PUT /zones/zone1/email/routing/rules/r2" {
			t.Errorf("rewrote a rule it should have left: %s", call)
		}
	}
}

func TestConnectIsSafeToRepeat(t *testing.T) {
	f, c := newFake(t)
	if _, ok := Connect(context.Background(), c, setup); !ok {
		t.Fatal("first run failed")
	}
	f.calls = nil
	steps, ok := Connect(context.Background(), c, setup)
	if !ok {
		t.Fatalf("second run failed: %+v", steps)
	}
	for _, call := range f.calls {
		if strings.HasSuffix(call, "/email/routing/dns") || strings.HasPrefix(call, "PUT /zones/zone1/email/routing/rules/") {
			t.Errorf("second run repeated %s", call)
		}
	}
}

func TestConnectStopsAtFirstFailure(t *testing.T) {
	t.Run("zone not visible", func(t *testing.T) {
		f, c := newFake(t)
		f.zones = nil
		steps, ok := Connect(context.Background(), c, setup)
		if ok || len(steps) != 1 || steps[0].OK || !strings.Contains(steps[0].Detail, "isn't in a Cloudflare account") {
			t.Fatalf("ok=%v steps=%+v", ok, steps)
		}
	})

	t.Run("token lacks Workers permission", func(t *testing.T) {
		f, c := newFake(t)
		f.denyWorkers = true
		steps, ok := Connect(context.Background(), c, setup)
		if ok || len(steps) != 2 || !strings.Contains(steps[1].Detail, PermWorkers) {
			t.Fatalf("ok=%v steps=%+v", ok, steps)
		}
		if f.routingEnabled || f.catchAllPut != nil {
			t.Error("kept going after a failed step")
		}
	})

	t.Run("routing misconfigured", func(t *testing.T) {
		f, c := newFake(t)
		f.enableStatus = "misconfigured"
		steps, ok := Connect(context.Background(), c, setup)
		if ok || len(steps) != 3 || !strings.Contains(steps[2].Detail, "misconfigured") || f.catchAllPut != nil {
			t.Fatalf("ok=%v steps=%+v", ok, steps)
		}
	})

	t.Run("wrong token", func(t *testing.T) {
		_, c := newFake(t)
		c.token = "nope"
		steps, ok := Connect(context.Background(), c, setup)
		if ok || !strings.Contains(steps[0].Detail, PermZoneRead) {
			t.Fatalf("ok=%v steps=%+v", ok, steps)
		}
	})
}

func TestSecretName(t *testing.T) {
	for domain, want := range map[string]string{
		"example.com":         "HMAC_KEY_EXAMPLE_COM",
		"mail.Example-co.com": "HMAC_KEY_MAIL_EXAMPLE__CO_COM",
		"a-b.com":             "HMAC_KEY_A__B_COM",
		"a.b.com":             "HMAC_KEY_A_B_COM",
	} {
		if got := SecretName(domain); got != want {
			t.Errorf("SecretName(%q) = %q, want %q", domain, got, want)
		}
	}
	if LegacyWorkerName("mail.Example.com") != "mailservice-inbound-mail-example-com" {
		t.Error("legacy name changed")
	}
}

// Adding a second domain keeps the first domain's secret in the shared Worker
// and points out an older per-domain Worker
func TestConnectSharesOneWorker(t *testing.T) {
	f, c := newFake(t)
	f.scripts = map[string][]string{"mailservice-inbound-example-com": {"HMAC_KEY", "INBOUND_API"}}
	steps, ok := Connect(context.Background(), c, setup)
	if !ok {
		t.Fatalf("steps = %+v", steps)
	}
	if f.uploadedTo != SharedWorker {
		t.Fatalf("deployed to %q", f.uploadedTo)
	}
	if !strings.Contains(steps[4].Detail, "old Worker mailservice-inbound-example-com") {
		t.Errorf("old Worker not mentioned: %q", steps[4].Detail)
	}
}

// The embedded copy must be the Worker the repository ships
func TestEmbeddedWorkerMatchesRepository(t *testing.T) {
	want, err := os.ReadFile("../../../worker/index.js")
	if err != nil {
		t.Skipf("worker/index.js not found: %v", err)
	}
	if string(want) != WorkerScript {
		t.Fatal("backend/internal/cloudflare/worker.js differs from worker/index.js; copy it over")
	}
}

func TestInspectReadsRoutingAndWorkers(t *testing.T) {
	f, c := newFake(t)
	// An earlier MailService Worker under another name handles ops@, and an
	// unrelated Worker exists too
	f.scripts = map[string][]string{"old-mail": {"HMAC_KEY", "INBOUND_API"}, "unrelated": {"API_KEY"}}
	f.rules = append(f.rules, rule("r5", "help@example.com", true, map[string]any{"type": "worker", "value": []string{"old-mail"}}))
	f.calls = nil

	setup, err := Inspect(context.Background(), c, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(setup.CatchAll, "me@elsewhere.test") || setup.Rules != 4 || setup.RulesWorker != 2 {
		t.Errorf("setup = %+v", setup)
	}
	byName := map[string]WorkerInfo{}
	for _, w := range setup.Workers {
		byName[w.Name] = w
	}
	if w := byName["old-mail"]; !w.MailService || !w.Exists || len(w.Routes) != 1 || w.Routes[0] != "help@example.com" {
		t.Errorf("old-mail = %+v", w)
	}
	if w, ok := byName[SharedWorker]; !ok || w.Exists {
		t.Errorf("shared worker = %+v (present %v)", w, ok)
	}
	if _, ok := byName["unrelated"]; ok {
		t.Error("lists a Worker the domain doesn't route to")
	}
	if setup.Suggested != SharedWorker {
		t.Errorf("suggested %q, want the shared Worker", setup.Suggested)
	}
	// Read-only
	for _, call := range f.calls {
		if !strings.HasPrefix(call, "GET ") {
			t.Errorf("Inspect changed something: %s", call)
		}
	}
}

func TestConnectReusesChosenWorker(t *testing.T) {
	f, c := newFake(t)
	f.scripts = map[string][]string{"old-mail": {"HMAC_KEY", "INBOUND_API"}}
	s := setup
	s.Worker = "old-mail"
	steps, ok := Connect(context.Background(), c, s)
	if !ok {
		t.Fatalf("steps = %+v", steps)
	}
	if f.uploadedTo != "old-mail" {
		t.Fatalf("uploaded to %q", f.uploadedTo)
	}
	actions, _ := json.Marshal(f.catchAllPut["actions"])
	if string(actions) != `[{"type":"worker","value":["old-mail"]}]` {
		t.Errorf("catch-all = %s", actions)
	}

	s.Worker = "Bad Name!"
	if _, ok := Connect(context.Background(), c, s); ok {
		t.Error("accepted an invalid Worker name")
	}
}
