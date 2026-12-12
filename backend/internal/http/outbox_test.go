package http

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/user"
)

// due makes every held message's time come now
func (e *testEnv) due() {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE emails SET send_at = 1 WHERE send_at > 0`); err != nil {
		e.t.Fatal(err)
	}
	e.srv.SendDue(context.Background())
}

func heldSubjects(list []email.Email) string {
	out := []string{}
	for _, m := range list {
		out = append(out, m.Subject)
	}
	return strings.Join(out, ",")
}

// Undo send and scheduled send: held mail waits under Scheduled, goes out
// when due, and can be cancelled into a draft until then
func TestHeldMail(t *testing.T) {
	e := newTestEnv(t)
	admin, _ := e.account("root", user.RoleAdmin)
	alice, aliceUser := e.account("alice", user.RoleUser)
	bob, bobUser := e.account("bob", user.RoleUser)
	carol, carolUser := e.account("carol", user.RoleUser)
	e.addDomain(admin, "team.example")
	e.assign(admin, aliceUser, "alice@team.example")
	e.assign(admin, bobUser, "bob@team.example")
	e.assign(admin, carolUser, "carol@team.example")

	send := func(subject string, extra map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{"from": "alice@team.example", "to": "bob@team.example", "bcc": "carol@team.example", "subject": subject, "body": "Hi"}
		for k, v := range extra {
			body[k] = v
		}
		var res map[string]any
		e.expect(e.do(http.MethodPost, "/api/emails/send", alice, body), http.StatusAccepted, &res)
		return res
	}

	// A few seconds to undo, and a time next week
	undo := send("Undo window", map[string]any{"delay": 10})
	if undo["status"] != "scheduled" || undo["send_at"] == "" {
		t.Fatalf("send with delay = %v", undo)
	}
	nextWeek := time.Now().Add(7 * 24 * time.Hour).Format(time.RFC3339)
	later := send("Next week", map[string]any{"send_at": nextWeek})

	if got := heldSubjects(e.list(alice, "?folder=scheduled")); got != "Next week,Undo window" {
		t.Errorf("Scheduled = %s", got)
	}
	if got := heldSubjects(e.list(alice, "?folder=sent")); got != "" {
		t.Errorf("held mail shows in Sent: %s", got)
	}
	if got := heldSubjects(e.list(bob, "")); got != "" {
		t.Errorf("Bob got held mail already: %s", got)
	}
	// Not due yet: nothing goes
	e.srv.SendDue(context.Background())
	if got := heldSubjects(e.list(bob, "")); got != "" {
		t.Errorf("mail went out early: %s", got)
	}

	// Cancelling the undo-window message keeps it as a draft, once
	var draft email.Email
	e.expect(e.do(http.MethodPost, "/api/emails/"+undo["id"].(string)+"/cancel-send", alice, nil), http.StatusOK, &draft)
	if draft.Mailbox != "drafts" {
		t.Errorf("cancelled message is in %q, want drafts", draft.Mailbox)
	}
	e.expect(e.do(http.MethodPost, "/api/emails/"+undo["id"].(string)+"/cancel-send", alice, nil), http.StatusConflict, nil)
	if got := heldSubjects(e.list(alice, "?folder=drafts")); got != "Undo window" {
		t.Errorf("Drafts = %s", got)
	}
	// Someone else's held mail can't be cancelled
	e.expect(e.do(http.MethodPost, "/api/emails/"+later["id"].(string)+"/cancel-send", bob, nil), http.StatusNotFound, nil)

	// The scheduled one goes out when due: to Bob, and blind to Carol
	e.due()
	if got := heldSubjects(e.list(bob, "")); got != "Next week" {
		t.Fatalf("Bob's inbox = %s", got)
	}
	if got := heldSubjects(e.list(carol, "")); got != "Next week" {
		t.Errorf("Carol's inbox = %s", got)
	}
	sent := e.list(alice, "?folder=sent")
	if len(sent) != 1 || sent[0].Subject != "Next week" || !hasFlag(sent[0].Flags, flagSent) {
		t.Errorf("Sent = %+v", sent)
	}
	if got := heldSubjects(e.list(alice, "?folder=scheduled")); got != "" {
		t.Errorf("still scheduled after sending: %s", got)
	}
	// Recipients never see the Bcc header; Alice's own copy keeps it
	bobsCopy := e.list(bob, "")[0]
	raw, err := os.ReadFile(filepath.Join(e.mailRoot, bobsCopy.FilePath))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "bcc:") || strings.Contains(string(raw), "carol@") {
		t.Errorf("Bob's copy reveals the Bcc:\n%s", raw)
	}
	own, _ := os.ReadFile(filepath.Join(e.mailRoot, sent[0].FilePath))
	if !strings.Contains(string(own), "Bcc: <carol@team.example>") {
		t.Errorf("Alice's copy lost its Bcc:\n%s", own)
	}
	// It can't be cancelled once gone, and isn't sent twice
	e.expect(e.do(http.MethodPost, "/api/emails/"+later["id"].(string)+"/cancel-send", alice, nil), http.StatusConflict, nil)
	e.due()
	if n := len(e.list(bob, "")); n != 1 {
		t.Errorf("Bob has %d messages after a second run, want 1", n)
	}

	// Moving held mail to the trash cancels it
	trashed := send("Changed my mind", map[string]any{"delay": 30})
	e.expect(e.do(http.MethodDelete, "/api/emails/"+trashed["id"].(string), alice, nil), http.StatusOK, nil)
	e.due()
	if got := heldSubjects(e.list(bob, "")); got != "Next week" {
		t.Errorf("trashed held mail went out: Bob has %s", got)
	}
	if got := heldSubjects(e.list(alice, "?folder=trash")); got != "Changed my mind" {
		t.Errorf("Trash = %s", got)
	}

	// Bad timing is refused
	for name, extra := range map[string]map[string]any{
		"delay too long":   {"delay": 61},
		"negative delay":   {"delay": -1},
		"both":             {"delay": 5, "send_at": nextWeek},
		"not a time":       {"send_at": "tomorrow"},
		"more than a year": {"send_at": time.Now().Add(400 * 24 * time.Hour).Format(time.RFC3339)},
	} {
		body := map[string]any{"from": "alice@team.example", "to": "bob@team.example", "subject": name, "body": "x"}
		for k, v := range extra {
			body[k] = v
		}
		if rec := e.do(http.MethodPost, "/api/emails/send", alice, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, rec.Code)
		}
	}
	// A time already passed sends at once
	e.expect(e.do(http.MethodPost, "/api/emails/send", alice, map[string]any{
		"from": "alice@team.example", "to": "bob@team.example", "subject": "Past", "body": "x",
		"send_at": time.Now().Add(-time.Hour).Format(time.RFC3339),
	}), http.StatusOK, nil)
}

func hasFlag(flags []string, flag string) bool {
	for _, f := range flags {
		if f == flag {
			return true
		}
	}
	return false
}
