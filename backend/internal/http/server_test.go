package http

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/cftoken"
	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/contact"
	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/internal/signature"
	"github.com/hdmavani/MailService/internal/tag"
	"github.com/hdmavani/MailService/internal/templates"
	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/pkg/logger"
)

const testPassword = "correct-horse"

type testEnv struct {
	t        *testing.T
	handler  http.Handler
	users    *user.Repository
	domains  *domain.Repository
	mailRoot string
	srv      *Server
	db       *db.DB
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()

	cfg := &config.Config{
		Storage:  config.StorageConfig{Root: filepath.Join(dir, "mailstore"), MaxSizeBytes: 1 << 20},
		Security: config.SecurityConfig{CloudflareIPs: []string{"192.0.2.0/24"}, TimestampSkewSecs: 300},
		Auth:     config.AuthConfig{JWTSecret: "test-secret"},
	}

	database, err := db.New("sqlite", "file:"+filepath.Join(dir, "test.db")+"?mode=rwc")
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	ipChecker, err := security.NewCloudflareIPChecker(cfg.Security.CloudflareIPs, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Stands in for the dashboard: answers every path it is handed
	web := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("dashboard " + r.URL.Path))
	})

	users := user.NewRepository(database)
	users.SetSealer(testSealer(t)) // authenticator secrets, encrypted as on a server
	// Secrets are encrypted at rest in tests, as on an installed server
	domains := domain.NewRepository(database)
	domains.SetSealer(testSealer(t))
	tokens := apitoken.NewRepository(database)
	srv := New(cfg, logger.New("ERROR"),
		email.NewRepository(database.DB), users, domains,
		settings.NewRepository(database), mailbox.NewRepository(database), templates.NewRepository(database), tag.NewRepository(database), contact.NewRepository(database), signature.NewRepository(database), filter.NewBlocklist(database),
		tokens, cftoken.NewStore(database, testSealer(t)), auth.NewService(users, tokens, cfg),
		mailstore.New(cfg.Storage.Root), ipChecker, security.NewHMACVerifier(300), web)
	srv.SetRules(filter.NewRuleStore(database))
	srv.SetServerBlocks(filter.NewServerBlocks(database))

	return &testEnv{t: t, handler: srv.Routes(), users: users, domains: domains, mailRoot: cfg.Storage.Root, srv: srv, db: database}
}

func (e *testEnv) do(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			e.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) login(username, password string) string {
	e.t.Helper()
	var res struct {
		Token string `json:"token"`
	}
	e.expect(e.do(http.MethodPost, "/api/login", "", map[string]string{"username": username, "password": password}), http.StatusOK, &res)
	return res.Token
}

// account creates a user directly in the database and signs in as them
func (e *testEnv) account(username, role string) (string, *user.User) {
	e.t.Helper()
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		e.t.Fatal(err)
	}
	u := &user.User{Username: username, PasswordHash: hash, Role: role, Status: user.StatusActive}
	if err := e.users.Create(context.Background(), u); err != nil {
		e.t.Fatalf("creating %s: %v", username, err)
	}
	return e.login(username, testPassword), u
}

// expect fails the test unless rec has the wanted status, then decodes the body into v
func (e *testEnv) expect(rec *httptest.ResponseRecorder, want int, v any) {
	e.t.Helper()
	if rec.Code != want {
		e.t.Fatalf("status = %d, want %d (body: %s)", rec.Code, want, strings.TrimSpace(rec.Body.String()))
	}
	if v != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			e.t.Fatalf("decoding response: %v", err)
		}
	}
}

// addDomain configures a domain; token must be an admin's
func (e *testEnv) addDomain(token, name string) domain.Domain {
	e.t.Helper()
	var d domain.Domain
	e.expect(e.do(http.MethodPost, "/api/domains", token, map[string]string{"name": name}), http.StatusCreated, &d)
	return d
}

// assign gives a user an address; token must be an admin's
func (e *testEnv) assign(token string, u *user.User, address string) {
	e.t.Helper()
	e.expect(e.do(http.MethodPost, "/api/admin/users/"+u.ID+"/mailboxes", token, map[string]string{"address": address}), http.StatusOK, nil)
}

// deliver posts a signed message to the inbound API the way the Cloudflare worker does
func (e *testEnv) deliver(d domain.Domain, mailbox, subject string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.deliverBody(d, mailbox, subject, "Hello.")
}

func (e *testEnv) deliverBody(d domain.Domain, mailbox, subject, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	raw := "From: sender@example.org\r\nTo: " + mailbox + "\r\nSubject: " + subject +
		"\r\nMessage-ID: <" + strconv.FormatInt(time.Now().UnixNano(), 10) + "@example.org>\r\n\r\n" + body + "\r\n"
	return e.deliverRaw(d, mailbox, raw)
}

// deliverRaw posts a whole message, headers and all, as the worker would
func (e *testEnv) deliverRaw(d domain.Domain, mailbox, raw string) *httptest.ResponseRecorder {
	e.t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(d.HMACSecret))
	mac.Write([]byte(ts + "\n" + raw))

	req := httptest.NewRequest(http.MethodPost, "/api/inbound/email", strings.NewReader(raw))
	req.Header.Set("Content-Type", "message/rfc822")
	req.Header.Set("X-Mail-Domain", d.Name)
	req.Header.Set("X-Mailbox", mailbox)
	req.Header.Set("X-Mail-Timestamp", ts)
	req.Header.Set("X-Mail-Signature", hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) list(token, query string) []email.Email {
	e.t.Helper()
	var res struct {
		Emails []email.Email `json:"emails"`
	}
	e.expect(e.do(http.MethodGet, "/api/emails"+query, token, nil), http.StatusOK, &res)
	return res.Emails
}

