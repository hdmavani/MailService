package http

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/internal/webhook"
	"github.com/hdmavani/MailService/pkg/logger"
)

// Webhooks are each account's own, session only, and told about arriving mail
func TestWebhooks(t *testing.T) {
	e := newTestEnv(t)
	calls := make(chan string, 10)
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls <- r.Header.Get("X-MailService-Event") + " " + string(body)
	}))
	defer ts.Close()
	hooks := webhook.New(e.db, nil, logger.New("ERROR").Logger)
	hooks.AllowPrivate = true
	hooks.SetClient(ts.Client())
	e.srv.SetWebhooks(hooks)

	admin, _ := e.account("admin", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	e.assign(admin, aliceUser, "alice@example.com")
	e.assign(admin, bobUser, "bob@example.com")

	var created struct {
		Webhook webhook.Webhook `json:"webhook"`
		Secret  string          `json:"secret"`
	}
	e.expect(e.do(http.MethodPost, "/api/webhooks", alice, map[string]string{"url": ts.URL, "address": "alice@example.com"}), http.StatusCreated, &created)
	if !strings.HasPrefix(created.Secret, "whsec_") {
		t.Errorf("secret = %q", created.Secret)
	}
	// The secret is never listed
	rec := e.do(http.MethodGet, "/api/webhooks", alice, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), created.Secret) || strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("list = %d %s", rec.Code, rec.Body.String())
	}

	// Only addresses you read; only https
	e.expect(e.do(http.MethodPost, "/api/webhooks", bob, map[string]string{"url": ts.URL, "address": "alice@example.com"}), http.StatusBadRequest, nil)
	e.expect(e.do(http.MethodPost, "/api/webhooks", bob, map[string]string{"url": "http://hooks.example.com/"}), http.StatusBadRequest, nil)
	// Not with an agent token, and not someone else's
	token := e.newToken(alice, "mail:read", "mail:modify", "mail:send")
	if rec := e.do(http.MethodGet, "/api/webhooks", token, nil); rec.Code != http.StatusForbidden {
		t.Errorf("agent token = %d", rec.Code)
	}
	e.expect(e.do(http.MethodPost, "/api/webhooks/"+created.Webhook.ID+"/test", bob, nil), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodDelete, "/api/webhooks/"+created.Webhook.ID, bob, nil), http.StatusNotFound, nil)

	// Test sends a ping straight away
	var ping webhook.Delivery
	e.expect(e.do(http.MethodPost, "/api/webhooks/"+created.Webhook.ID+"/test", alice, nil), http.StatusOK, &ping)
	if ping.Status != "delivered" || !strings.HasPrefix(<-calls, "ping ") {
		t.Errorf("ping = %+v", ping)
	}

	// Mail to alice is queued for her hook; bob's mail isn't
	e.expect(e.deliver(d, "bob@example.com", "For Bob"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "alice@example.com", "For Alice"), http.StatusAccepted, nil)
	if n, err := hooks.DeliverDue(t.Context()); err != nil || n != 1 {
		t.Fatalf("DeliverDue = %d, %v", n, err)
	}
	call := <-calls
	var ev webhook.Event
	json.Unmarshal([]byte(strings.TrimPrefix(call, "email.received ")), &ev)
	if ev.Data == nil || ev.Data.Subject != "For Alice" || ev.Data.Mailbox != "alice@example.com" || ev.Data.Folder != "inbox" {
		t.Errorf("event = %s", call)
	}
	var deliveries []webhook.Delivery
	e.expect(e.do(http.MethodGet, "/api/webhooks/"+created.Webhook.ID+"/deliveries", alice, nil), http.StatusOK, &deliveries)
	if len(deliveries) != 2 || deliveries[0].Subject != "For Alice" {
		t.Errorf("deliveries = %+v", deliveries)
	}
}
