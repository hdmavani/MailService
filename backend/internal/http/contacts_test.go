package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/contact"
	"github.com/hdmavani/MailService/internal/user"
)

func (e *testEnv) contacts(token string) []contact.Contact {
	e.t.Helper()
	var list []contact.Contact
	e.expect(e.do(http.MethodGet, "/api/contacts", token, nil), http.StatusOK, &list)
	return list
}

func contactNames(list []contact.Contact) string {
	out := []string{}
	for _, c := range list {
		out = append(out, c.Name+"<"+c.Email+">")
	}
	return strings.Join(out, ",")
}

// An account saves, changes and deletes its own contacts
func TestContacts(t *testing.T) {
	e := newTestEnv(t)
	alice, _ := e.account("alice", user.RoleUser)

	if got := e.contacts(alice); len(got) != 0 {
		t.Fatalf("a new account has contacts: %+v", got)
	}

	var priya, dev contact.Contact
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{
		"name": " Priya  Raman ", "email": "Priya@Northwind.example", "note": "Accountant",
	}), http.StatusCreated, &priya)
	if priya.ID == "" || priya.Name != "Priya Raman" || priya.Email != "priya@northwind.example" || priya.Note != "Accountant" {
		t.Fatalf("created = %+v", priya)
	}
	// An address pasted with its name, and one with no name at all
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{"email": "Dev Shah <dev@studio.example>"}), http.StatusCreated, &dev)
	if dev.Name != "Dev Shah" || dev.Email != "dev@studio.example" {
		t.Fatalf("created from a pasted address = %+v", dev)
	}
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{"email": "billing@acme.example"}), http.StatusCreated, nil)

	// Listed by name, the nameless one by its address
	if got := contactNames(e.contacts(alice)); got != "<billing@acme.example>,Dev Shah<dev@studio.example>,Priya Raman<priya@northwind.example>" {
		t.Errorf("contacts = %s", got)
	}

	// Each address is saved once, whatever its case, and bad input is refused
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{"name": "P", "email": "PRIYA@northwind.example"}), http.StatusConflict, nil)
	for _, bad := range []map[string]string{
		{"name": "Nobody"},
		{"name": "Two", "email": "a@example.com, b@example.com"},
		{"name": "Words", "email": "not an address"},
		{"name": strings.Repeat("n", contact.MaxNameLength+1), "email": "long@example.com"},
		{"name": "Note", "email": "note@example.com", "note": strings.Repeat("x", contact.MaxNoteLength+1)},
	} {
		if rec := e.do(http.MethodPost, "/api/contacts", alice, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("create %v = %d, want 400", bad, rec.Code)
		}
	}

	// Changing one keeps its ID; it can't take another contact's address
	var changed contact.Contact
	e.expect(e.do(http.MethodPut, "/api/contacts/"+priya.ID, alice, map[string]string{
		"name": "Priya R.", "email": "priya@northwind.example", "note": "",
	}), http.StatusOK, &changed)
	if changed.ID != priya.ID || changed.Name != "Priya R." || changed.Note != "" {
		t.Errorf("updated = %+v", changed)
	}
	e.expect(e.do(http.MethodPut, "/api/contacts/"+priya.ID, alice, map[string]string{"name": "Priya", "email": "dev@studio.example"}), http.StatusConflict, nil)
	e.expect(e.do(http.MethodPut, "/api/contacts/"+priya.ID, alice, map[string]string{"name": "Priya", "email": "nope"}), http.StatusBadRequest, nil)
	e.expect(e.do(http.MethodPut, "/api/contacts/no-such-contact", alice, map[string]string{"email": "x@example.com"}), http.StatusNotFound, nil)

	e.expect(e.do(http.MethodDelete, "/api/contacts/"+dev.ID, alice, nil), http.StatusNoContent, nil)
	e.expect(e.do(http.MethodDelete, "/api/contacts/"+dev.ID, alice, nil), http.StatusNotFound, nil)
	if got := contactNames(e.contacts(alice)); got != "<billing@acme.example>,Priya R.<priya@northwind.example>" {
		t.Errorf("contacts after delete = %s", got)
	}
}

