package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const testToken = "mvat_test"

// fakeMail is enough of MailService's API for the router
type fakeMail struct {
	mu       sync.Mutex
	tags     map[string]string // id -> name
	assigned map[string][]string
	listed   []Listed
	missing  map[string]bool
}

func newFakeMail() *fakeMail {
	return &fakeMail{tags: map[string]string{"t1": "Legal"}, assigned: map[string][]string{}, missing: map[string]bool{}}
}

func (f *fakeMail) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		http.Error(w, "Invalid token", 401)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case r.Method == "GET" && p == "/api/emails":
		json.NewEncoder(w).Encode(map[string]any{"emails": f.listed})
	case r.Method == "GET" && strings.HasSuffix(p, "/content"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/api/emails/"), "/content")
		if f.missing[id] {
			http.Error(w, "Email not found", 404)
			return
		}
		json.NewEncoder(w).Encode(Content{MessageID: "<" + id + "@example.org>", From: "Billing <billing@vendor.example>", To: "ap@example.com",
			Subject: "Invoice 1042", Text: "Please pay USD 1,200.00 by 2027-01-15.",
			Attachments: []Attachment{{Index: 0, Filename: "invoice.pdf", ContentType: "application/pdf", SizeBytes: 1000}}})
	case r.Method == "GET" && p == "/api/tags":
		list := []map[string]string{}
		for id, n := range f.tags {
			list = append(list, map[string]string{"id": id, "name": n})
		}
		json.NewEncoder(w).Encode(list)
	case r.Method == "POST" && p == "/api/tags":
		var req struct{ Name, Color string }
		json.NewDecoder(r.Body).Decode(&req)
		id := "t" + strconv.Itoa(len(f.tags)+1)
		f.tags[id] = req.Name
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(map[string]string{"id": id, "name": req.Name})
	case r.Method == "POST" && strings.Contains(p, "/tags/"):
		parts := strings.Split(strings.TrimPrefix(p, "/api/emails/"), "/tags/")
		f.assigned[parts[0]] = append(f.assigned[parts[0]], f.tags[parts[1]])
	default:
		http.Error(w, "not found", 404)
	}
}

type fakeClassifier struct {
	mu    sync.Mutex
	calls int
	res   Result
}

func (f *fakeClassifier) Classify(_ context.Context, _ string, c *Content) (*Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	r := f.res
	return &r, nil
}

// fakeAgent records signed handoffs; fail makes it answer 500
type fakeAgent struct {
	mu     sync.Mutex
	got    []Event
	fail   int
	secret string
	bad    int
}

func (a *fakeAgent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if !Verify(a.secret, r.Header.Get("X-Router-Timestamp"), r.Header.Get("X-Router-Signature"), body, time.Now()) {
		a.bad++
		http.Error(w, "bad signature", 401)
		return
	}
	if a.fail > 0 {
		a.fail--
		http.Error(w, "busy", 500)
		return
	}
	var ev Event
	json.Unmarshal(body, &ev)
	a.got = append(a.got, ev)
}

