package http

import (
	"net/http"
	"testing"

	"github.com/hdmavani/MailService/internal/user"
)

func TestInboxes(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("admin", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "example.com")
	e.assign(admin, aliceUser, "alice@example.com")

	// Only admins create inboxes, and only on configured domains
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", alice, map[string]string{"address": "x@example.com"}), http.StatusForbidden, nil)
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "x@other.test"}), http.StatusBadRequest, nil)
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "x@example.com", "user_id": "nobody"}), http.StatusBadRequest, nil)

	// An inbox with no account: admins manage it
	var created inbox
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "Sales@Example.com"}), http.StatusCreated, &created)
	if created.Address != "sales@example.com" || created.UserID != "" {
		t.Fatalf("created = %+v", created)
	}
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "sales@example.com"}), http.StatusConflict, nil)
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "alice@example.com"}), http.StatusConflict, nil)

	e.expect(e.deliver(d, "sales@example.com", "Quote please"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "alice@example.com", "Hi Alice"), http.StatusAccepted, nil)

	// Admins list every inbox with its unread count; alice only hers
	var all []inbox
	e.expect(e.do(http.MethodGet, "/api/inboxes", admin, nil), http.StatusOK, &all)
	unread := map[string]int{}
	for _, b := range all {
		unread[b.Address] = b.Unread
	}
	if len(all) != 2 || unread["sales@example.com"] != 1 || unread["alice@example.com"] != 1 {
		t.Fatalf("admin inboxes = %+v", all)
	}
	var mine []inbox
	e.expect(e.do(http.MethodGet, "/api/inboxes", alice, nil), http.StatusOK, &mine)
	if len(mine) != 1 || mine[0].Address != "alice@example.com" || mine[0].Username != "" {
		t.Fatalf("alice's inboxes = %+v", mine)
	}

	// One inbox's mail; alice can't read the unassigned one
	if got := e.list(admin, "?address=sales@example.com"); len(got) != 1 || got[0].Subject != "Quote please" {
		t.Fatalf("sales inbox = %+v", got)
	}
	if got := e.list(alice, "?address=sales@example.com"); len(got) != 0 {
		t.Fatalf("alice sees the unassigned inbox: %+v", got)
	}

	// Giving the inbox to alice later hands her its mail
	e.assign(admin, aliceUser, "sales@example.com")
	if got := e.list(alice, "?address=sales@example.com"); len(got) != 1 {
		t.Fatalf("alice didn't get the inbox's mail: %+v", got)
	}

	// An inbox created for an account goes straight to it
	var bobs inbox
	_, bobUser := e.account("bob", user.RoleUser)
	e.expect(e.do(http.MethodPost, "/api/admin/inboxes", admin, map[string]string{"address": "bob@example.com", "user_id": bobUser.ID}), http.StatusCreated, &bobs)
	if bobs.UserID != bobUser.ID || bobs.Username != "bob" {
		t.Fatalf("bob's inbox = %+v", bobs)
	}
}
