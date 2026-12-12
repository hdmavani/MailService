package http

import (
	"net/http"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/signature"
	"github.com/hdmavani/MailService/internal/user"
)

func (e *testEnv) signatures(token string) []signature.Signature {
	e.t.Helper()
	var list []signature.Signature
	e.expect(e.do(http.MethodGet, "/api/signatures", token, nil), http.StatusOK, &list)
	return list
}

// Each account keeps a signature per address it sends from, and no one
// else's
func TestSignatures(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, _ := e.account("bob", user.RoleUser)
	e.addDomain(admin, "example.com")
	e.assign(admin, aliceUser, "alice@example.com")

	if got := e.signatures(alice); len(got) != 0 {
		t.Fatalf("a new account has signatures: %+v", got)
	}

	var saved signature.Signature
	e.expect(e.do(http.MethodPut, "/api/signatures", alice, map[string]string{
		"address": "Alice@Example.com", "html": "<div>Alice Rao<br><b>Example Co</b></div>",
	}), http.StatusOK, &saved)
	if saved.Address != "alice@example.com" || saved.Text != "Alice Rao\nExample Co" {
		t.Fatalf("saved = %+v", saved)
	}
	// Saving again replaces it
	e.expect(e.do(http.MethodPut, "/api/signatures", alice, map[string]string{
		"address": "alice@example.com", "html": "<p>Alice</p>",
	}), http.StatusOK, nil)
	if got := e.signatures(alice); len(got) != 1 || got[0].HTML != "<p>Alice</p>" {
		t.Fatalf("signatures = %+v", got)
	}

	// Only addresses the account sends from, on a configured domain
	e.expect(e.do(http.MethodPut, "/api/signatures", bob, map[string]string{"address": "alice@example.com", "html": "Bob"}), http.StatusForbidden, nil)
	e.expect(e.do(http.MethodPut, "/api/signatures", admin, map[string]string{"address": "x@nowhere.example", "html": "Hi"}), http.StatusForbidden, nil)
	e.expect(e.do(http.MethodPut, "/api/signatures", alice, map[string]string{"address": "not an address", "html": "Hi"}), http.StatusBadRequest, nil)
	e.expect(e.do(http.MethodPut, "/api/signatures", alice, map[string]string{
		"address": "alice@example.com", "html": strings.Repeat("a", signature.MaxHTMLBytes+1),
	}), http.StatusBadRequest, nil)

	// An admin sending as Alice's address has a signature of their own
	e.expect(e.do(http.MethodPut, "/api/signatures", admin, map[string]string{"address": "alice@example.com", "html": "The admin"}), http.StatusOK, nil)
	if got := e.signatures(admin); len(got) != 1 || got[0].Text != "The admin" {
		t.Errorf("admin's signatures = %+v", got)
	}
	if got := e.signatures(alice); len(got) != 1 || got[0].Text != "Alice" {
		t.Errorf("Alice's signatures after the admin saved one = %+v", got)
	}
	if got := e.signatures(bob); len(got) != 0 {
		t.Errorf("Bob sees signatures: %+v", got)
	}

	// Nothing left to show removes it
	e.expect(e.do(http.MethodPut, "/api/signatures", alice, map[string]string{"address": "alice@example.com", "html": "<div><br></div>"}), http.StatusNoContent, nil)
	if got := e.signatures(alice); len(got) != 0 {
		t.Errorf("an empty signature was kept: %+v", got)
	}

	// Agent tokens can't read or change them
	everything := e.newToken(alice, apitoken.ScopeRead, apitoken.ScopeDraft, apitoken.ScopeModify, apitoken.ScopeSend)
	e.expect(e.do(http.MethodGet, "/api/signatures", everything, nil), http.StatusForbidden, nil)
	e.expect(e.do(http.MethodPut, "/api/signatures", everything, map[string]string{"address": "alice@example.com", "html": "x"}), http.StatusForbidden, nil)
}