type harness struct {
	cfg    *Config
	mail   *fakeMail
	agent  *fakeAgent
	class  *fakeClassifier
	router *Router
	clock  time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{mail: newFakeMail(), agent: &fakeAgent{secret: "finance-signing-key-123"}, class: &fakeClassifier{}, clock: time.Now()}
	ms := httptest.NewServer(h.mail)
	t.Cleanup(ms.Close)
	as := httptest.NewServer(h.agent)
	t.Cleanup(as.Close)

	dir := t.TempDir()
	yml := `
mailservice:
  url: ` + ms.URL + `
listen: 127.0.0.1:0
poll_interval: 1m
state_file: ` + filepath.Join(dir, "state.json") + `
topics:
  - name: finance
    description: Invoices, receipts and payments
    details: [vendor, amount, due_date]
    tag_color: green
    agent:
      url: ` + as.URL + `/handoff
      secret_env: FIN_SECRET
  - name: legal
    description: Contracts and legal notices
    tag: "-"
`
	path := filepath.Join(dir, "router.yaml")
	os.WriteFile(path, []byte(yml), 0o600)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	h.cfg = cfg
	env := map[string]string{"MAILSERVICE_TOKEN": testToken, "MAILSERVICE_WEBHOOK_SECRET": "whsec_abc", "FIN_SECRET": h.agent.secret}
	sec, err := cfg.LoadSecrets(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	st, err := LoadState(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h.router = NewRouter(cfg, NewMailService(cfg.MailService.URL, sec.Token), h.class, NewHandoff(cfg.MailService.URL, sec.AgentSecrets), st, log)
	h.router.now = func() time.Time { return h.clock }
	return h
}

func TestRoutesFinanceMailToItsAgent(t *testing.T) {
	h := newHarness(t)
	h.class.res = Result{Topic: "finance", Confidence: 0.9, Summary: "Invoice from Vendor", Details: map[string]string{"amount": "USD 1,200.00"}}

	if err := h.router.Enqueue("e1", "ap@example.com", "inbox"); err != nil {
		t.Fatal(err)
	}
	h.router.RunDue(context.Background())

	if len(h.agent.got) != 1 {
		t.Fatalf("agent got %d handoffs, want 1", len(h.agent.got))
	}
	ev := h.agent.got[0]
	if ev.Topic != "finance" || ev.ID != "e1" || ev.Details["amount"] != "USD 1,200.00" || ev.Email.Subject != "Invoice 1042" ||
		!strings.HasSuffix(ev.Email.ContentURL, "/api/emails/e1/content") || len(ev.Email.Attachments) != 1 {
		t.Fatalf("handoff = %+v", ev)
	}
	if got := h.mail.assigned["e1"]; len(got) != 1 || got[0] != "Finance" {
		t.Fatalf("tags on e1 = %v, want [Finance]", got)
	}
	if d := h.router.state.Done["e1"]; d.Topic != "finance" {
		t.Fatalf("done = %+v", d)
	}
	// A second event for the same message routes nothing
	h.router.Enqueue("e1", "ap@example.com", "inbox")
	h.router.RunDue(context.Background())
	if len(h.agent.got) != 1 || h.class.calls != 1 {
		t.Fatalf("routed twice: handoffs %d, classifications %d", len(h.agent.got), h.class.calls)
	}
}

func TestFailedHandoffRetriesWithoutReclassifying(t *testing.T) {
	h := newHarness(t)
	h.class.res = Result{Topic: "finance", Confidence: 0.9, Summary: "Invoice"}
	h.agent.fail = 1

	h.router.Enqueue("e2", "ap@example.com", "inbox")
	h.router.RunDue(context.Background())
	if len(h.router.state.Pending) != 1 || h.router.state.Pending[0].Attempts != 1 || h.router.state.Pending[0].Result == nil {
		t.Fatalf("pending after failure = %+v", h.router.state.Pending)
	}
	// Not due yet
	h.router.RunDue(context.Background())
	if len(h.agent.got) != 0 {
		t.Fatal("retried before its time")
	}
	h.clock = h.clock.Add(2 * time.Minute)
	h.router.RunDue(context.Background())
	if len(h.agent.got) != 1 || h.class.calls != 1 || len(h.router.state.Pending) != 0 {
		t.Fatalf("handoffs %d, classifications %d, pending %d", len(h.agent.got), h.class.calls, len(h.router.state.Pending))
	}
	if got := h.mail.assigned["e2"]; len(got) != 1 {
		t.Fatalf("tagged %d times, want once", len(got))
	}

	// The state survives a restart
	st, err := LoadState(h.cfg.StateFile)
	if err != nil || st.Done["e2"].Topic != "finance" {
		t.Fatalf("reloaded state: %+v, %v", st.Done, err)
	}
}

func TestOtherAndLowConfidenceAndNoTag(t *testing.T) {
	h := newHarness(t)
	h.class.res = Result{Topic: "finance", Confidence: 0.2}
	h.router.Enqueue("e3", "ap@example.com", "inbox")
	h.router.RunDue(context.Background())
	if len(h.agent.got) != 0 || len(h.mail.assigned["e3"]) != 0 || h.router.state.Done["e3"].Topic != OtherTopic {
		t.Fatalf("low confidence was routed: %+v", h.router.state.Done["e3"])
	}

	// legal has tag "-" and no agent: nothing to do, but it is recorded
	h.class.res = Result{Topic: "legal", Confidence: 0.9}
	h.router.Enqueue("e4", "ap@example.com", "inbox")
	h.router.RunDue(context.Background())
	if len(h.mail.assigned["e4"]) != 0 || h.router.state.Done["e4"].Topic != "legal" {
		t.Fatalf("legal: tags %v, done %+v", h.mail.assigned["e4"], h.router.state.Done["e4"])
	}

	// Spam isn't covered
	h.router.Enqueue("e5", "ap@example.com", "spam")
	if len(h.router.state.Pending) != 0 {
		t.Fatal("spam was queued")
	}

	// A message that is gone is skipped, not retried
	h.mail.missing["e6"] = true
	h.router.Enqueue("e6", "ap@example.com", "inbox")
	h.router.RunDue(context.Background())
	if len(h.router.state.Pending) != 0 || h.router.state.Done["e6"].Error == "" {
		t.Fatalf("missing message: pending %d, done %+v", len(h.router.state.Pending), h.router.state.Done["e6"])
	}
}

func TestGivesUpAfterLastRetry(t *testing.T) {
	h := newHarness(t)
	h.class.res = Result{Topic: "finance", Confidence: 0.9}
	h.agent.fail = 100
	h.router.Enqueue("e7", "ap@example.com", "inbox")
	for i := 0; i <= len(retryAfter); i++ {
		h.router.RunDue(context.Background())
		h.clock = h.clock.Add(7 * time.Hour)
	}
	if len(h.router.state.Pending) != 0 || h.router.state.Done["e7"].Error == "" {
		t.Fatalf("pending %d, done %+v", len(h.router.state.Pending), h.router.state.Done["e7"])
	}
}

func signedRequest(secret string, body string, at time.Time) *http.Request {
	ts := strconv.FormatInt(at.Unix(), 10)
	r := httptest.NewRequest("POST", "/webhook", strings.NewReader(body))
	r.Header.Set("X-MailService-Timestamp", ts)
	r.Header.Set("X-MailService-Signature", Sign(secret, ts, []byte(body)))
	return r
}

func TestWebhook(t *testing.T) {
	h := newHarness(t)
	srv := WebhookHandler(h.router, "whsec_abc", slog.New(slog.NewTextHandler(io.Discard, nil)))
	body := `{"id":"d1","type":"email.received","data":{"email_id":"e8","mailbox":"ap@example.com","folder":"inbox"}}`

	cases := []struct {
		name string
		req  *http.Request
		want int
	}{
		{"wrong secret", signedRequest("whsec_other", body, h.clock), 401},
		{"old timestamp", signedRequest("whsec_abc", body, h.clock.Add(-10*time.Minute)), 401},
		{"good", signedRequest("whsec_abc", body, h.clock), 202},
		{"same delivery again", signedRequest("whsec_abc", body, h.clock), 200},
		{"ping", signedRequest("whsec_abc", `{"id":"d2","type":"ping"}`, h.clock), 200},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, c.req)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
	if len(h.router.state.Pending) != 1 || h.router.state.Pending[0].EmailID != "e8" {
		t.Fatalf("pending = %+v", h.router.state.Pending)
	}
}

func TestPoll(t *testing.T) {
	h := newHarness(t)
	old := h.clock.Add(-time.Hour)
	h.mail.listed = []Listed{{ID: "p1", Mailbox: "ap@example.com", ReceivedAt: old}}

	// The first poll only marks where to start
	if err := h.router.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.router.state.Pending) != 0 {
		t.Fatal("first poll queued old mail")
	}
	h.mail.listed = append([]Listed{{ID: "p2", Mailbox: "ap@example.com", ReceivedAt: h.clock.Add(time.Second)}}, h.mail.listed...)
	h.router.Poll(context.Background())
	h.router.Poll(context.Background())
	if len(h.router.state.Pending) != 1 || h.router.state.Pending[0].EmailID != "p2" {
		t.Fatalf("pending = %+v", h.router.state.Pending)
	}
}