func TestUsersOnlySeeTheirOwnMailboxes(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)

	// Two people on one domain, plus an address nobody holds
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")
	e.expect(e.deliver(d, "alice@team.example", "For Alice"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "bob@team.example", "For Bob"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "sales@team.example", "For no one"), http.StatusAccepted, nil)

	aliceInbox := e.list(alice, "")
	if len(aliceInbox) != 1 || aliceInbox[0].Subject != "For Alice" {
		t.Fatalf("alice's inbox = %+v, want only her message", aliceInbox)
	}
	bobInbox := e.list(bob, "")
	if len(bobInbox) != 1 || bobInbox[0].Subject != "For Bob" {
		t.Fatalf("bob's inbox = %+v, want only his message", bobInbox)
	}
	bobMail := bobInbox[0].ID

	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/api/emails/" + bobMail},
		{http.MethodGet, "/api/emails/" + bobMail + "/raw"},
		{http.MethodPost, "/api/emails/" + bobMail + "/read"},
		{http.MethodPost, "/api/emails/" + bobMail + "/archive"},
		{http.MethodDelete, "/api/emails/" + bobMail},
		{http.MethodDelete, "/api/emails/" + bobMail + "/permanent"},
	} {
		if rec := e.do(tc.method, tc.path, alice, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as alice = %d, want 404", tc.method, tc.path, rec.Code)
		}
	}

	// An admin's owner filter means nothing to anyone else
	if got := e.list(alice, "?owner="+bobUser.ID); len(got) != 1 || got[0].Subject != "For Alice" {
		t.Errorf("alice filtering by bob's account saw %+v", got)
	}

	// Users see the domains they have addresses on, without secrets
	var domains []domainView
	e.expect(e.do(http.MethodGet, "/api/domains", alice, nil), http.StatusOK, &domains)
	if len(domains) != 1 || domains[0].Name != "team.example" || domains[0].HMACSecret != "" {
		t.Errorf("alice's domains = %+v, want team.example without its secret", domains)
	}

	for _, from := range []string{"bob@team.example", "sales@team.example", "Alice <BOB@Team.Example>"} {
		send := map[string]string{"from": from, "to": "x@example.org", "subject": "hi", "body": "hi"}
		if rec := e.do(http.MethodPost, "/api/emails/send", alice, send); rec.Code != http.StatusForbidden {
			t.Errorf("alice sending as %s = %d, want 403", from, rec.Code)
		}
	}

	// Bob's message survived everything alice tried
	e.expect(e.do(http.MethodGet, "/api/emails/"+bobMail, bob, nil), http.StatusOK, nil)

	var me meResponse
	e.expect(e.do(http.MethodGet, "/api/me", alice, nil), http.StatusOK, &me)
	if len(me.Mailboxes) != 1 || me.Mailboxes[0].Address != "alice@team.example" {
		t.Errorf("alice's addresses = %+v", me.Mailboxes)
	}
}

func TestAdminReadsEveryMailbox(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	_, aliceUser := e.account("alice", user.RoleUser)
	_, bobUser := e.account("bob", user.RoleUser)

	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")
	e.expect(e.deliver(d, "alice@team.example", "For Alice"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "bob@team.example", "For Bob"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "sales@team.example", "For no one"), http.StatusAccepted, nil)

	all := e.list(admin, "")
	if len(all) != 3 {
		t.Fatalf("admin's inbox has %d messages, want all 3", len(all))
	}
	for _, m := range all {
		e.expect(e.do(http.MethodGet, "/api/emails/"+m.ID, admin, nil), http.StatusOK, nil)
		e.expect(e.do(http.MethodGet, "/api/emails/"+m.ID+"/raw", admin, nil), http.StatusOK, nil)
	}

	if got := e.list(admin, "?owner="+bobUser.ID); len(got) != 1 || got[0].Subject != "For Bob" {
		t.Errorf("admin filtering by bob = %+v, want bob's message", got)
	}

	// Admins may send as any address on a configured domain, but not others
	if rec := e.saveDraft(admin, map[string]string{"from": "sales@team.example", "subject": "x"}); rec.Code != http.StatusAccepted {
		t.Errorf("admin draft as an unassigned address = %d, want 202", rec.Code)
	}
	if rec := e.saveDraft(admin, map[string]string{"from": "me@elsewhere.example", "subject": "x"}); rec.Code != http.StatusForbidden {
		t.Errorf("admin draft from an unknown domain = %d, want 403", rec.Code)
	}
}

func TestAssigningAnAddressClaimsOnlyUnassignedMail(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	carol, carolUser := e.account("carol", user.RoleUser)
	dave, daveUser := e.account("dave", user.RoleUser)
	d := e.addDomain(admin, "shop.example")

	// Mail that arrived before anyone held the address goes to its first holder
	e.expect(e.deliver(d, "Help@shop.example", "Before"), http.StatusAccepted, nil)
	if n := len(e.list(carol, "")); n != 0 {
		t.Fatalf("carol sees %d messages before getting the address", n)
	}
	e.assign(admin, carolUser, "help@SHOP.example")
	if n := len(e.list(carol, "")); n != 1 {
		t.Errorf("carol sees %d messages after getting the address, want 1", n)
	}

	// Handing the address on keeps carol's mail with carol
	e.expect(e.do(http.MethodDelete, "/api/admin/mailboxes/help@shop.example", admin, nil), http.StatusNoContent, nil)
	e.assign(admin, daveUser, "help@shop.example")
	e.expect(e.deliver(d, "help@shop.example", "After"), http.StatusAccepted, nil)
	if got := e.list(dave, ""); len(got) != 1 || got[0].Subject != "After" {
		t.Errorf("dave's inbox = %+v, want only the new message", got)
	}
	if got := e.list(carol, ""); len(got) != 1 || got[0].Subject != "Before" {
		t.Errorf("carol's inbox = %+v, want only the old message", got)
	}

	for name, c := range map[string]struct {
		address string
		want    int
	}{
		"malformed":      {"not an address", http.StatusBadRequest},
		"display name":   {"Help <x@shop.example>", http.StatusBadRequest},
		"unknown domain": {"x@nowhere.example", http.StatusBadRequest},
		"already taken":  {"HELP@shop.example", http.StatusConflict},
	} {
		rec := e.do(http.MethodPost, "/api/admin/users/"+carolUser.ID+"/mailboxes", admin, map[string]string{"address": c.address})
		if rec.Code != c.want {
			t.Errorf("%s = %d, want %d", name, rec.Code, c.want)
		}
	}
	if rec := e.do(http.MethodDelete, "/api/admin/mailboxes/nobody@shop.example", admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("removing an unassigned address = %d, want 404", rec.Code)
	}
}

