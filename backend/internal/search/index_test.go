package search_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/search"
)

func TestMatch(t *testing.T) {
	for typed, want := range map[string]string{
		"invoice":            `"invoice"*`,
		"  Q3   invoice ":    `"Q3"* "invoice"*`,
		`say "hi" NEAR(a b)`: `"say"* """hi"""* "NEAR(a"* "b)"*`,
		"bob@team.example":   `"bob@team.example"*`,
		"- * ( ) \"":         "",
		"":                   "",
	} {
		if got := search.Match(typed); got != want {
			t.Errorf("Match(%q) = %q, want %q", typed, got, want)
		}
	}
}

func TestIndexAndSearch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.New("sqlite", "file:"+filepath.Join(dir, "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	repo := email.NewRepository(database.DB)

	store := filepath.Join(dir, "store")
	os.MkdirAll(store, 0o755)
	put := func(id, owner, subject, raw string) {
		path := id + ".eml"
		if raw != "" {
			if err := os.WriteFile(filepath.Join(store, path), []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		e := &email.Email{ID: id, OwnerID: owner, Domain: "team.example", Mailbox: "a@team.example",
			Sender: "Bob <bob@team.example>", Subject: subject, Recipients: []string{"a@team.example"},
			FilePath: path, ReceivedAt: time.Now(), Flags: []string{}}
		if err := repo.Insert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	msg := func(body string) string {
		return "From: Bob <bob@team.example>\r\nTo: a@team.example\r\nSubject: x\r\n" +
			"Content-Type: text/plain; charset=utf-8\r\n\r\n" + body + "\r\n"
	}
	put("plain", "alice", "Lunch", msg("The quarterly reconciliation is attached. Café at noon?"))
	put("html", "alice", "News", "From: n@x.test\r\nSubject: News\r\nContent-Type: text/html\r\n\r\n<p>Your <b>parcel</b> has shipped</p>\r\n")
	put("other", "carol", "Mine", msg("reconciliation for carol only"))
	put("missing", "alice", "Gone file", "") // no file: indexed by headers only

	x := search.NewIndexer(database.DB, func(p string) (io.ReadCloser, error) { return os.Open(filepath.Join(store, p)) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	n, err := x.IndexPending(ctx, 100)
	if err != nil || n != 4 {
		t.Fatalf("IndexPending = %d, %v; want 4", n, err)
	}
	if n, _ := x.IndexPending(ctx, 100); n != 0 {
		t.Errorf("second pass indexed %d again", n)
	}

	find := func(v email.Viewer, q string) string {
		list, _, err := repo.List(ctx, email.Filters{Viewer: v, Folder: email.FolderAll, Query: q}, 50, 0)
		if err != nil {
			t.Fatalf("List(%q): %v", q, err)
		}
		var ids []string
		for _, e := range list {
			ids = append(ids, e.ID)
		}
		sort.Strings(ids)
		return strings.Join(ids, ",")
	}
	alice := email.Viewer{UserID: "alice"}
	for q, want := range map[string]string{
		"reconciliation":         "plain", // body; carol's message stays hers
		"RECONCIL":               "plain", // start of a word, any case
		"quarterly noon":         "plain", // every word, anywhere
		"quarterly parcel":       "",
		"cafe":                   "plain", // accents ignored
		"parcel":                 "html",  // HTML reduced to text
		"gone":                   "missing",
		"@team.exam":             "html,missing,plain", // the old substring match on addresses still works
		`"quarterly" OR (parcel`: "",                   // typed syntax is just words
	} {
		if got := find(alice, q); got != want {
			t.Errorf("alice searching %q = %q, want %q", q, got, want)
		}
	}
	if got := find(email.Viewer{UserID: "admin", All: true}, "reconciliation"); got != "other,plain" {
		t.Errorf("admin = %q", got)
	}

	// Deleting a message takes it out of the index
	if err := repo.Delete(ctx, "plain"); err != nil {
		t.Fatal(err)
	}
	var left int
	database.DB.QueryRow("SELECT COUNT(*) FROM email_index").Scan(&left)
	if left != 3 {
		t.Errorf("index rows after delete = %d, want 3", left)
	}
	if got := find(email.Viewer{UserID: "admin", All: true}, "quarterly"); got != "" {
		t.Errorf("deleted message still found: %q", got)
	}
}
