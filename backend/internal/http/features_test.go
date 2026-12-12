package http

import (
	"bufio"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/user"
)

// A sign-in code in arriving mail is found and listed with the message
func TestVerificationCode(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	d := e.addDomain(admin, "team.example")
	e.expect(e.deliverBody(d, "a@team.example", "Sign in to Example", "Your verification code is 731204."), http.StatusAccepted, nil)
	e.expect(e.deliverBody(d, "a@team.example", "Order shipped", "Order 12345678 is on its way."), http.StatusAccepted, nil)

	codes := map[string]string{}
	for _, m := range e.list(admin, "") {
		codes[m.Subject] = m.Code
	}
	if codes["Sign in to Example"] != "731204" || codes["Order shipped"] != "" {
		t.Errorf("codes = %v", codes)
	}
}

// Rules can test the body, and the admins' block list files matching mail
// under Spam for everyone, whatever their rules say
func TestBodyRulesAndServerBlocks(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")

	e.expect(e.do(http.MethodPost, "/api/rules", alice, map[string]any{
		"conditions": []map[string]string{{"field": "body", "op": "contains", "value": "quarterly report"}},
		"actions":    map[string]any{"folder": "archive"},
	}), http.StatusCreated, nil)
	// Even a rule moving everything to the inbox can't take blocked mail out of Spam
	e.expect(e.do(http.MethodPost, "/api/rules", alice, map[string]any{
		"conditions": []map[string]string{{"field": "subject", "op": "contains", "value": "e"}},
		"actions":    map[string]any{"folder": "inbox"},
	}), http.StatusCreated, nil)

	// Only admins keep the block list
	if rec := e.do(http.MethodPost, "/api/admin/blocklist", alice, map[string]string{"field": "body", "value": "crypto"}); rec.Code != http.StatusForbidden {
		t.Errorf("user adding a block = %d", rec.Code)
	}
	for _, bad := range []map[string]string{{"field": "to", "value": "abc"}, {"field": "body", "value": "ab"}} {
		if rec := e.do(http.MethodPost, "/api/admin/blocklist", admin, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("block %v = %d, want 400", bad, rec.Code)
		}
	}
	var sb filter.ServerBlock
	e.expect(e.do(http.MethodPost, "/api/admin/blocklist", admin, map[string]string{"field": "body", "value": "Free CRYPTO"}), http.StatusCreated, &sb)
	e.expect(e.do(http.MethodPost, "/api/admin/blocklist", admin, map[string]string{"field": "from", "value": "spammer.example"}), http.StatusCreated, nil)

	e.expect(e.deliverBody(d, "alice@team.example", "Q3", "Here is the Quarterly Report."), http.StatusAccepted, nil)
	e.expect(e.deliverBody(d, "alice@team.example", "Hello there", "Get free crypto now"), http.StatusAccepted, nil)
	raw := "From: Bob <bob@spammer.example>\r\nTo: alice@team.example\r\nSubject: Offer\r\nMessage-ID: <x1@spammer.example>\r\n\r\nHi\r\n"
	e.expect(e.deliverRaw(d, "alice@team.example", raw), http.StatusAccepted, nil)

	if got := e.folder(alice, "archive"); got != "Q3" {
		t.Errorf("archive = %q", got)
	}
	if got := e.folder(alice, "spam"); got != "Hello there,Offer" && got != "Offer,Hello there" {
		t.Errorf("spam = %q", got)
	}

	var list []filter.ServerBlock
	e.expect(e.do(http.MethodGet, "/api/admin/blocklist", admin, nil), http.StatusOK, &list)
	if len(list) != 2 || list[1].Value != "free crypto" && list[0].Value != "free crypto" {
		t.Errorf("list = %+v", list)
	}
	e.expect(e.do(http.MethodDelete, "/api/admin/blocklist/"+sb.ID, admin, nil), http.StatusNoContent, nil)
	e.expect(e.deliverBody(d, "alice@team.example", "Hello again", "Get free crypto now"), http.StatusAccepted, nil)
	if got := e.folder(alice, "inbox"); !strings.Contains(got, "Hello again") {
		t.Errorf("after unblocking, inbox = %q", got)
	}
}

