package maintenance

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/pkg/logger"
)

type env struct {
	svc    *Service
	db     *db.DB
	emails *email.Repository
	root   string
	snaps  string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	d, err := db.New("sqlite", "file:"+filepath.Join(dir, "mail.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	root := filepath.Join(dir, "mailstore")
	emails := email.NewRepository(d.DB)
	snaps := SnapshotDirFor("file:" + filepath.Join(dir, "mail.db") + "?mode=rwc")
	if snaps != filepath.Join(dir, "backups") {
		t.Fatalf("SnapshotDirFor = %s", snaps)
	}
	svc := New(d, emails, settings.NewRepository(d), mailstore.New(root), root, snaps, 2, logger.New("ERROR"))
	return &env{svc: svc, db: d, emails: emails, root: root, snaps: snaps}
}

// add stores a message file and its record
func (e *env) add(t *testing.T, id string, flags []string, received time.Time) string {
	t.Helper()
	rel := filepath.Join("example.com", "a@example.com", id+".eml")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(e.root, rel)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, rel), []byte("Subject: "+id+"\r\n\r\nhi\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.emails.Insert(context.Background(), &email.Email{ID: id, Domain: "example.com", Mailbox: "a@example.com",
		ReceivedAt: received, FilePath: rel, Flags: []string{}}); err != nil {
		t.Fatal(err)
	}
	if len(flags) > 0 {
		if err := e.emails.UpdateFlags(context.Background(), id, flags); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(e.root, rel)
}

func TestRetention(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	now := time.Now()
	old := now.Add(-40 * 24 * time.Hour)

	if r, err := e.svc.Retention(ctx); err != nil || r.TrashDays != 30 || r.SpamDays != 30 {
		t.Fatalf("default retention = %+v, %v", r, err)
	}

	files := map[string]string{
		"inbox-old": e.add(t, "inbox-old", nil, old),
		"spam-old":  e.add(t, "spam-old", []string{"spam"}, old),
		"spam-new":  e.add(t, "spam-new", []string{"spam"}, now),
		"trash-old": e.add(t, "trash-old", []string{"deleted"}, now),
		"trash-new": e.add(t, "trash-new", []string{"deleted"}, old),
		"restored":  e.add(t, "restored", []string{"deleted"}, old),
	}
	// trash-old went to the trash 40 days ago; trash-new today (whatever its age)
	if _, err := e.db.Exec(`UPDATE emails SET deleted_at = ? WHERE id = 'trash-old'`, old.Unix()); err != nil {
		t.Fatal(err)
	}
	// Leaving the trash clears its time
	if _, err := e.db.Exec(`UPDATE emails SET deleted_at = ? WHERE id = 'restored'`, old.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := e.emails.UpdateFlags(ctx, "restored", []string{}); err != nil {
		t.Fatal(err)
	}

	n, err := e.svc.Purge(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("purged %d, want 2 (old spam, old trash)", n)
	}
	for id, path := range files {
		_, err := e.emails.GetByID(ctx, id)
		gone := id == "spam-old" || id == "trash-old"
		if gone != (err != nil) {
			t.Errorf("%s: record gone = %v, want %v", id, err != nil, gone)
		}
		if _, err := os.Stat(path); gone != os.IsNotExist(err) {
			t.Errorf("%s: file gone = %v, want %v", id, os.IsNotExist(err), gone)
		}
	}

	// 0 keeps for good
	if err := e.svc.SetRetention(ctx, Retention{TrashDays: 0, SpamDays: 0}); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.svc.Purge(ctx, now.Add(10*365*24*time.Hour)); n != 0 {
		t.Errorf("purged %d with retention off", n)
	}
	for _, bad := range []Retention{{TrashDays: -1}, {SpamDays: MaxRetentionDays + 1}} {
		if err := e.svc.SetRetention(ctx, bad); err != ErrBadDays {
			t.Errorf("SetRetention(%+v) = %v", bad, err)
		}
	}
	// A shorter trash takes trash-new once its day has passed
	if err := e.svc.SetRetention(ctx, Retention{TrashDays: 1, SpamDays: 0}); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.svc.Purge(ctx, now.Add(25*time.Hour)); n != 1 {
		t.Errorf("purged %d a day later, want trash-new", n)
	}
}

func TestSnapshots(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.add(t, "m1", nil, time.Now())

	var names []string
	for i := 0; i < 3; i++ {
		snap, err := e.svc.SnapshotNow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, snap.Name)
		time.Sleep(1100 * time.Millisecond) // names are per second
	}
	list, err := e.svc.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != names[2] || list[1].Name != names[1] {
		t.Fatalf("kept %+v, want the newest two of %v", list, names)
	}

	// A snapshot is a working database with the mail's metadata
	snapDB, err := sql.Open("sqlite", "file:"+filepath.Join(e.snaps, list[0].Name)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer snapDB.Close()
	var count int
	if err := snapDB.QueryRow(`SELECT COUNT(*) FROM emails`).Scan(&count); err != nil || count != 1 {
		t.Errorf("snapshot has %d emails, err %v", count, err)
	}
	if info, _ := os.Stat(filepath.Join(e.snaps, list[0].Name)); info.Mode().Perm() != 0o600 {
		t.Errorf("snapshot mode %v, want 0600", info.Mode().Perm())
	}

	// Only snapshot names open
	for _, bad := range []string{"../mail.db", "mail.db", names[0]} {
		if _, _, err := e.svc.OpenSnapshot(bad); err != ErrNotFound {
			t.Errorf("OpenSnapshot(%q) = %v, want ErrNotFound", bad, err)
		}
	}
	f, _, err := e.svc.OpenSnapshot(list[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestArchive(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.add(t, "m1", nil, time.Now())
	e.add(t, "m2", nil, time.Now())
	// An upload still being checked isn't mail
	if err := os.MkdirAll(filepath.Join(e.root, ".incoming"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.root, ".incoming", "x.tmp"), []byte("unverified"), 0o600)

	var buf bytes.Buffer
	if err := e.svc.WriteArchive(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	var dbBytes int
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
		if h.Name == "mail.db" {
			b, _ := io.ReadAll(tr)
			dbBytes = len(b)
		}
	}
	sort.Strings(names)
	want := "mail.db,mailstore/example.com/a@example.com/m1.eml,mailstore/example.com/a@example.com/m2.eml"
	if got := strings.Join(names, ","); got != want {
		t.Errorf("archive holds %s\nwant %s", got, want)
	}
	if dbBytes == 0 {
		t.Error("archive's mail.db is empty")
	}
}
