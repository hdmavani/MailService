package email

import (
	"context"
	"testing"
	"time"
)

// Replies join their original's conversation whichever arrives first, the
// sent copy joins too, and listings show one row per conversation
func TestThreads(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	add := func(id, owner, mailbox, messageID string, minutes int, refs ...string) {
		t.Helper()
		flags := []string{}
		if mailbox == "sent" {
			flags = []string{"read"} // as send.go stores it
		}
		e := &Email{ID: id, OwnerID: owner, Domain: "example.com", Mailbox: mailbox, MessageID: messageID,
			Subject: id, ReceivedAt: base.Add(time.Duration(minutes) * time.Minute), Flags: flags, References: refs}
		if err := repo.Insert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	threadOf := func(id string) string {
		t.Helper()
		e, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return e.ThreadID
	}

	// The second reply arrives before the first one it answers, and the
	// first before the original: three threads that become one
	add("r2", "alice", "a@example.com", "<r2@x>", 20, "<orig@x>", "<r1@x>")
	add("r1", "alice", "a@example.com", "<r1@x>", 10, "<orig@x>")
	add("orig", "alice", "a@example.com", "<orig@x>", 0)
	// Alice's answer, in her sent mail, quoting a bare ID
	add("sent", "alice", "sent", "<mine@example.com>", 30, "r2@x")
	// Something else entirely
	add("other", "alice", "a@example.com", "<other@x>", 5)
	// Bob got a copy of the same original
	add("bobcopy", "bob", "b@example.com", "<orig@x>", 1)

	thread := threadOf("orig")
	for _, id := range []string{"r1", "r2", "sent", "bobcopy"} {
		if got := threadOf(id); got != thread {
			t.Errorf("%s is in thread %q, want %q", id, got, thread)
		}
	}
	if threadOf("other") == thread {
		t.Error("an unrelated message joined the thread")
	}

	alice := Viewer{UserID: "alice"}
	list, total, err := repo.List(ctx, Filters{Viewer: alice, Folder: FolderInbox, Threads: true}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("threaded inbox: total %d, %d rows; want 2", total, len(list))
	}
	if list[0].ID != "r2" || list[0].ThreadCount != 4 || list[0].ThreadUnread != 3 {
		t.Errorf("first row = %s (%d messages, %d unread), want r2 (4, 3)", list[0].ID, list[0].ThreadCount, list[0].ThreadUnread)
	}
	if list[1].ID != "other" || list[1].ThreadCount != 1 {
		t.Errorf("second row = %s (%d messages), want other (1)", list[1].ID, list[1].ThreadCount)
	}

	// Flat listings are unchanged
	if _, total, err := repo.List(ctx, Filters{Viewer: alice, Folder: FolderInbox}, 10, 0); err != nil || total != 4 {
		t.Errorf("flat inbox: total %d, err %v; want 4", total, err)
	}

	// The conversation, oldest first, only what the viewer may read
	msgs, err := repo.Thread(ctx, thread, "r1", alice)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range msgs {
		ids = append(ids, e.ID)
	}
	if len(ids) != 4 || ids[0] != "orig" || ids[1] != "r1" || ids[2] != "r2" || ids[3] != "sent" {
		t.Errorf("Alice's thread = %v, want orig r1 r2 sent", ids)
	}
	msgs, err = repo.Thread(ctx, thread, "bobcopy", Viewer{UserID: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].ID != "bobcopy" {
		t.Errorf("Bob sees %d messages of the thread, want only his copy", len(msgs))
	}

	// Trashed messages leave the conversation unless they are the one open
	if err := repo.UpdateFlags(ctx, "r1", []string{"deleted"}); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := repo.Thread(ctx, thread, "orig", alice); len(msgs) != 3 {
		t.Errorf("with r1 in the trash the thread has %d messages, want 3", len(msgs))
	}
	if msgs, _ := repo.Thread(ctx, thread, "r1", alice); len(msgs) != 4 {
		t.Errorf("opened from the trash the thread has %d messages, want 4", len(msgs))
	}
}

// Messages stored before threading get threads from their files' headers
func TestBackfillThreads(t *testing.T) {
	ctx := context.Background()
	repo, d := newRepo(t)
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i, id := range []string{"a", "b", "c"} {
		if err := repo.Insert(ctx, &Email{ID: id, Domain: "example.com", Mailbox: "a@example.com",
			MessageID: "<" + id + "@x>", FilePath: id + ".eml", ReceivedAt: base.Add(time.Duration(i) * time.Minute), Flags: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.DB.Exec(`UPDATE emails SET thread_id = ''`); err != nil {
		t.Fatal(err)
	}
	headers := map[string][]string{"b.eml": {"<a@x>"}}
	n, err := repo.BackfillThreads(ctx, func(path string) (string, []string, error) {
		return "<" + path[:1] + "@x>", headers[path], nil
	})
	if err != nil || n != 3 {
		t.Fatalf("backfilled %d, err %v; want 3", n, err)
	}
	a, _ := repo.GetByID(ctx, "a")
	b, _ := repo.GetByID(ctx, "b")
	c, _ := repo.GetByID(ctx, "c")
	if a.ThreadID == "" || a.ThreadID != b.ThreadID || c.ThreadID == a.ThreadID || c.ThreadID == "" {
		t.Errorf("threads a=%q b=%q c=%q; want a and b together, c apart", a.ThreadID, b.ThreadID, c.ThreadID)
	}
}
