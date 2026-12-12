package http

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/user"
)

func rawFrom(from, to, subject, extra string) string {
	return "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject +
		"\r\nMessage-ID: <" + strconv.FormatInt(time.Now().UnixNano(), 10) + "@sender.test>\r\n" + extra + "\r\n" + "Hi.\r\n"
}

func subjects(list []struct{ Subject string }) string {
	out := []string{}
	for _, e := range list {
		out = append(out, e.Subject)
	}
	return strings.Join(out, ",")
}

func (e *testEnv) folder(token, folder string) string {
	e.t.Helper()
	got := []string{}
	for _, m := range e.list(token, "?folder="+folder) {
		got = append(got, m.Subject)
	}
	return strings.Join(got, ",")
}

// Arriving mail is filed: spam and promotions out of the inbox, never dropped
func TestInboundIsFiled(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	alice, aliceUser := e.account("alice", user.RoleUser)
	e.assign(admin, aliceUser, "alice@example.com")

	send := func(subject, extra string) {
		e.t.Helper()
		e.expect(e.deliverRaw(d, "alice@example.com", rawFrom("x@sender.test", "alice@example.com", subject, extra)), http.StatusAccepted, nil)
	}
	send("Hello", "")
	send("Sale", "List-Unsubscribe: <https://s.test/u>\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n")
	send("Phish", "Authentication-Results: mx.cloudflare.net; spf=fail; dkim=none; dmarc=fail\r\n")

	if got := e.folder(alice, "inbox"); got != "Hello" {
		t.Errorf("inbox = %q", got)
	}
	if got := e.folder(alice, "promotions"); got != "Sale" {
		t.Errorf("promotions = %q", got)
	}
	if got := e.folder(alice, "spam"); got != "Phish" {
		t.Errorf("spam = %q", got)
	}

	// The reader moves mail between them
	spam := e.list(alice, "?folder=spam")[0]
	e.expect(e.do(http.MethodPost, "/api/emails/"+spam.ID+"/inbox", alice, nil), http.StatusOK, nil)
	promo := e.list(alice, "?folder=promotions")[0]
	e.expect(e.do(http.MethodPost, "/api/emails/"+promo.ID+"/spam", alice, nil), http.StatusOK, nil)
	if got := e.folder(alice, "inbox"); got != "Phish,Hello" {
		t.Errorf("inbox after moves = %q", got)
	}
	if got := e.folder(alice, "spam"); got != "Sale" || e.folder(alice, "promotions") != "" {
		t.Errorf("spam after moves = %q", got)
	}
	// Unread counts are for the inbox only
	var count struct {
		Count int `json:"inbox"`
	}
	e.expect(e.do(http.MethodGet, "/api/emails/unread-count", alice, nil), http.StatusOK, &count)
	if count.Count != 2 {
		t.Errorf("unread = %d, want 2", count.Count)
	}
}

func TestBlockedSenders(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	e.assign(admin, aliceUser, "alice@example.com")
	e.assign(admin, bobUser, "bob@example.com")

	deliver := func(to string, dd domain.Domain, from, subject string) {
		e.t.Helper()
		e.expect(e.deliverRaw(dd, to, rawFrom(from, to, subject, "")), http.StatusAccepted, nil)
	}
	deliver("alice@example.com", d, "News <news@shop.test>", "Old news")
	deliver("alice@example.com", d, "friend@pals.test", "Friendly")
	deliver("bob@example.com", d, "news@shop.test", "Bob's news")

	// Blocking a whole domain files what's already there
	var res struct {
		Block struct {
			ID      string `json:"id"`
			Pattern string `json:"pattern"`
		} `json:"block"`
		Moved int `json:"moved"`
	}
	e.expect(e.do(http.MethodPost, "/api/blocked-senders", alice, map[string]string{"pattern": "Shop.test"}), http.StatusCreated, &res)
	if res.Block.Pattern != "@shop.test" || res.Moved != 1 {
		t.Fatalf("block = %+v", res)
	}
	// ...and what arrives later, including from subdomains
	deliver("alice@example.com", d, "promo@mail.shop.test", "New news")
	if got := e.folder(alice, "inbox"); got != "Friendly" {
		t.Errorf("alice inbox = %q", got)
	}
	if got := e.folder(alice, "spam"); got != "New news,Old news" {
		t.Errorf("alice spam = %q", got)
	}
	// Another account's mail from the same sender is untouched
	if got := e.folder(bob, "inbox"); got != "Bob's news" {
		t.Errorf("bob inbox = %q", got)
	}

	// Bad patterns, and other accounts' entries, are refused
	if rec := e.do(http.MethodPost, "/api/blocked-senders", alice, map[string]string{"pattern": "not an address"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad pattern = %d", rec.Code)
	}
	if rec := e.do(http.MethodDelete, "/api/blocked-senders/"+res.Block.ID, bob, nil); rec.Code != http.StatusNotFound {
		t.Errorf("bob unblocking alice's entry = %d", rec.Code)
	}
	// Agent tokens can't manage the block list
	token := e.newToken(alice, "mail:read", "mail:modify")
	if rec := e.do(http.MethodGet, "/api/blocked-senders", token, nil); rec.Code != http.StatusForbidden {
		t.Errorf("agent token list = %d", rec.Code)
	}

	// Unblocking lets new mail into the inbox again
	e.expect(e.do(http.MethodDelete, "/api/blocked-senders/"+res.Block.ID, alice, nil), http.StatusNoContent, nil)
	deliver("alice@example.com", d, "news@shop.test", "After unblock")
	if got := e.folder(alice, "inbox"); got != "After unblock,Friendly" {
		t.Errorf("inbox after unblock = %q", got)
	}
	var list []struct{}
	e.expect(e.do(http.MethodGet, "/api/blocked-senders", alice, nil), http.StatusOK, &list)
	if len(list) != 0 {
		t.Errorf("list after unblock = %d entries", len(list))
	}
}
