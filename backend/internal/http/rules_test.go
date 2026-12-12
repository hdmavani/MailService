package http

import (
	"net/http"
	"testing"

	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/user"
)

// Rules file, mark, star and tag arriving mail for the account that set them
func TestRules(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	e.assign(admin, aliceUser, "alice@example.com")
	e.assign(admin, bobUser, "bob@example.com")
	billing := e.newTag(alice, "Billing", "blue")
	bobsTag := e.newTag(bob, "Bob's", "red")

	rule := func(token string, body map[string]any, want int) filter.Rule {
		t.Helper()
		var r filter.Rule
		if want != http.StatusCreated {
			e.expect(e.do(http.MethodPost, "/api/rules", token, body), want, nil)
			return r
		}
		e.expect(e.do(http.MethodPost, "/api/rules", token, body), want, &r)
		return r
	}
	cond := func(field, op, value string) []map[string]string {
		return []map[string]string{{"field": field, "op": op, "value": value}}
	}
	raw := func(from, to, subject string) string {
		return "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + subject + "@x>\r\n\r\nHi\r\n"
	}

	// Invoices: archived, read, starred and tagged; a second rule also matches
	invoices := rule(alice, map[string]any{"name": "Invoices", "match_all": true,
		"conditions": cond("subject", "contains", "invoice"),
		"actions":    map[string]any{"folder": "archive", "read": true, "favorite": true, "tag_id": billing.ID}}, http.StatusCreated)
	rule(alice, map[string]any{"conditions": cond("from", "ends_with", "@shop.example"),
		"actions": map[string]any{"folder": "promotions"}}, http.StatusCreated)
	// Rescues a sender the headers would file under Promotions
	rule(alice, map[string]any{"conditions": cond("from", "is", "club@news.example"),
		"actions": map[string]any{"folder": "inbox"}}, http.StatusCreated)

	e.expect(e.deliverRaw(d, "alice@example.com", raw("Shop <deals@shop.example>", "alice@example.com", "Your invoice 42")), http.StatusAccepted, nil)
	e.expect(e.deliverRaw(d, "alice@example.com", raw("deals@shop.example", "alice@example.com", "Big sale")), http.StatusAccepted, nil)
	e.expect(e.deliverRaw(d, "alice@example.com", "List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n"+raw("Club <club@news.example>", "alice@example.com", "Club news")), http.StatusAccepted, nil)
	e.expect(e.deliverRaw(d, "alice@example.com", raw("friend@example.org", "alice@example.com", "Lunch")), http.StatusAccepted, nil)
	// Bob's mail isn't touched by Alice's rules
	e.expect(e.deliverRaw(d, "bob@example.com", raw("x@example.org", "bob@example.com", "invoice for bob")), http.StatusAccepted, nil)

	if got := e.folder(alice, "inbox"); got != "Lunch,Club news" {
		t.Errorf("inbox = %q", got)
	}
	if got := e.folder(alice, "archive"); got != "Your invoice 42" {
		t.Errorf("archive = %q (first rule naming a folder wins)", got)
	}
	if got := e.folder(alice, "promotions"); got != "Big sale" {
		t.Errorf("promotions = %q", got)
	}
	inv := e.list(alice, "?folder=archive")[0]
	if !inv.Favorite || len(inv.Tags) != 1 || inv.Tags[0] != billing.ID || !hasFlag(inv.Flags, "read") {
		t.Errorf("invoice = favorite %v tags %v flags %v", inv.Favorite, inv.Tags, inv.Flags)
	}
	if got := e.folder(bob, "inbox"); got != "invoice for bob" {
		t.Errorf("bob's inbox = %q", got)
	}
	// The admin reading Alice's mail doesn't get her star
	for _, m := range e.list(admin, "?folder=archive") {
		if m.Favorite {
			t.Errorf("admin sees Alice's star on %q", m.Subject)
		}
	}

	// Checks: someone else's tag, no action, bad field, no conditions
	rule(alice, map[string]any{"conditions": cond("subject", "contains", "x"), "actions": map[string]any{"tag_id": bobsTag.ID}}, http.StatusBadRequest)
	rule(alice, map[string]any{"conditions": cond("subject", "contains", "x"), "actions": map[string]any{}}, http.StatusBadRequest)
	rule(alice, map[string]any{"conditions": cond("header", "contains", "x"), "actions": map[string]any{"read": true}}, http.StatusBadRequest)
	rule(alice, map[string]any{"conditions": cond("body", "is", "x"), "actions": map[string]any{"read": true}}, http.StatusBadRequest)
	rule(alice, map[string]any{"conditions": []any{}, "actions": map[string]any{"read": true}}, http.StatusBadRequest)

	// Each account sees and changes only its own rules
	var bobs []filter.Rule
	e.expect(e.do(http.MethodGet, "/api/rules", bob, nil), http.StatusOK, &bobs)
	if len(bobs) != 0 {
		t.Errorf("bob sees %d rules", len(bobs))
	}
	e.expect(e.do(http.MethodPut, "/api/rules/"+invoices.ID, bob, map[string]any{"conditions": cond("subject", "is", "x"), "actions": map[string]any{"read": true}}), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodDelete, "/api/rules/"+invoices.ID, bob, nil), http.StatusNotFound, nil)

	// Agent tokens can't manage rules
	token := e.newToken(alice, "mail:read", "mail:modify")
	if rec := e.do(http.MethodGet, "/api/rules", token, nil); rec.Code != http.StatusForbidden {
		t.Errorf("agent token listing rules = %d", rec.Code)
	}

	// Run now: a new rule applied to what's already in the inbox
	lunch := rule(alice, map[string]any{"conditions": cond("subject", "is", "LUNCH"), "actions": map[string]any{"folder": "trash"}}, http.StatusCreated)
	var ran struct{ Matched int }
	e.expect(e.do(http.MethodPost, "/api/rules/"+lunch.ID+"/run", alice, nil), http.StatusOK, &ran)
	if ran.Matched != 1 || e.folder(alice, "trash") != "Lunch" {
		t.Errorf("run matched %d, trash = %q", ran.Matched, e.folder(alice, "trash"))
	}

	// An inbox no one holds: admins read it, so the admins' rules apply,
	// and their stars are their own
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "support@example.com"}), http.StatusCreated, nil)
	rule(admin, map[string]any{"conditions": cond("from", "contains", "vip"),
		"actions": map[string]any{"folder": "archive", "favorite": true}}, http.StatusCreated)
	e.expect(e.deliverRaw(d, "support@example.com", raw("vip@client.example", "support@example.com", "Urgent help")), http.StatusAccepted, nil)
	var starred bool
	for _, m := range e.list(admin, "?folder=archive") {
		if m.Subject == "Urgent help" {
			starred = m.Favorite
		}
	}
	if !starred {
		t.Errorf("admin's rule didn't archive and star mail no one holds: archive = %q", e.folder(admin, "archive"))
	}

	// Order: reordering needs every rule once
	var all []filter.Rule
	e.expect(e.do(http.MethodGet, "/api/rules", alice, nil), http.StatusOK, &all)
	ids := []string{}
	for i := len(all) - 1; i >= 0; i-- {
		ids = append(ids, all[i].ID)
	}
	var reordered []filter.Rule
	e.expect(e.do(http.MethodPost, "/api/rules/reorder", alice, map[string]any{"ids": ids}), http.StatusOK, &reordered)
	if reordered[0].ID != lunch.ID {
		t.Errorf("first rule after reorder = %s", reordered[0].Name)
	}
	e.expect(e.do(http.MethodPost, "/api/rules/reorder", alice, map[string]any{"ids": ids[:1]}), http.StatusBadRequest, nil)
}