func TestFolders(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	token, carol := e.account("carol", user.RoleUser)
	d := e.addDomain(admin, "carol.example")
	e.assign(admin, carol, "me@carol.example")
	e.expect(e.deliver(d, "me@carol.example", "Quarterly report"), http.StatusAccepted, nil)
	id := e.list(token, "")[0].ID

	e.expect(e.do(http.MethodPost, "/api/emails/"+id+"/archive", token, nil), http.StatusOK, nil)
	if n := len(e.list(token, "")); n != 0 {
		t.Errorf("inbox after archiving has %d messages, want 0", n)
	}
	archived := e.list(token, "?folder=archive")
	if len(archived) != 1 || archived[0].Mailbox != "me@carol.example" {
		t.Fatalf("archive = %+v, want the message with its mailbox intact", archived)
	}
	// "all" is every folder but the trash
	if n := len(e.list(token, "?folder=all")); n != 1 {
		t.Errorf("all mail has %d messages with one archived, want 1", n)
	}

	e.expect(e.do(http.MethodPost, "/api/emails/"+id+"/restore", token, nil), http.StatusOK, nil)
	if n := len(e.list(token, "")); n != 1 {
		t.Errorf("inbox after restoring has %d messages, want 1", n)
	}

	e.expect(e.do(http.MethodDelete, "/api/emails/"+id, token, nil), http.StatusOK, nil)
	if n := len(e.list(token, "")); n != 0 {
		t.Errorf("inbox after deleting has %d messages, want 0", n)
	}
	if n := len(e.list(token, "?folder=trash")); n != 1 {
		t.Errorf("trash has %d messages, want 1", n)
	}
	if n := len(e.list(token, "?folder=all")); n != 0 {
		t.Errorf("all mail has %d messages with one in the trash, want 0", n)
	}

	if rec := e.do(http.MethodGet, "/api/emails?folder=junk", token, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown folder = %d, want 400", rec.Code)
	}
}

func TestOperatorAPIRequiresAdmin(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	customer, dave := e.account("dave", user.RoleUser)
	d := e.addDomain(admin, "ops.example")

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/admin/users", nil},
		{http.MethodGet, "/api/settings", nil},
		{http.MethodPost, "/api/domains", map[string]string{"name": "mine.example"}},
		{http.MethodPut, "/api/domains/" + d.ID, map[string]string{"hmac_secret": "stolen"}},
		{http.MethodDelete, "/api/domains/" + d.ID, nil},
		{http.MethodPost, "/api/admin/users/" + dave.ID + "/mailboxes", map[string]string{"address": "boss@ops.example"}},
		{http.MethodDelete, "/api/admin/mailboxes/boss@ops.example", nil},
	} {
		if rec := e.do(tc.method, tc.path, customer, tc.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as customer = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
	if rec := e.do(http.MethodGet, "/api/admin/users", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/admin/users without token = %d, want 401", rec.Code)
	}

	// A user without addresses sees no domains at all
	var domains []domainView
	e.expect(e.do(http.MethodGet, "/api/domains", customer, nil), http.StatusOK, &domains)
	if len(domains) != 0 {
		t.Errorf("user without addresses sees %d domains", len(domains))
	}
}

func TestAdminManagesAccounts(t *testing.T) {
	e := newTestEnv(t)
	admin, root := e.account("root", user.RoleAdmin)
	customer, dave := e.account("dave", user.RoleUser)
	d := e.addDomain(admin, "erin.example")

	var erin adminUser
	e.expect(e.do(http.MethodPost, "/api/admin/users", admin,
		map[string]any{"username": " Erin ", "password": "long-enough", "mailboxes": []string{" Erin@Erin.example "}}),
		http.StatusCreated, &erin)
	if erin.Username != "erin" || erin.Role != user.RoleUser || len(erin.Mailboxes) != 1 || erin.Mailboxes[0] != "erin@erin.example" {
		t.Errorf("created %+v, want erin/user with erin@erin.example", erin)
	}

	for name, body := range map[string]map[string]any{
		"duplicate username": {"username": "ERIN", "password": "long-enough"},
		"short password":     {"username": "frank", "password": "short"},
		"bad username":       {"username": "a/b", "password": "long-enough"},
		"taken address":      {"username": "frank", "password": "long-enough", "mailboxes": []string{"erin@erin.example"}},
		"unknown domain":     {"username": "frank", "password": "long-enough", "mailboxes": []string{"f@nowhere.example"}},
	} {
		if rec := e.do(http.MethodPost, "/api/admin/users", admin, body); rec.Code < 400 || rec.Code > 409 {
			t.Errorf("%s: status %d, want a 4xx rejection", name, rec.Code)
		}
	}
	if _, err := e.users.GetByUsername(context.Background(), "frank"); err == nil {
		t.Errorf("a rejected request still created frank")
	}

	// Operators can't lock themselves out
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"self demote":  e.do(http.MethodPatch, "/api/admin/users/"+root.ID, admin, map[string]string{"role": "user"}),
		"self suspend": e.do(http.MethodPatch, "/api/admin/users/"+root.ID, admin, map[string]string{"status": "suspended"}),
		"self delete":  e.do(http.MethodDelete, "/api/admin/users/"+root.ID, admin, nil),
	} {
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, rec.Code)
		}
	}

	// Suspension ends an existing session at once and blocks new sign-ins
	erinToken := e.login("erin", "long-enough")
	e.expect(e.do(http.MethodGet, "/api/me", erinToken, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodPatch, "/api/admin/users/"+erin.ID, admin, map[string]string{"status": "suspended"}), http.StatusOK, nil)
	if rec := e.do(http.MethodGet, "/api/me", erinToken, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("suspended account's token = %d, want 401", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/login", "", map[string]string{"username": "erin", "password": "long-enough"}); rec.Code != http.StatusForbidden {
		t.Errorf("suspended account signing in = %d, want 403", rec.Code)
	}

	// Password resets and role changes take effect immediately
	e.expect(e.do(http.MethodPost, "/api/admin/users/"+dave.ID+"/password", admin, map[string]string{"password": "new-password"}), http.StatusNoContent, nil)
	if rec := e.do(http.MethodGet, "/api/me", customer, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("dave's token from before the reset = %d, want 401", rec.Code)
	}
	customer = e.login("dave", "new-password")
	e.expect(e.do(http.MethodPatch, "/api/admin/users/"+dave.ID, admin, map[string]string{"role": "admin"}), http.StatusOK, nil)
	e.expect(e.do(http.MethodGet, "/api/admin/users", customer, nil), http.StatusOK, nil)

	// Deleting an account frees its address; its mail stays readable by admins
	e.expect(e.deliver(d, "erin@erin.example", "Kept"), http.StatusAccepted, nil)
	e.expect(e.do(http.MethodDelete, "/api/admin/users/"+erin.ID, admin, nil), http.StatusNoContent, nil)
	var users []adminUser
	e.expect(e.do(http.MethodGet, "/api/admin/users", admin, nil), http.StatusOK, &users)
	for _, u := range users {
		if u.Username == "erin" {
			t.Errorf("deleted account is still listed")
		}
	}
	if got := e.list(admin, ""); len(got) != 1 || got[0].Subject != "Kept" {
		t.Errorf("admin's inbox after deleting erin = %+v", got)
	}
	// Whoever gets erin's address next doesn't inherit her mail
	gusToken, gus := e.account("gus", user.RoleUser)
	e.assign(admin, gus, "erin@erin.example")
	if got := e.list(gusToken, ""); len(got) != 0 {
		t.Errorf("new holder of a deleted account's address sees %+v", got)
	}
}