func TestAdminStats(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.expect(e.deliver(d, "alice@team.example", "One"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "other@team.example", "Two"), http.StatusAccepted, nil)

	if rec := e.do(http.MethodGet, "/api/admin/stats", alice, nil); rec.Code != http.StatusForbidden {
		t.Errorf("user = %d, want 403", rec.Code)
	}
	var st Stats
	e.expect(e.do(http.MethodGet, "/api/admin/stats", admin, nil), http.StatusOK, &st)
	if st.Accounts.Total != 2 || st.Accounts.Admins != 1 || st.Domains != 1 || st.Addresses != 1 {
		t.Errorf("counts = %+v, domains %d, addresses %d", st.Accounts, st.Domains, st.Addresses)
	}
	if st.Messages.Received != 2 || st.Messages.Bytes == 0 || len(st.PerDay) != statsDays {
		t.Errorf("messages = %+v, %d days", st.Messages, len(st.PerDay))
	}
	if today := st.PerDay[len(st.PerDay)-1]; today.Received != 2 || today.Date != time.Now().UTC().Format("2006-01-02") {
		t.Errorf("today = %+v", today)
	}
	if len(st.PerDomain) != 1 || st.PerDomain[0].Domain != "team.example" || st.PerDomain[0].Messages != 2 || st.PerDomain[0].Addresses != 1 {
		t.Errorf("per domain = %+v", st.PerDomain)
	}
}

func TestBranding(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, _ := e.account("alice", user.RoleUser)

	var b Branding
	e.expect(e.do(http.MethodGet, "/api/branding", "", nil), http.StatusOK, &b)
	if b.SiteName != "" || b.Background != "" {
		t.Errorf("default branding = %+v", b)
	}
	if rec := e.do(http.MethodPut, "/api/admin/branding", alice, map[string]string{"site_name": "Mine"}); rec.Code != http.StatusForbidden {
		t.Errorf("user = %d", rec.Code)
	}
	e.expect(e.do(http.MethodPut, "/api/admin/branding", admin, map[string]string{
		"site_name": "  Acme   Mail ", "banner_text": "Maintenance tonight", "banner_level": "warning",
	}), http.StatusOK, nil)
	e.expect(e.do(http.MethodGet, "/api/branding", "", nil), http.StatusOK, &b)
	if b.SiteName != "Acme Mail" {
		t.Errorf("site name = %q", b.SiteName)
	}
	var banner Banner
	if rec := e.do(http.MethodGet, "/api/banner", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("banner without sign-in = %d", rec.Code)
	}
	e.expect(e.do(http.MethodGet, "/api/banner", alice, nil), http.StatusOK, &banner)
	if banner.Text != "Maintenance tonight" || banner.Level != "warning" || banner.ID == "" {
		t.Errorf("banner = %+v", banner)
	}

	// The picture must really be one
	put := func(body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/admin/branding/background", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		rec := httptest.NewRecorder()
		e.handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := put([]byte("<svg onload=alert(1)>")); rec.Code != http.StatusBadRequest {
		t.Errorf("svg upload = %d", rec.Code)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	if rec := put(png); rec.Code != http.StatusOK {
		t.Fatalf("png upload = %d %s", rec.Code, rec.Body)
	}
	e.expect(e.do(http.MethodGet, "/api/branding", "", nil), http.StatusOK, &b)
	rec := e.do(http.MethodGet, b.Background, "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), png) {
		t.Errorf("background = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	e.expect(e.do(http.MethodDelete, "/api/admin/branding/background", admin, nil), http.StatusNoContent, nil)
	if rec := e.do(http.MethodGet, "/api/branding/background", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("removed background = %d", rec.Code)
	}
}

// Open dashboards hear of their own new mail at once, and of no one else's
func TestEventStream(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, _ := e.account("bob", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")

	ts := httptest.NewServer(e.handler)
	// Streams end only when the server lets them go
	t.Cleanup(ts.Close)
	t.Cleanup(e.srv.events.close)
	open := func(token string) *bufio.Reader {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/events", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatalf("stream = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
		}
		r := bufio.NewReader(res.Body)
		// retry and the connected comment
		for i := 0; i < 3; i++ {
			r.ReadString('\n')
		}
		return r
	}
	aliceStream, bobStream, adminStream := open(alice), open(bob), open(admin)

	next := func(r *bufio.Reader) chan string {
		ch := make(chan string, 1)
		go func() {
			line, _ := r.ReadString('\n')
			ch <- line
		}()
		return ch
	}
	aliceNext, bobNext, adminNext := next(aliceStream), next(bobStream), next(adminStream)
	e.expect(e.deliver(d, "alice@team.example", "Hi"), http.StatusAccepted, nil)
	for name, ch := range map[string]chan string{"alice": aliceNext, "admin": adminNext} {
		select {
		case line := <-ch:
			if line != "event: mail\n" {
				t.Errorf("%s got %q", name, line)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s heard nothing", name)
		}
	}
	select {
	case line := <-bobNext:
		t.Errorf("bob heard %q", line)
	case <-time.After(300 * time.Millisecond):
	}

	// Agent tokens don't get a stream
	if rec := e.do(http.MethodGet, "/api/events", e.newToken(alice, "mail:read"), nil); rec.Code != http.StatusForbidden {
		t.Errorf("agent token stream = %d", rec.Code)
	}
}
