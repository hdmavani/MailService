package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/tag"
	"github.com/hdmavani/MailService/internal/user"
)

// subjectsOf lists the subjects a listing returned, in order
func subjectsOf(list []email.Email) string {
	out := []string{}
	for _, m := range list {
		out = append(out, m.Subject)
	}
	return strings.Join(out, ",")
}

func (e *testEnv) newTag(token, name, color string) tag.Tag {
	e.t.Helper()
	var created tag.Tag
	e.expect(e.do(http.MethodPost, "/api/tags", token, map[string]string{"name": name, "color": color}), http.StatusCreated, &created)
	return created
}

// A favorite is found again from any folder, and belongs to whoever set it
func TestFavorites(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")
	e.expect(e.deliver(d, "alice@team.example", "Contract"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "alice@team.example", "Lunch"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "bob@team.example", "For Bob"), http.StatusAccepted, nil)

	var contract email.Email
	for _, m := range e.list(alice, "") {
		if m.Favorite || len(m.Tags) != 0 {
			t.Fatalf("new mail arrives marked: %+v", m)
		}
		if m.Subject == "Contract" {
			contract = m
		}
	}
	favorites := "?folder=all&favorite=1"

	e.expect(e.do(http.MethodPost, "/api/emails/"+contract.ID+"/favorite", alice, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodPost, "/api/emails/"+contract.ID+"/favorite", alice, nil), http.StatusOK, nil) // twice is fine
	if got := subjectsOf(e.list(alice, favorites)); got != "Contract" {
		t.Fatalf("favorites = %q", got)
	}
	var one email.Email
	e.expect(e.do(http.MethodGet, "/api/emails/"+contract.ID, alice, nil), http.StatusOK, &one)
	if !one.Favorite {
		t.Error("the message doesn't say it is a favorite")
	}
	// The inbox still lists both, with the star on one
	for _, m := range e.list(alice, "") {
		if m.Favorite != (m.Subject == "Contract") {
			t.Errorf("inbox: %s favorite = %v", m.Subject, m.Favorite)
		}
	}
	if got := subjectsOf(e.list(alice, "?favorite=1")); got != "Contract" {
		t.Errorf("inbox favorites = %q", got)
	}

	// It stays a favorite when archived, and leaves the list only in the trash
	e.expect(e.do(http.MethodPost, "/api/emails/"+contract.ID+"/archive", alice, nil), http.StatusOK, nil)
	if got := subjectsOf(e.list(alice, favorites)); got != "Contract" {
		t.Errorf("favorites after archiving = %q", got)
	}
	if got := subjectsOf(e.list(alice, "?favorite=1")); got != "" {
		t.Errorf("inbox favorites after archiving = %q", got)
	}
	e.expect(e.do(http.MethodDelete, "/api/emails/"+contract.ID, alice, nil), http.StatusOK, nil)
	if got := subjectsOf(e.list(alice, favorites)); got != "" {
		t.Errorf("favorites with the message in the trash = %q", got)
	}
	e.expect(e.do(http.MethodPost, "/api/emails/"+contract.ID+"/restore", alice, nil), http.StatusOK, nil)

	// An admin reads Alice's mail but not her stars, and Alice not the admin's
	for _, m := range e.list(admin, "?folder=all") {
		if m.Favorite {
			t.Errorf("admin sees %s as a favorite", m.Subject)
		}
	}
	var lunch email.Email
	for _, m := range e.list(alice, "?folder=all") {
		if m.Subject == "Lunch" {
			lunch = m
		}
	}
	e.expect(e.do(http.MethodPost, "/api/emails/"+lunch.ID+"/favorite", admin, nil), http.StatusOK, nil)
	if got := subjectsOf(e.list(admin, favorites)); got != "Lunch" {
		t.Errorf("admin favorites = %q", got)
	}
	if got := subjectsOf(e.list(alice, favorites)); got != "Contract" {
		t.Errorf("alice favorites after the admin starred her mail = %q", got)
	}

	// Mail you can't read can't be starred
	e.expect(e.do(http.MethodPost, "/api/emails/"+contract.ID+"/favorite", bob, nil), http.StatusNotFound, nil)
	if got := subjectsOf(e.list(bob, favorites)); got != "" {
		t.Errorf("bob favorites = %q", got)
	}

	e.expect(e.do(http.MethodDelete, "/api/emails/"+contract.ID+"/favorite", alice, nil), http.StatusOK, nil)
	if got := subjectsOf(e.list(alice, favorites)); got != "" {
		t.Errorf("favorites after removing the star = %q", got)
	}
	// The admin's star was the admin's alone
	if got := subjectsOf(e.list(admin, favorites)); got != "Lunch" {
		t.Errorf("admin favorites after alice removed hers = %q", got)
	}
}