func TestDomainNamesAreValidatedAndUnique(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	_, hank := e.account("hank", user.RoleUser)

	for _, name := range []string{"../etc", "a/b.example", "nodot", "has space.example", "x@y.example"} {
		if rec := e.do(http.MethodPost, "/api/domains", admin, map[string]string{"name": name}); rec.Code != http.StatusBadRequest {
			t.Errorf("domain %q = %d, want 400", name, rec.Code)
		}
	}

	d := e.addDomain(admin, "Taken.Example")
	if d.Name != "taken.example" {
		t.Errorf("stored name = %q, want it lowercased", d.Name)
	}

	// Admin-chosen HMAC secrets must be long enough to resist guessing
	short := map[string]string{"name": "short.example", "hmac_secret": "tooshort"}
	if rec := e.do(http.MethodPost, "/api/domains", admin, short); rec.Code != http.StatusBadRequest {
		t.Errorf("creating with a short secret = %d, want 400", rec.Code)
	}
	if rec := e.do(http.MethodPut, "/api/domains/"+d.ID, admin, map[string]string{"hmac_secret": "tooshort"}); rec.Code != http.StatusBadRequest {
		t.Errorf("updating to a short secret = %d, want 400", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/domains", admin, map[string]string{"name": "TAKEN.example"}); rec.Code != http.StatusConflict {
		t.Errorf("registering a domain twice = %d, want 409", rec.Code)
	}

	// Deleting a domain unassigns its addresses; it can be added again
	e.assign(admin, hank, "hank@taken.example")
	e.expect(e.do(http.MethodDelete, "/api/domains/"+d.ID, admin, nil), http.StatusOK, nil)
	var me meResponse
	e.expect(e.do(http.MethodGet, "/api/me", e.login("hank", testPassword), nil), http.StatusOK, &me)
	if len(me.Mailboxes) != 0 {
		t.Errorf("hank keeps %d addresses on a deleted domain", len(me.Mailboxes))
	}
	e.addDomain(admin, "taken.example")
}

func TestInboundRejectsMailboxesOutsideTheDomain(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	d := e.addDomain(admin, "safe.example")

	for _, mailbox := range []string{"../../../tmp/evil", "boss@other.example", "x@safe.example/../../etc", "../../etc/x@safe.example", "@safe.example"} {
		if rec := e.deliver(d, mailbox, "Sneaky"); rec.Code != http.StatusBadRequest {
			t.Errorf("mailbox %q = %d, want 400", mailbox, rec.Code)
		}
	}
	if n := len(e.list(admin, "")); n != 0 {
		t.Errorf("%d sneaky messages were stored", n)
	}
}

func (e *testEnv) saveDraft(token string, fields map[string]string) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for k, v := range fields {
		form.WriteField(k, v)
	}
	form.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/emails/draft", &buf)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func TestDraftsStayInTheirFolderAndAccount(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")

	e.expect(e.saveDraft(alice, map[string]string{"from": "Alice <alice@team.example>", "to": "x@example.org", "subject": "Plan", "body": "<p>wip</p>"}), http.StatusAccepted, nil)
	if n := len(e.list(alice, "?folder=drafts")); n != 1 {
		t.Errorf("drafts folder has %d messages, want 1", n)
	}
	if n := len(e.list(alice, "")); n != 0 {
		t.Errorf("inbox shows %d drafts, want 0", n)
	}
	if n := len(e.list(bob, "?folder=drafts")); n != 0 {
		t.Errorf("bob sees %d of alice's drafts", n)
	}

	if rec := e.saveDraft(alice, map[string]string{"from": "bob@team.example", "subject": "x"}); rec.Code != http.StatusForbidden {
		t.Errorf("draft as bob's address = %d, want 403", rec.Code)
	}
	if rec := e.saveDraft(alice, map[string]string{"from": "alice@team.example", "subject": "x\r\nBcc: v@example.org"}); rec.Code != http.StatusBadRequest {
		t.Errorf("draft with header injection = %d, want 400", rec.Code)
	}
}

