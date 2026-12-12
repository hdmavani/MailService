package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/email"
)

type received struct {
	header http.Header
	body   []byte
}

func setup(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*Service, *httptest.Server, *[]received, *time.Time) {
	t.Helper()
	database, err := db.New("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	var mu sync.Mutex
	var got []received
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, received{r.Header.Clone(), body})
		mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(ts.Close)

	sealer, err := cftoken.NewSealer(strings.Repeat("0f", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := New(database, sealer, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.AllowPrivate = true
	c := ts.Client()
	c.CheckRedirect = s.client.CheckRedirect
	s.SetClient(c)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if _, err := database.Exec(`INSERT INTO users (id, username, password_hash, role, status) VALUES ('admin1', 'root', 'x', 'admin', 'active')`); err != nil {
		t.Fatal(err)
	}
	return s, ts, &got, &now
}

func arrived(owner, mailbox string, flags ...string) *email.Email {
	return &email.Email{ID: "e-" + mailbox, OwnerID: owner, Mailbox: mailbox, Sender: "Ann <ann@x.test>",
		Recipients: []string{mailbox}, Subject: "Quarterly numbers", ReceivedAt: time.Now(), SizeBytes: 1234, Flags: flags}
}

func TestDeliveryIsSignedAndCarriesNoBody(t *testing.T) {
	ctx := context.Background()
	s, ts, got, _ := setup(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })

	all, secret, err := s.Create(ctx, "alice", ts.URL+"/hook", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create(ctx, "alice", ts.URL+"/other", "other@team.example"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create(ctx, "bob", ts.URL+"/bob", ""); err != nil {
		t.Fatal(err)
	}
	// The secret is stored encrypted
	var stored string
	s.db.QueryRow(`SELECT secret FROM webhooks WHERE id = ?`, all.ID).Scan(&stored)
	if !strings.HasPrefix(stored, sealedPrefix) || strings.Contains(stored, secret) {
		t.Errorf("secret stored as %q", stored)
	}

	if err := s.Received(ctx, arrived("alice", "alice@team.example", "spam")); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeliverDue(ctx); err != nil || n != 1 {
		t.Fatalf("DeliverDue = %d, %v; want only alice's all-inboxes hook", n, err)
	}
	r := (*got)[0]
	if r.header.Get("X-MailService-Event") != EventReceived || r.header.Get("Content-Type") != "application/json" {
		t.Errorf("headers = %v", r.header)
	}
	if want := Sign(secret, r.header.Get("X-MailService-Timestamp"), r.body); r.header.Get("X-MailService-Signature") != want {
		t.Errorf("signature %q, want %q", r.header.Get("X-MailService-Signature"), want)
	}
	var ev Event
	if err := json.Unmarshal(r.body, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.ID != r.header.Get("X-MailService-Delivery") || ev.Data == nil || ev.Data.EmailID != "e-alice@team.example" ||
		ev.Data.Folder != "spam" || ev.Data.Subject != "Quarterly numbers" {
		t.Errorf("event = %+v / %+v", ev, ev.Data)
	}
	if strings.Contains(string(r.body), "body") || strings.Contains(string(r.body), "text") {
		t.Errorf("payload has more than details: %s", r.body)
	}
	if n, _ := s.DeliverDue(ctx); n != 0 {
		t.Errorf("delivered again: %d", n)
	}

	// Mail no one holds goes to the admins' hooks only
	if _, _, err := s.Create(ctx, "admin1", ts.URL+"/admin", ""); err != nil {
		t.Fatal(err)
	}
	s.Received(ctx, arrived("", "support@team.example"))
	if n, _ := s.DeliverDue(ctx); n != 1 {
		t.Errorf("unheld mail delivered %d times, want 1", n)
	}
}

func TestRetriesThenGivesUp(t *testing.T) {
	ctx := context.Background()
	status := 500
	s, ts, got, now := setup(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
	h, _, err := s.Create(ctx, "alice", ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	s.Received(ctx, arrived("alice", "alice@team.example"))

	s.DeliverDue(ctx)
	list, _ := s.Deliveries(ctx, "alice", h.ID, 10)
	if list[0].Status != "pending" || list[0].Attempts != 1 || list[0].ResponseStatus != 500 ||
		!list[0].NextAttemptAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("after one failure: %+v", list[0])
	}
	if n, _ := s.DeliverDue(ctx); n != 0 {
		t.Errorf("retried before its time")
	}
	for _, wait := range retryAfter {
		*now = now.Add(wait)
		s.DeliverDue(ctx)
	}
	list, _ = s.Deliveries(ctx, "alice", h.ID, 10)
	if list[0].Status != "failed" || list[0].Attempts != len(retryAfter)+1 || len(*got) != len(retryAfter)+1 {
		t.Errorf("after every retry: %+v, %d requests", list[0], len(*got))
	}
	hooks, _ := s.List(ctx, "alice")
	if hooks[0].LastStatus != 500 || hooks[0].LastError == "" {
		t.Errorf("webhook's last result = %d %q", hooks[0].LastStatus, hooks[0].LastError)
	}

	// A redirect is an answer, not followed
	status = http.StatusFound
	d, err := s.Test(ctx, "alice", h.ID)
	if err != nil || d.Status != "failed" || d.ResponseStatus != 302 {
		t.Errorf("redirect: %+v, %v", d, err)
	}
	status = 200
	if d, err := s.Test(ctx, "alice", h.ID); err != nil || d.Status != "delivered" || d.Event != EventPing {
		t.Errorf("ping: %+v, %v", d, err)
	}

	// A hook turned off gets nothing
	s.Update(ctx, "alice", h.ID, ts.URL, "", false)
	before := len(*got)
	s.Received(ctx, arrived("alice", "alice@team.example"))
	s.DeliverDue(ctx)
	if len(*got) != before {
		t.Errorf("turned-off hook was called")
	}
	// Someone else can't touch it
	if _, err := s.Test(ctx, "bob", h.ID); err != ErrNotFound {
		t.Errorf("bob testing alice's hook: %v", err)
	}
	if err := s.Delete(ctx, "alice", h.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	s.db.QueryRow(`SELECT COUNT(*) FROM webhook_deliveries`).Scan(&left)
	if left != 0 {
		t.Errorf("%d deliveries left after delete", left)
	}
}

func TestCheckURL(t *testing.T) {
	s := &Service{}
	for raw, ok := range map[string]bool{
		"https://hooks.example.com/mail?x=1": true,
		"http://hooks.example.com/":          false,
		"https://user:pw@hooks.example.com/": false,
		"https://127.0.0.1/":                 false,
		"https://localhost:8443/":            false,
		"https://10.1.2.3/":                  false,
		"https://[::1]/":                     false,
		"ftp://hooks.example.com/":           false,
		"":                                   false,
	} {
		_, err := s.CheckURL(raw)
		if (err == nil) != ok {
			t.Errorf("CheckURL(%q) = %v", raw, err)
		}
	}
}

// Failures are explained without addresses of this server's network
func TestShortError(t *testing.T) {
	for err, want := range map[error]string{
		&net.DNSError{Name: "hooks.example.com", Server: "10.0.0.53:53", IsNotFound: true}:                 "no such host hooks.example.com",
		&url.Error{Op: "Post", URL: "https://x", Err: &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}}: "connection refused",
		context.DeadlineExceeded:             "timed out",
		errors.New("10.1.2.3:443 weirdness"): "the connection failed",
	} {
		if got := shortError(err); got != want {
			t.Errorf("shortError(%v) = %q, want %q", err, got, want)
		}
	}
}