func TestTags(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")
	e.expect(e.deliver(d, "alice@team.example", "Invoice 42"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "alice@team.example", "Hello"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "bob@team.example", "For Bob"), http.StatusAccepted, nil)
	var invoice email.Email
	for _, m := range e.list(alice, "") {
		if m.Subject == "Invoice 42" {
			invoice = m
		}
	}
	bobMail := e.list(bob, "")[0]

	// Names are tidied and unique per account, whatever their case
	bills := e.newTag(alice, "  Bills   to pay ", "green")
	if bills.Name != "Bills to pay" || bills.Color != "green" {
		t.Fatalf("created = %+v", bills)
	}
	if plain := e.newTag(alice, "Travel", ""); plain.Color != tag.DefaultColor {
		t.Errorf("default color = %q", plain.Color)
	}
	for _, c := range []struct {
		name, color string
		want        int
	}{
		{"bills TO pay", "", http.StatusConflict},
		{"   ", "", http.StatusBadRequest},
		{strings.Repeat("x", tag.MaxNameLength+1), "", http.StatusBadRequest},
		{"Colorful", "chartreuse", http.StatusBadRequest},
	} {
		if rec := e.do(http.MethodPost, "/api/tags", alice, map[string]string{"name": c.name, "color": c.color}); rec.Code != c.want {
			t.Errorf("creating %q (%s) = %d, want %d", c.name, c.color, rec.Code, c.want)
		}
	}
	// Bob may use the same name; it is his own tag
	bobBills := e.newTag(bob, "Bills to pay", "red")

	var list []tag.Tag
	e.expect(e.do(http.MethodGet, "/api/tags", alice, nil), http.StatusOK, &list)
	if len(list) != 2 || list[0].Name != "Bills to pay" || list[1].Name != "Travel" {
		t.Fatalf("alice's tags = %+v", list)
	}

	// Tag a message and find it by the tag, wherever it is filed
	tagged := "?folder=all&tag=" + bills.ID
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/tags/"+bills.ID, alice, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/tags/"+bills.ID, alice, nil), http.StatusOK, nil) // twice is fine
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/archive", alice, nil), http.StatusOK, nil)
	got := e.list(alice, tagged)
	if subjectsOf(got) != "Invoice 42" || len(got[0].Tags) != 1 || got[0].Tags[0] != bills.ID {
		t.Fatalf("tagged = %+v", got)
	}
	var one email.Email
	e.expect(e.do(http.MethodGet, "/api/emails/"+invoice.ID, alice, nil), http.StatusOK, &one)
	if len(one.Tags) != 1 || one.Tags[0] != bills.ID {
		t.Errorf("message tags = %v", one.Tags)
	}

	// Tags are private: the admin reads the message without them, and
	// nobody lists mail by someone else's tag
	for _, m := range e.list(admin, "?folder=all") {
		if len(m.Tags) != 0 {
			t.Errorf("admin sees tags on %s: %v", m.Subject, m.Tags)
		}
	}
	for who, token := range map[string]string{"admin": admin, "bob": bob} {
		if n := len(e.list(token, tagged)); n != 0 {
			t.Errorf("%s listing by alice's tag saw %d messages", who, n)
		}
	}
	// ...or puts someone else's tag on mail, or their own on mail they can't read
	e.expect(e.do(http.MethodPost, "/api/emails/"+bobMail.ID+"/tags/"+bills.ID, bob, nil), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/tags/"+bobBills.ID, bob, nil), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodPut, "/api/tags/"+bills.ID, bob, map[string]string{"name": "Mine now"}), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodDelete, "/api/tags/"+bills.ID, bob, nil), http.StatusNotFound, nil)
	// An admin tags Alice's mail with their own tag, which she never sees
	adminTag := e.newTag(admin, "Follow up", "blue")
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/tags/"+adminTag.ID, admin, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodGet, "/api/emails/"+invoice.ID, alice, nil), http.StatusOK, &one)
	if len(one.Tags) != 1 || one.Tags[0] != bills.ID {
		t.Errorf("alice sees tags %v after the admin tagged her mail", one.Tags)
	}

	// Renaming keeps the tag on its messages; a taken name is refused
	var renamed tag.Tag
	e.expect(e.do(http.MethodPut, "/api/tags/"+bills.ID, alice, map[string]string{"name": "Invoices", "color": "purple"}), http.StatusOK, &renamed)
	if renamed.ID != bills.ID || renamed.Name != "Invoices" || renamed.Color != "purple" {
		t.Errorf("renamed = %+v", renamed)
	}
	e.expect(e.do(http.MethodPut, "/api/tags/"+bills.ID, alice, map[string]string{"name": "TRAVEL"}), http.StatusConflict, nil)
	e.expect(e.do(http.MethodPut, "/api/tags/"+bills.ID, alice, map[string]string{"name": "invoices", "color": "purple"}), http.StatusOK, nil) // its own name
	if got := subjectsOf(e.list(alice, tagged)); got != "Invoice 42" {
		t.Errorf("tagged after renaming = %q", got)
	}

	// Taking the tag off, and putting it back
	e.expect(e.do(http.MethodDelete, "/api/emails/"+invoice.ID+"/tags/"+bills.ID, alice, nil), http.StatusOK, nil)
	if n := len(e.list(alice, tagged)); n != 0 {
		t.Errorf("tagged after untagging = %d messages", n)
	}
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/tags/"+bills.ID, alice, nil), http.StatusOK, nil)

	// Deleting a tag takes it off its messages and leaves the mail alone
	e.expect(e.do(http.MethodDelete, "/api/tags/"+bills.ID, alice, nil), http.StatusNoContent, nil)
	e.expect(e.do(http.MethodGet, "/api/emails/"+invoice.ID, alice, nil), http.StatusOK, &one)
	if len(one.Tags) != 0 {
		t.Errorf("message tags after deleting the tag = %v", one.Tags)
	}
	e.expect(e.do(http.MethodPost, "/api/emails/"+invoice.ID+"/tags/"+bills.ID, alice, nil), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodGet, "/api/tags", alice, nil), http.StatusOK, &list)
	if len(list) != 1 || list[0].Name != "Travel" {
		t.Errorf("alice's tags after deleting one = %+v", list)
	}
}