func TestSendRejectsLineBreaksInReferences(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	token, lee := e.account("lee", user.RoleUser)
	e.addDomain(admin, "lee.example")
	e.assign(admin, lee, "me@lee.example")

	rec := e.do(http.MethodPost, "/api/emails/send", token, map[string]any{
		"from": "me@lee.example", "to": "x@example.org", "subject": "hi", "body": "hi",
		"references": []string{"<a@example.org>\r\nBcc: victim@example.org"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("references with a line break = %d, want 400", rec.Code)
	}
}

func TestTemplatesBelongToTheirAccount(t *testing.T) {
	e := newTestEnv(t)
	alice, _ := e.account("alice", user.RoleUser)
	bob, _ := e.account("bob", user.RoleUser)

	var created templates.Template
	e.expect(e.do(http.MethodPost, "/api/templates", alice, map[string]string{"name": "  Welcome  ", "subject": "Hello", "body": "<p>Hi there</p>"}), http.StatusCreated, &created)
	if created.Name != "Welcome" {
		t.Errorf("name = %q, want it trimmed to Welcome", created.Name)
	}

	var list []templates.Template
	e.expect(e.do(http.MethodGet, "/api/templates", alice, nil), http.StatusOK, &list)
	if len(list) != 1 || list[0].Body != "<p>Hi there</p>" {
		t.Errorf("alice's templates = %+v, want the one she saved", list)
	}
	e.expect(e.do(http.MethodGet, "/api/templates", bob, nil), http.StatusOK, &list)
	if len(list) != 0 {
		t.Errorf("bob sees %d of alice's templates", len(list))
	}

	// Another account's template looks like it doesn't exist
	path := "/api/templates/" + created.ID
	if rec := e.do(http.MethodPut, path, bob, map[string]string{"name": "Mine now"}); rec.Code != http.StatusNotFound {
		t.Errorf("bob editing alice's template = %d, want 404", rec.Code)
	}
	if rec := e.do(http.MethodDelete, path, bob, nil); rec.Code != http.StatusNotFound {
		t.Errorf("bob deleting alice's template = %d, want 404", rec.Code)
	}

	var updated templates.Template
	e.expect(e.do(http.MethodPut, path, alice, map[string]string{"name": "Welcome", "subject": "Hello again", "body": "<p>Hi</p>"}), http.StatusOK, &updated)
	if updated.Subject != "Hello again" || updated.Body != "<p>Hi</p>" {
		t.Errorf("updated template = %+v", updated)
	}

	for name, body := range map[string]map[string]string{
		"blank name":         {"name": "  ", "subject": "x"},
		"subject line break": {"name": "x", "subject": "Hi\r\nBcc: v@example.org"},
		"body too long":      {"name": "x", "body": strings.Repeat("a", templates.MaxBodyBytes+1)},
	} {
		if rec := e.do(http.MethodPost, "/api/templates", alice, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, rec.Code)
		}
	}

	e.expect(e.do(http.MethodDelete, path, alice, nil), http.StatusNoContent, nil)
	e.expect(e.do(http.MethodGet, "/api/templates", alice, nil), http.StatusOK, &list)
	if len(list) != 0 {
		t.Errorf("template still listed after delete")
	}
}

// closedPort returns a loopback port nothing is listening on
func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestFailedSendIsNotShownAsSent(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	d := e.addDomain(admin, "ops.example")
	e.expect(e.do(http.MethodPut, "/api/domains/"+d.ID, admin, map[string]any{
		"outbound_provider": "smtp",
		"outbound_config":   map[string]any{"smtp_host": "127.0.0.1", "smtp_port": closedPort(t)},
	}), http.StatusOK, nil)

	rec := e.do(http.MethodPost, "/api/emails/send", admin, map[string]any{
		"from": "Ops Team <me@ops.example>", "to": []string{"Bob <b@example.org>", "c@example.org"},
		"cc": "d@example.org", "subject": "hi", "body": "hi",
	})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("send through an unreachable relay = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}

	sent := e.list(admin, "?folder=sent")
	if len(sent) != 1 {
		t.Fatalf("sent folder has %d messages, want the failed one", len(sent))
	}
	flags := strings.Join(sent[0].Flags, ",")
	if !strings.Contains(flags, "failed") || strings.Contains(flags, "sent") || strings.Contains(flags, "sending") {
		t.Errorf("failed message has flags %q", flags)
	}
	if sent[0].Sender != "Ops Team <me@ops.example>" {
		t.Errorf("sender recorded as %q", sent[0].Sender)
	}
	if got := strings.Join(sent[0].Recipients, "|"); got != "Bob <b@example.org>|c@example.org|d@example.org" {
		t.Errorf("recipients recorded as %q", got)
	}
}

func TestSendValidatesAddresses(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	token, lee := e.account("lee", user.RoleUser)
	_, kim := e.account("kim", user.RoleUser)
	e.addDomain(admin, "lee.example")
	e.addDomain(admin, "kim.example")
	e.assign(admin, lee, "me@lee.example")
	e.assign(admin, kim, "ceo@kim.example")

	for name, c := range map[string]struct {
		body map[string]any
		want int
	}{
		"malformed recipient":         {map[string]any{"from": "me@lee.example", "to": "not an address", "body": "x"}, http.StatusBadRequest},
		"no recipient":                {map[string]any{"from": "me@lee.example", "to": "", "body": "x"}, http.StatusBadRequest},
		"malformed sender":            {map[string]any{"from": "me@@lee.example", "to": "x@example.org", "body": "x"}, http.StatusBadRequest},
		"line break in bcc":           {map[string]any{"from": "me@lee.example", "to": "x@example.org", "bcc": "y@example.org\r\nX: y", "body": "x"}, http.StatusBadRequest},
		"named sender, other account": {map[string]any{"from": "Lee <ceo@kim.example>", "to": "x@example.org", "body": "x"}, http.StatusForbidden},
	} {
		if rec := e.do(http.MethodPost, "/api/emails/send", token, c.body); rec.Code != c.want {
			t.Errorf("%s = %d, want %d (body: %s)", name, rec.Code, c.want, strings.TrimSpace(rec.Body.String()))
		}
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	e := newTestEnv(t)
	e.account("ann", user.RoleUser)
	e.account("bob", user.RoleUser)

	attempt := func(username, password string) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/login", "", map[string]string{"username": username, "password": password})
	}

	for i := 0; i < 10; i++ {
		if rec := attempt("ann", "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password #%d = %d, want 401", i+1, rec.Code)
		}
	}
	rec := attempt("Ann", testPassword)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("sign-in after 10 failures = %d (Retry-After %q), want 429", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := attempt("bob", testPassword); rec.Code != http.StatusOK {
		t.Errorf("another account is locked out too: %d", rec.Code)
	}
}

// colleagues sets up a domain with no relay and two people on it
func colleagues(t *testing.T) (e *testEnv, admin, alice, bob string, d domain.Domain) {
	e = newTestEnv(t)
	admin, _ = e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	_, carolUser := e.account("carol", user.RoleUser)
	d = e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")
	e.assign(admin, carolUser, "carol@team.example")
	return e, admin, alice, bob, d
}

func TestInternalMailGoesStraightToInboxes(t *testing.T) {
	e, admin, alice, bob, _ := colleagues(t)
	carol := e.login("carol", testPassword)

	// No relay is configured, yet mail between colleagues still works
	var res map[string]any
	e.expect(e.do(http.MethodPost, "/api/emails/send", alice, map[string]any{
		"from": "Alice <alice@team.example>", "to": "Bob <BOB@team.example>",
		"cc": "sales@team.example", "bcc": "carol@team.example", "subject": "Lunch?", "body": "Noon?",
	}), http.StatusOK, &res)
	if res["local"] != float64(3) || res["relayed"] != float64(0) {
		t.Errorf("response = %+v, want 3 local and 0 relayed", res)
	}

	inbox := e.list(bob, "")
	if len(inbox) != 1 {
		t.Fatalf("bob's inbox has %d messages, want 1", len(inbox))
	}
	m := inbox[0]
	if m.Subject != "Lunch?" || m.Sender != "Alice <alice@team.example>" || m.Mailbox != "bob@team.example" || len(m.Flags) != 0 {
		t.Errorf("bob received %+v, want an unread message from alice", m)
	}

	// Blind copies arrive without revealing who else got one
	if n := len(e.list(carol, "")); n != 1 {
		t.Errorf("carol (bcc) has %d messages, want 1", n)
	}
	raw := e.do(http.MethodGet, "/api/emails/"+m.ID+"/raw", bob, nil).Body.String()
	if strings.Contains(strings.ToLower(raw), "carol@") || !strings.Contains(raw, "Noon?") {
		t.Errorf("bob's copy leaks the bcc or lost the body:\n%s", raw)
	}

	// An address nobody holds still gets it, for admins to see
	found := false
	for _, m := range e.list(admin, "") {
		found = found || m.Mailbox == "sales@team.example"
	}
	if !found {
		t.Errorf("admin doesn't see the copy for the unassigned address")
	}

	sent := e.list(alice, "?folder=sent")
	if len(sent) != 1 || !strings.Contains(strings.Join(sent[0].Flags, ","), "sent") {
		t.Errorf("alice's sent folder = %+v, want the message marked sent", sent)
	}
	if n := len(e.list(alice, "")); n != 0 {
		t.Errorf("alice's own inbox has %d messages, want 0", n)
	}
}

func TestOutsideRecipientsNeedARelay(t *testing.T) {
	e, _, alice, bob, _ := colleagues(t)

	rec := e.do(http.MethodPost, "/api/emails/send", alice, map[string]any{
		"from": "alice@team.example", "to": []string{"bob@team.example", "client@example.org"}, "subject": "x", "body": "x",
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "client@example.org") {
		t.Errorf("outside recipient without a relay = %d %q, want 400 naming the address", rec.Code, rec.Body.String())
	}
	// Refused before anything was stored or delivered
	if n := len(e.list(bob, "")); n != 0 {
		t.Errorf("bob received %d messages from a refused send", n)
	}
	if n := len(e.list(alice, "?folder=sent")); n != 0 {
		t.Errorf("refused send left %d messages in sent", n)
	}
}

func TestRelayFailureStillDeliversInternally(t *testing.T) {
	e, admin, alice, bob, d := colleagues(t)
	e.expect(e.do(http.MethodPut, "/api/domains/"+d.ID, admin, map[string]any{
		"outbound_provider": "smtp",
		"outbound_config":   map[string]any{"smtp_host": "127.0.0.1", "smtp_port": closedPort(t)},
	}), http.StatusOK, nil)

	rec := e.do(http.MethodPost, "/api/emails/send", alice, map[string]any{
		"from": "alice@team.example", "to": []string{"bob@team.example", "client@example.org"}, "subject": "x", "body": "x",
	})
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "Delivered to 1 address on this server") {
		t.Errorf("relay failure = %d %q, want 502 saying the internal copy arrived", rec.Code, rec.Body.String())
	}
	if n := len(e.list(bob, "")); n != 1 {
		t.Errorf("bob has %d messages, want the internal copy", n)
	}
	sent := e.list(alice, "?folder=sent")
	if len(sent) != 1 || !strings.Contains(strings.Join(sent[0].Flags, ","), "failed") {
		t.Errorf("sent = %+v, want it marked failed for the outside recipient", sent)
	}
}

// loginFrom signs in from a client address, as nginx on loopback forwards it
func (e *testEnv) loginFrom(ip, username, password string) *httptest.ResponseRecorder {
	e.t.Helper()
	body := strings.NewReader(`{"username":"` + username + `","password":"` + password + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/login", body)
	req.RemoteAddr = "127.0.0.1:41000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ip)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// Someone guessing at an account blocks only themselves; guesses spread over
// many addresses are still capped per username
func TestFailedLoginsDontLockOutTheOwner(t *testing.T) {
	e := newTestEnv(t)
	e.account("ann", user.RoleUser)

	for i := 0; i < 10; i++ {
		e.loginFrom("203.0.113.9", "ann", "wrong")
	}
	if rec := e.loginFrom("203.0.113.9", "ann", testPassword); rec.Code != http.StatusTooManyRequests {
		t.Errorf("guessing address after 10 failures = %d, want 429", rec.Code)
	}
	if rec := e.loginFrom("198.51.100.7", "ann", testPassword); rec.Code != http.StatusOK {
		t.Errorf("owner from her own address = %d, want 200", rec.Code)
	}

	// 50 failures in all, from addresses that never reach their own limit
	for i := 0; i < 40; i++ {
		e.loginFrom("192.0.2."+strconv.Itoa(10+i/8), "ann", "wrong")
	}
	if rec := e.loginFrom("198.51.100.7", "ann", testPassword); rec.Code != http.StatusTooManyRequests {
		t.Errorf("after 50 failures across addresses = %d, want 429", rec.Code)
	}
}

// A caller can't claim another address with X-Forwarded-For unless the
// request comes through a trusted proxy, which appends the real one
func TestForwardedAddressesComeOnlyFromTrustedProxies(t *testing.T) {
	e := newTestEnv(t)
	e.account("ann", user.RoleUser)

	// Straight to maild, rotating made-up addresses: still one caller
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/login",
			strings.NewReader(`{"username":"ann","password":"wrong"}`))
		req.RemoteAddr = "203.0.113.5:5000"
		req.Header.Set("X-Forwarded-For", "198.51.100."+strconv.Itoa(i))
		e.handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/login",
		strings.NewReader(`{"username":"ann","password":"`+testPassword+`"}`))
	req.RemoteAddr = "203.0.113.5:5000"
	req.Header.Set("X-Forwarded-For", "198.51.100.99")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("made-up forwarded addresses dodged the limit: %d", rec.Code)
	}

	// The inbound API can't be reached by claiming a Cloudflare address
	for name, r := range map[string]struct{ remote, xff string }{
		"direct, forged header":          {"203.0.113.5:5000", "192.0.2.10"},
		"via our proxy, forged leftmost": {"127.0.0.1:41000", "192.0.2.10, 203.0.113.5"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/inbound/email", strings.NewReader("x"))
		req.RemoteAddr = r.remote
		req.Header.Set("X-Forwarded-For", r.xff)
		req.Header.Set("Content-Type", "message/rfc822")
		rec := httptest.NewRecorder()
		e.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: inbound = %d, want 403", name, rec.Code)
		}
	}
}

func TestReadAndUnread(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	token, dana := e.account("dana", user.RoleUser)
	other, _ := e.account("eve", user.RoleUser)
	d := e.addDomain(admin, "dana.example")
	e.assign(admin, dana, "me@dana.example")
	e.expect(e.deliver(d, "me@dana.example", "First"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "me@dana.example", "Second"), http.StatusAccepted, nil)

	unreadCount := func(tok string) int {
		t.Helper()
		var res struct {
			Inbox int `json:"inbox"`
		}
		e.expect(e.do(http.MethodGet, "/api/emails/unread-count", tok, nil), http.StatusOK, &res)
		return res.Inbox
	}
	isRead := func(m email.Email) bool { return slices.Contains(m.Flags, "read") }

	if n := unreadCount(token); n != 2 {
		t.Fatalf("unread count = %d, want 2", n)
	}
	id := e.list(token, "")[0].ID

	e.expect(e.do(http.MethodPost, "/api/emails/"+id+"/read", token, nil), http.StatusOK, nil)
	if n := unreadCount(token); n != 1 {
		t.Errorf("unread count after reading one = %d, want 1", n)
	}
	if got := e.list(token, "?unread=1"); len(got) != 1 || got[0].ID == id || isRead(got[0]) {
		t.Errorf("unread listing = %+v, want only the other message", got)
	}

	// Another account can neither see nor change the flag
	e.expect(e.do(http.MethodDelete, "/api/emails/"+id+"/read", other, nil), http.StatusNotFound, nil)
	if n := unreadCount(other); n != 0 {
		t.Errorf("eve's unread count = %d, want 0", n)
	}

	e.expect(e.do(http.MethodDelete, "/api/emails/"+id+"/read", token, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodDelete, "/api/emails/"+id+"/read", token, nil), http.StatusOK, nil) // idempotent
	if n := unreadCount(token); n != 2 {
		t.Errorf("unread count after marking unread = %d, want 2", n)
	}
	for _, m := range e.list(token, "") {
		if isRead(m) {
			t.Errorf("%q still flagged read: %v", m.Subject, m.Flags)
		}
	}

	// Archived mail leaves the inbox count
	e.expect(e.do(http.MethodPost, "/api/emails/"+id+"/archive", token, nil), http.StatusOK, nil)
	if n := unreadCount(token); n != 1 {
		t.Errorf("unread count after archiving one = %d, want 1", n)
	}
}

func TestAdminUnreadCountLeavesOutOtherAccounts(t *testing.T) {
	e := newTestEnv(t)
	admin, root := e.account("root", user.RoleAdmin)
	_, fay := e.account("fay", user.RoleUser)
	d := e.addDomain(admin, "count.example")
	e.assign(admin, root, "root@count.example")
	e.assign(admin, fay, "fay@count.example")
	e.expect(e.deliver(d, "root@count.example", "Mine"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "sales@count.example", "No one's"), http.StatusAccepted, nil)
	e.expect(e.deliver(d, "fay@count.example", "Fay's"), http.StatusAccepted, nil)

	var res struct {
		Inbox int `json:"inbox"`
	}
	e.expect(e.do(http.MethodGet, "/api/emails/unread-count", admin, nil), http.StatusOK, &res)
	if res.Inbox != 2 {
		t.Errorf("admin unread count = %d, want 2 (own and unassigned, not fay's)", res.Inbox)
	}
	e.expect(e.do(http.MethodGet, "/api/emails/unread-count?owner="+fay.ID, admin, nil), http.StatusOK, &res)
	if res.Inbox != 1 {
		t.Errorf("admin unread count for fay = %d, want 1", res.Inbox)
	}

	// The browser decides from owner_id whether opening a message reads it
	owners := map[string]string{}
	for _, m := range e.list(admin, "") {
		owners[m.Subject] = m.OwnerID
	}
	if owners["Mine"] != root.ID || owners["No one's"] != "" || owners["Fay's"] != fay.ID {
		t.Errorf("owner_id in listing = %v", owners)
	}
}

// A password change must end every session that existed before it: a stolen
// token stops working the moment the owner (or an admin) changes the password.
func TestPasswordChangeRevokesExistingSessions(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	laptop, alice := e.account("alice", user.RoleUser)
	phone := e.login("alice", testPassword)

	// A token from before token versions existed (no "tv" claim) still works,
	// so upgrading doesn't sign everyone out
	legacy, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": alice.ID, "username": "alice", "role": user.RoleUser,
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
	}).SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	e.expect(e.do(http.MethodGet, "/api/me", legacy, nil), http.StatusOK, nil)

	// Alice changes her password on her laptop
	var changed struct {
		Token string `json:"token"`
	}
	e.expect(e.do(http.MethodPost, "/api/user/password", laptop,
		map[string]string{"old_password": testPassword, "new_password": "new-horse-battery"}), http.StatusOK, &changed)
	if changed.Token == "" {
		t.Fatal("password change returned no replacement token")
	}

	for name, token := range map[string]string{"laptop (pre-change)": laptop, "phone": phone, "legacy": legacy} {
		if rec := e.do(http.MethodGet, "/api/me", token, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s token after password change = %d, want 401", name, rec.Code)
		}
	}
	e.expect(e.do(http.MethodGet, "/api/me", changed.Token, nil), http.StatusOK, nil)

	// An admin reset revokes everything alice holds, but not the admin's own session
	fresh := e.login("alice", "new-horse-battery")
	e.expect(e.do(http.MethodPost, "/api/admin/users/"+alice.ID+"/password", admin,
		map[string]string{"password": "reset-by-admin-1"}), http.StatusNoContent, nil)
	for name, token := range map[string]string{"replacement": changed.Token, "fresh login": fresh} {
		if rec := e.do(http.MethodGet, "/api/me", token, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s token after admin reset = %d, want 401", name, rec.Code)
		}
	}
	e.expect(e.do(http.MethodGet, "/api/me", admin, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodGet, "/api/me", e.login("alice", "reset-by-admin-1"), nil), http.StatusOK, nil)
}