// Contacts belong to the account that saved them: no other account sees or
// changes them, admins included, and they go when the account does
func TestContactsArePrivate(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, _ := e.account("bob", user.RoleUser)

	var hers contact.Contact
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{"name": "Priya", "email": "priya@northwind.example"}), http.StatusCreated, &hers)

	for who, token := range map[string]string{"bob": bob, "admin": admin} {
		if got := e.contacts(token); len(got) != 0 {
			t.Errorf("%s sees alice's contacts: %+v", who, got)
		}
		e.expect(e.do(http.MethodPut, "/api/contacts/"+hers.ID, token, map[string]string{"name": "Mine", "email": "priya@northwind.example"}), http.StatusNotFound, nil)
		e.expect(e.do(http.MethodDelete, "/api/contacts/"+hers.ID, token, nil), http.StatusNotFound, nil)
	}
	// The same address is a separate contact in another account's book
	e.expect(e.do(http.MethodPost, "/api/contacts", bob, map[string]string{"name": "P. Raman", "email": "priya@northwind.example"}), http.StatusCreated, nil)
	if got := contactNames(e.contacts(alice)); got != "Priya<priya@northwind.example>" {
		t.Errorf("alice's contacts = %s", got)
	}

	// Signed-out callers get nothing
	e.expect(e.do(http.MethodGet, "/api/contacts", "", nil), http.StatusUnauthorized, nil)

	// Deleting the account takes its contacts with it and leaves the rest
	e.expect(e.do(http.MethodDelete, "/api/admin/users/"+aliceUser.ID, admin, nil), http.StatusNoContent, nil)
	var left int
	if err := e.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM contacts").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 1 {
		t.Errorf("contacts left after deleting alice = %d, want bob's 1", left)
	}
}

// An agent can look contacts up with mail:read, and never changes them
func TestAgentContacts(t *testing.T) {
	e := newTestEnv(t)
	alice, _ := e.account("alice", user.RoleUser)
	var priya contact.Contact
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{"name": "Priya Raman", "email": "priya@northwind.example", "note": "Our accountant"}), http.StatusCreated, &priya)
	e.expect(e.do(http.MethodPost, "/api/contacts", alice, map[string]string{"name": "Dev Shah", "email": "dev@studio.example"}), http.StatusCreated, nil)

	reader := e.newToken(alice, apitoken.ScopeRead)
	everything := e.newToken(alice, apitoken.ScopeRead, apitoken.ScopeDraft, apitoken.ScopeModify, apitoken.ScopeSend)
	sender := e.newToken(alice, apitoken.ScopeSend)

	if got := contactNames(e.contacts(reader)); got != "Dev Shah<dev@studio.example>,Priya Raman<priya@northwind.example>" {
		t.Errorf("token listing = %s", got)
	}
	e.expect(e.do(http.MethodGet, "/api/contacts", sender, nil), http.StatusForbidden, nil)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/contacts"},
		{http.MethodPut, "/api/contacts/" + priya.ID},
		{http.MethodDelete, "/api/contacts/" + priya.ID},
	} {
		if rec := e.do(c.method, c.path, everything, map[string]string{"name": "X", "email": "x@example.com"}); rec.Code != http.StatusForbidden {
			t.Errorf("agent token: %s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}

	type listing struct {
		Contacts []struct{ Name, Email, Note string } `json:"contacts"`
		Total    int                                  `json:"total"`
	}
	read := func(res toolCallResult) listing {
		t.Helper()
		if res.Result.IsError {
			t.Fatalf("list_contacts failed: %s", res.text())
		}
		var out listing
		if err := json.Unmarshal(res.Result.StructuredContent, &out); err != nil {
			t.Fatalf("list_contacts result: %v (%s)", err, res.Result.StructuredContent)
		}
		return out
	}

	all := read(e.callTool(reader, "list_contacts", map[string]any{}))
	if len(all.Contacts) != 2 || all.Total != 2 {
		t.Errorf("list_contacts = %+v", all)
	}
	// Found by the note, which is how a person says who someone is
	found := read(e.callTool(reader, "list_contacts", map[string]any{"query": "accountant"}))
	if len(found.Contacts) != 1 || found.Contacts[0].Email != "priya@northwind.example" || found.Contacts[0].Name != "Priya Raman" || found.Total != 2 {
		t.Errorf("list_contacts accountant = %+v", found)
	}
	if none := read(e.callTool(reader, "list_contacts", map[string]any{"query": "lawyer"})); len(none.Contacts) != 0 {
		t.Errorf("list_contacts lawyer = %+v", none)
	}
	if res := e.callTool(sender, "list_contacts", map[string]any{}); !res.Result.IsError {
		t.Error("a token without mail:read listed contacts")
	}
}
