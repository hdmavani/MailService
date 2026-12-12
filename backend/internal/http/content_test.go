package http

import (
	"net/http"
	"testing"

	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/parser"
	"github.com/hdmavani/MailService/internal/user"
)

// The apps read a message decoded, and its attachments one by one; only
// people who may read the message get either
func TestEmailContentAndAttachments(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	d := e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")

	raw := "From: Ann <ann@example.org>\r\nTo: alice@team.example\r\nSubject: Report\r\nMessage-ID: <r1@example.org>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"b\"\r\n\r\n" +
		"--b\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Numbers <b>attached</b></p>\r\n" +
		"--b\r\nContent-Type: text/html; name=\"../../evil.html\"\r\nContent-Disposition: attachment; filename=\"../../evil.html\"\r\n\r\n<script>alert(1)</script>\r\n" +
		"--b--\r\n"
	e.expect(e.deliverRaw(d, "alice@team.example", raw), http.StatusAccepted, nil)
	id := e.list(alice, "")[0].ID

	var c parser.Content
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/content", alice, nil), http.StatusOK, &c)
	if c.Subject != "Report" || c.From != "Ann <ann@example.org>" || c.MessageID != "<r1@example.org>" {
		t.Fatalf("headers = %+v", c.Message)
	}
	if c.HTML != "<p>Numbers <b>attached</b></p>" || c.Text != "Numbers attached" {
		t.Fatalf("html %q text %q", c.HTML, c.Text)
	}
	if len(c.Attachments) != 1 || c.Attachments[0].Filename != "../../evil.html" {
		t.Fatalf("attachments = %+v", c.Attachments)
	}

	rec := e.do(http.MethodGet, "/api/emails/"+id+"/attachments/0", alice, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "<script>alert(1)</script>" {
		t.Fatalf("attachment: %d %q", rec.Code, rec.Body.String())
	}
	// Never rendered by a browser on this origin, never a path
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("content type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename=_.._evil.html` {
		t.Errorf("disposition = %q", got)
	}

	for _, path := range []string{"/attachments/1", "/attachments/-1", "/attachments/x"} {
		e.expect(e.do(http.MethodGet, "/api/emails/"+id+path, alice, nil), http.StatusNotFound, nil)
	}

	// Someone else's message is not found; admins read everything
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/content", bob, nil), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/attachments/0", bob, nil), http.StatusNotFound, nil)
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/content", admin, nil), http.StatusOK, nil)
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/content", "", nil), http.StatusUnauthorized, nil)

	// Reading mail is mail:read
	reader := e.newToken(alice, apitoken.ScopeRead)
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/content", reader, nil), http.StatusOK, nil)
	drafter := e.newToken(alice, apitoken.ScopeDraft)
	e.expect(e.do(http.MethodGet, "/api/emails/"+id+"/attachments/0", drafter, nil), http.StatusForbidden, nil)
}