// The dashboard and the API share one port: paths no route claims go to the
// dashboard, except under /api
func TestDashboardSharesThePort(t *testing.T) {
	env := newTestEnv(t)

	for _, p := range []string{"/", "/login", "/settings/domains", "/_next/static/chunks/app.js"} {
		rec := env.do(http.MethodGet, p, "", nil)
		if rec.Code != http.StatusOK || rec.Body.String() != "dashboard "+p {
			t.Errorf("GET %s: %d %q, want the dashboard", p, rec.Code, rec.Body.String())
		}
	}

	for _, p := range []string{"/api", "/api/", "/api/nope", "/api/emails/x/nope"} {
		rec := env.do(http.MethodGet, p, "", nil)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "dashboard") {
			t.Errorf("GET %s: %d %q, want a plain 404", p, rec.Code, rec.Body.String())
		}
	}

	// API routes still answer, and only on their own methods
	if rec := env.do(http.MethodGet, "/health", "", nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "dashboard") {
		t.Errorf("GET /health: %d %q", rec.Code, rec.Body.String())
	}
	if rec := env.do(http.MethodGet, "/api/emails", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/emails without a token: %d, want 401", rec.Code)
	}
	if rec := env.do(http.MethodGet, "/api/login", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/login: %d, want 405", rec.Code)
	}
}