// Deleting a message or an account takes its favorites and tags with it
func TestMarksAreCleanedUp(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.expect(e.deliver(d, "alice@team.example", "Gone soon"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "alice@team.example", "Stays"), http.StatusAccepted, nil)
	mail := e.list(alice, "")
	work := e.newTag(alice, "Work", "")
	for _, m := range mail {
		e.expect(e.do(http.MethodPost, "/api/emails/"+m.ID+"/favorite", alice, nil), http.StatusOK, nil)
		e.expect(e.do(http.MethodPost, "/api/emails/"+m.ID+"/tags/"+work.ID, alice, nil), http.StatusOK, nil)
	}
	count := func(table string) int {
		t.Helper()
		var n int
		if err := e.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("email_favorites") != 2 || count("email_tags") != 2 {
		t.Fatalf("marks = %d favorites, %d tags", count("email_favorites"), count("email_tags"))
	}

	var gone string
	for _, m := range mail {
		if m.Subject == "Gone soon" {
			gone = m.ID
		}
	}
	e.expect(e.do(http.MethodDelete, "/api/emails/"+gone+"/permanent", alice, nil), http.StatusOK, nil)
	if count("email_favorites") != 1 || count("email_tags") != 1 {
		t.Errorf("after deleting a message: %d favorites, %d tags", count("email_favorites"), count("email_tags"))
	}

	e.expect(e.do(http.MethodDelete, "/api/admin/users/"+aliceUser.ID, admin, nil), http.StatusNoContent, nil)
	if count("email_favorites") != 0 || count("email_tags") != 0 || count("tags") != 0 {
		t.Errorf("after deleting the account: %d favorites, %d message tags, %d tags",
			count("email_favorites"), count("email_tags"), count("tags"))
	}
}

// Agents organize mail with favorites and tags within their scopes
func TestAgentFavoritesAndTags(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.expect(e.deliver(d, "alice@team.example", "Invoice 42"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "alice@team.example", "Hello"), http.StatusAccepted, nil)
	var id string
	for _, m := range e.list(alice, "") {
		if m.Subject == "Invoice 42" {
			id = m.ID
		}
	}
	travel := e.newTag(alice, "Travel", "teal")

	reader := e.newToken(alice, apitoken.ScopeRead)
	organizer := e.newToken(alice, apitoken.ScopeRead, apitoken.ScopeModify)

	// REST: reading tags needs mail:read, marking mail needs mail:modify,
	// and renaming or deleting tags is for people
	e.expect(e.do(http.MethodGet, "/api/tags", reader, nil), http.StatusOK, nil)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/emails/" + id + "/favorite"},
		{http.MethodPost, "/api/emails/" + id + "/tags/" + travel.ID},
		{http.MethodPost, "/api/tags"},
	} {
		if rec := e.do(c.method, c.path, reader, map[string]string{"name": "X"}); rec.Code != http.StatusForbidden {
			t.Errorf("read-only token: %s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodPut, "/api/tags/" + travel.ID},
		{http.MethodDelete, "/api/tags/" + travel.ID},
	} {
		if rec := e.do(c.method, c.path, organizer, map[string]string{"name": "X"}); rec.Code != http.StatusForbidden {
			t.Errorf("agent token: %s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	if res := e.callTool(reader, "tag_email", map[string]any{"id": id, "add": []string{"Travel"}}); !res.Result.IsError {
		t.Error("read-only token tagged mail")
	}

	// MCP: tag by name, creating what doesn't exist yet
	res := e.callTool(organizer, "tag_email", map[string]any{"id": id, "add": []string{"travel", "Invoices"}})
	var tagged struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(res.Result.StructuredContent, &tagged); err != nil || res.Result.IsError || strings.Join(tagged.Tags, ",") != "Invoices,Travel" {
		t.Fatalf("tag_email = %s (%v)", res.text(), err)
	}
	if res := e.callTool(organizer, "list_tags", nil); !strings.Contains(res.text(), `"Invoices"`) || !strings.Contains(res.text(), `"Travel"`) {
		t.Errorf("list_tags = %s", res.text())
	}
	// A typo is reported before anything changes
	if res := e.callTool(organizer, "tag_email", map[string]any{"id": id, "add": []string{"Later"}, "remove": []string{"Trvel"}}); !res.Result.IsError {
		t.Error("removing an unknown tag succeeded")
	}
	if res := e.callTool(organizer, "list_tags", nil); strings.Contains(res.text(), "Later") {
		t.Errorf("a refused call still created a tag: %s", res.text())
	}
	if res := e.callTool(organizer, "tag_email", map[string]any{"id": "no-such-message", "add": []string{"Orphan"}}); !res.Result.IsError {
		t.Error("tagging an unknown message succeeded")
	}

	if res := e.callTool(organizer, "update_email", map[string]any{"id": id, "action": "favorite"}); res.Result.IsError {
		t.Fatalf("favorite = %s", res.text())
	}
	e.expect(e.do(http.MethodPost, "/api/emails/"+id+"/archive", organizer, nil), http.StatusOK, nil)

	// Search by tag and by favorite looks in every folder
	var search struct {
		Emails []emailSummary `json:"emails"`
	}
	for _, args := range []map[string]any{
		{"tag": "invoices"},
		{"favorites_only": true},
		{"folder": "archive", "tag": travel.ID},
	} {
		res := e.callTool(reader, "search_emails", args)
		if err := json.Unmarshal(res.Result.StructuredContent, &search); err != nil || len(search.Emails) != 1 {
			t.Fatalf("search %v = %s (%v)", args, res.text(), err)
		}
		if m := search.Emails[0]; m.Subject != "Invoice 42" || !m.Favorite || strings.Join(m.Tags, ",") != "Invoices,Travel" {
			t.Errorf("search %v = %+v", args, m)
		}
	}
	if res := e.callTool(reader, "search_emails", map[string]any{"tag": "Travel", "folder": "inbox"}); !strings.Contains(res.text(), `"total": 0`) {
		t.Errorf("tagged mail in the inbox after archiving = %s", res.text())
	}
	if res := e.callTool(reader, "search_emails", map[string]any{"tag": "Nope"}); !res.Result.IsError {
		t.Error("searching an unknown tag succeeded")
	}
	if res := e.callTool(reader, "read_email", map[string]any{"id": id}); !strings.Contains(res.text(), `"favorite": true`) || !strings.Contains(res.text(), `"Invoices"`) {
		t.Errorf("read_email = %s", res.text())
	}

	res = e.callTool(organizer, "tag_email", map[string]any{"id": id, "remove": []string{"Travel"}})
	if err := json.Unmarshal(res.Result.StructuredContent, &tagged); err != nil || strings.Join(tagged.Tags, ",") != "Invoices" {
		t.Errorf("after removing a tag = %s (%v)", res.text(), err)
	}
}
