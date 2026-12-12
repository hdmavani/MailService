package email

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/db"
)

func newRepo(t *testing.T) (*Repository, *db.DB) {
	t.Helper()
	d, err := db.New("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return NewRepository(d.DB), d
}

// Messages whose times carry different offsets list newest first
func TestListSortsByTimeAcrossTimeZones(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	pst := time.FixedZone("PST", -8*3600)
	at := map[string]time.Time{
		"oldest": time.Date(2026, 11, 29, 14, 45, 0, 0, ist), // 09:15 UTC
		"newest": time.Date(2026, 11, 29, 9, 54, 0, 0, time.UTC),
		"middle": time.Date(2026, 11, 29, 1, 53, 0, 0, pst), // 09:53 UTC
	}
	for id, when := range at {
		if err := repo.Insert(ctx, &Email{ID: id, Domain: "example.com", Mailbox: "a@example.com", ReceivedAt: when, Flags: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	list, _, err := repo.List(ctx, Filters{Viewer: Viewer{All: true}, Folder: FolderInbox}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, e := range list {
		order = append(order, e.ID)
	}
	if len(order) != 3 || order[0] != "newest" || order[1] != "middle" || order[2] != "oldest" {
		t.Fatalf("order = %v, want newest, middle, oldest", order)
	}
	if !list[0].ReceivedAt.Equal(at["newest"]) {
		t.Errorf("time read back as %v", list[0].ReceivedAt)
	}
}

// Rows written by older versions, in each sender's zone, are repaired
func TestNormalizeStoredTimes(t *testing.T) {
	ctx := context.Background()
	repo, d := newRepo(t)
	old := map[string]string{
		"oldest": "2026-11-29 14:45:00 +0530 IST",
		"newest": "2026-11-29 09:54:00 +0000 UTC",
		"middle": "2026-11-29 01:53:00.5 -0800 PST",
		"server": "2026-11-29 09:20:00.853796 +0000 UTC m=+0.020317460",
	}
	for id, at := range old {
		if _, err := d.Exec(`INSERT INTO emails (id, owner_id, domain, mailbox, message_id, sender, recipients, subject, received_at, file_path, size_bytes, flags)
			VALUES (?, '', 'example.com', 'a@example.com', '', '', '[]', '', ?, '', 0, '[]')`, id, at); err != nil {
			t.Fatal(err)
		}
	}
	n, err := repo.NormalizeStoredTimes(ctx)
	if err != nil || n != 4 {
		t.Fatalf("normalized %d, %v", n, err)
	}
	if n, _ := repo.NormalizeStoredTimes(ctx); n != 0 {
		t.Errorf("second run changed %d rows", n)
	}

	list, _, _ := repo.List(ctx, Filters{Viewer: Viewer{All: true}, Folder: FolderInbox}, 10, 0)
	var order []string
	for _, e := range list {
		order = append(order, e.ID)
	}
	want := []string{"newest", "middle", "server", "oldest"}
	for i := range want {
		if i >= len(order) || order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if list[2].ReceivedAt.IsZero() {
		t.Error("time with a monotonic suffix wasn't read")
	}
}