// Same origin needs no CORS, so the API never invites cross-site callers
func TestNoCORSHeaders(t *testing.T) {
	env := newTestEnv(t)
	token, _ := env.account("admin", user.RoleAdmin)

	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/me: %d", rec.Code)
	}
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want none", v)
	}

	// A preflight is not answered with permission either
	req = httptest.NewRequest(http.MethodOptions, "/api/emails", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Access-Control-Request-Method", "DELETE")
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("preflight: %d Allow-Origin=%q, want it refused", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

// signedInbound builds an inbound request for raw, signed with secret at ts
func signedInbound(d domain.Domain, mailbox, secret, ts, raw string) *http.Request {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "\n" + raw))
	req := httptest.NewRequest(http.MethodPost, "/api/inbound/email", strings.NewReader(raw))
	req.Header.Set("Content-Type", "message/rfc822")
	req.Header.Set("X-Mail-Domain", d.Name)
	req.Header.Set("X-Mailbox", mailbox)
	req.Header.Set("X-Mail-Timestamp", ts)
	req.Header.Set("X-Mail-Signature", hex.EncodeToString(mac.Sum(nil)))
	return req
}

// The Worker retries a message whose answer it didn't get. The retry carries
// a new timestamp and signature but the same Message-ID: it must be answered
// 202 with the first copy's ID and leave one message and one file.
func TestInboundRetryIsStoredOnce(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	raw := "From: a@example.org\r\nTo: bob@example.com\r\nSubject: once\r\nMessage-ID: <retry-1@example.org>\r\n\r\nhello\r\n"

	post := func(ts int64) map[string]string {
		t.Helper()
		rec := httptest.NewRecorder()
		e.handler.ServeHTTP(rec, signedInbound(d, "bob@example.com", d.HMACSecret, strconv.FormatInt(ts, 10), raw))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("inbound: %d %s", rec.Code, rec.Body)
		}
		var res map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	now := time.Now().Unix()
	first := post(now - 1)
	retry := post(now)
	if first["status"] != "stored" || retry["status"] != "duplicate" || retry["id"] != first["id"] {
		t.Fatalf("first %v, retry %v; want the retry to name the first copy as a duplicate", first, retry)
	}
	if got := e.list(admin, "?q=once"); len(got) != 1 {
		t.Errorf("messages after a retry = %d, want 1", len(got))
	}
	var eml int
	for _, f := range e.files() {
		if strings.HasSuffix(f, ".eml") {
			eml++
		}
	}
	if eml != 1 {
		t.Errorf("files after a retry = %d (%v), want 1", eml, e.files())
	}
}

// files lists every file under the mailstore, staging folder included
func (e *testEnv) files() []string {
	e.t.Helper()
	var out []string
	filepath.WalkDir(e.mailRoot, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(e.mailRoot, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// Inbound mail is streamed to disk while its signature is checked, and kept
// only if it matches: a rejected request leaves no file and no folder behind
func TestInboundRejectionsLeaveNothingOnDisk(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	now := strconv.FormatInt(time.Now().Unix(), 10)
	raw := "From: a@example.org\r\nTo: bob@example.com\r\nSubject: hi\r\n\r\nbody\r\n"

	send := func(req *http.Request) int {
		rec := httptest.NewRecorder()
		e.handler.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send(signedInbound(d, "bob@example.com", "wrong-secret-wrong-secret-wrong-secret", now, raw)); code != http.StatusForbidden {
		t.Errorf("wrong signature: %d, want 403", code)
	}
	old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	if code := send(signedInbound(d, "bob@example.com", d.HMACSecret, old, raw)); code != http.StatusForbidden {
		t.Errorf("old timestamp: %d, want 403", code)
	}

	// Larger than storage.max_size_bytes, sent without a length (chunked),
	// so only the streaming limit can catch it
	big := raw + strings.Repeat("x", 2<<20)
	req := signedInbound(d, "bob@example.com", d.HMACSecret, now, big)
	req.ContentLength = -1
	if code := send(req); code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized chunked body: %d, want 413", code)
	}

	if f := e.files(); len(f) != 0 {
		t.Fatalf("rejected requests left files behind: %v", f)
	}
	if _, err := os.Stat(filepath.Join(e.mailRoot, "example.com")); !os.IsNotExist(err) {
		t.Errorf("a rejected request created the domain folder (err = %v)", err)
	}

	// A good one is stored in its mailbox, and the staging folder is empty again
	if code := send(signedInbound(d, "bob@example.com", d.HMACSecret, now, raw)); code != http.StatusAccepted {
		t.Fatalf("valid message: %d, want 202", code)
	}
	f := e.files()
	if len(f) != 1 || !strings.HasPrefix(f[0], filepath.Join("example.com", "bob@example.com")+string(filepath.Separator)) {
		t.Fatalf("stored files = %v, want one under example.com/bob@example.com", f)
	}
	stored, err := os.ReadFile(filepath.Join(e.mailRoot, f[0]))
	if err != nil || string(stored) != raw {
		t.Errorf("stored message differs from the one sent (err = %v)", err)
	}

	// Replaying that exact signed request stores nothing more
	if code := send(signedInbound(d, "bob@example.com", d.HMACSecret, now, raw)); code != http.StatusForbidden {
		t.Errorf("replayed request: %d, want 403", code)
	}
	if f := e.files(); len(f) != 1 {
		t.Errorf("after a replay: files = %v, want still one", f)
	}
}

// include_raw is streamed, but must still be one valid JSON object with the
// message's metadata and its exact bytes
func TestGetEmailIncludeRaw(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	d := e.addDomain(admin, "example.com")
	e.expect(e.deliverBody(d, "bob@example.com", "Raw please", strings.Repeat("line of text\r\n", 5000)), http.StatusAccepted, nil)
	m := e.list(admin, "")[0]

	var res struct {
		Email      email.Email `json:"email"`
		RawContent string      `json:"raw_content"`
	}
	e.expect(e.do(http.MethodGet, "/api/emails/"+m.ID+"?include_raw=true", admin, nil), http.StatusOK, &res)
	if res.Email.ID != m.ID || res.Email.Subject != "Raw please" {
		t.Errorf("email = %+v, want the message's metadata", res.Email)
	}
	decoded, err := base64.StdEncoding.DecodeString(res.RawContent)
	if err != nil {
		t.Fatalf("raw_content is not base64: %v", err)
	}
	direct := e.do(http.MethodGet, "/api/emails/"+m.ID+"/raw", admin, nil).Body.String()
	if string(decoded) != direct {
		t.Errorf("raw_content (%d bytes) differs from the .eml (%d bytes)", len(decoded), len(direct))
	}
}
