package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/pkg/logger"
)

const sample = "From: Alice <alice@sender.test>\r\n" +
	"To: info@example.com\r\n" +
	"Cc: bob@example.com\r\n" +
	"Subject: =?UTF-8?Q?Invoice_=E2=82=AC12?=\r\n" +
	"Date: Mon, 03 Mar 2025 10:00:00 +0000\r\n" +
	"Message-ID: <abc@sender.test>\r\n" +
	"\r\n" +
	"Hello\r\n"

func newImporter(t *testing.T) (*Importer, string) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.New("sqlite", "file:"+filepath.Join(dir, "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	domains := domain.NewRepository(database)
	if err := domains.Create(context.Background(), &domain.Domain{Name: "example.com", HMACSecret: "s"}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "mailstore")
	return &Importer{
		Store:     mailstore.New(root),
		Emails:    email.NewRepository(database.DB),
		Domains:   domains,
		Mailboxes: mailbox.NewRepository(database),
		Log:       logger.New("error"),
		MaxSize:   1 << 20,
	}, root
}

func all(t *testing.T, im *Importer) []*email.Email {
	t.Helper()
	list, _, err := im.Emails.List(context.Background(), email.Filters{Viewer: email.Viewer{All: true}}, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// countFiles counts stored .eml files, so a skipped message is seen to leave none
func countFiles(t *testing.T, root string) int {
	n := 0
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".eml") {
			n++
		}
		return nil
	})
	return n
}

func TestResolve(t *testing.T) {
	im, _ := newImporter(t)
	ctx := context.Background()
	got, err := im.Resolve(ctx, " Info@Example.com ")
	if err != nil || got.Mailbox != "info@example.com" || got.Domain != "example.com" {
		t.Fatalf("Resolve = %+v, %v", got, err)
	}
	if _, err := im.Resolve(ctx, "info@other.test"); !errors.Is(err, ErrUnknownDomain) {
		t.Errorf("unknown domain: %v", err)
	}
	if _, err := im.Resolve(ctx, "../../etc@example.com/x"); !errors.Is(err, ErrInvalidAddress) {
		t.Errorf("path-like address: %v", err)
	}
}

func TestImportOnceThenDuplicate(t *testing.T) {
	im, root := newImporter(t)
	ctx := context.Background()
	target, _ := im.Resolve(ctx, "info@example.com")

	res, err := im.Import(ctx, target, strings.NewReader(sample), time.Time{})
	if err != nil || res.Duplicate || res.ID == "" {
		t.Fatalf("first import = %+v, %v", res, err)
	}
	res, err = im.Import(ctx, target, strings.NewReader(sample), time.Time{})
	if err != nil || !res.Duplicate {
		t.Fatalf("second import = %+v, %v; want duplicate", res, err)
	}
	if n := countFiles(t, root); n != 1 {
		t.Errorf("%d files stored, want 1 (the duplicate's file is removed)", n)
	}

	list := all(t, im)
	if len(list) != 1 {
		t.Fatalf("%d emails, want 1", len(list))
	}
	got := list[0]
	if got.Subject != "Invoice €12" || got.MessageID != "<abc@sender.test>" || len(got.Recipients) != 2 {
		t.Errorf("metadata = %+v", got)
	}
	// Sorted by its Date header, not by the import
	if want := time.Date(2025, 3, 3, 10, 0, 0, 0, time.UTC); !got.ReceivedAt.Equal(want) {
		t.Errorf("received_at = %v, want %v", got.ReceivedAt, want)
	}
	raw, err := os.ReadFile(filepath.Join(root, got.FilePath))
	if err != nil || string(raw) != sample {
		t.Errorf("stored file differs from source (err %v)", err)
	}
}

func TestImportTooLargeLeavesNothing(t *testing.T) {
	im, root := newImporter(t)
	im.MaxSize = 20
	target, _ := im.Resolve(context.Background(), "info@example.com")
	if _, err := im.Import(context.Background(), target, strings.NewReader(sample), time.Time{}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if n := countFiles(t, root); n != 0 || len(all(t, im)) != 0 {
		t.Errorf("left %d files", n)
	}
}

func TestImportExactlyMaxSize(t *testing.T) {
	im, _ := newImporter(t)
	im.MaxSize = int64(len(sample))
	target, _ := im.Resolve(context.Background(), "info@example.com")
	if _, err := im.Import(context.Background(), target, strings.NewReader(sample), time.Time{}); err != nil {
		t.Fatalf("message of exactly max size: %v", err)
	}
}

func TestReceivedAt(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	earlier := now.Add(-48 * time.Hour)
	date := now.Add(-72 * time.Hour)
	cases := []struct {
		name           string
		provider, date time.Time
		want           time.Time
	}{
		{"provider time wins", earlier, date, earlier},
		{"date header without provider", time.Time{}, date, date},
		{"future date capped", time.Time{}, now.Add(time.Hour), now},
		{"future provider ignored", now.Add(time.Hour), date, date},
		{"nothing known", time.Time{}, time.Time{}, now},
	}
	for _, c := range cases {
		if got := ReceivedAt(c.provider, c.date, now); !got.Equal(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// fakeResend serves the two Resend endpoints and the raw download
func fakeResend(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/raw/re_1":
			if r.Header.Get("Authorization") != "" {
				t.Error("API key sent to the download link")
			}
			io.WriteString(w, sample)
			return
		case r.Header.Get("Authorization") != "Bearer re_good":
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"message":"API key is invalid"}`)
		case r.URL.Path == "/emails/receiving":
			if r.URL.Query().Get("to") != "info@example.com" {
				t.Errorf("to = %q", r.URL.Query().Get("to"))
			}
			io.WriteString(w, `{"object":"list","has_more":false,"data":[{"id":"re_1","from":"Alice <alice@sender.test>","to":["info@example.com"],"subject":"Invoice","message_id":"<abc@sender.test>","created_at":"2025-03-03 10:05:00.123456+00"}]}`)
		case r.URL.Path == "/emails/receiving/re_1":
			fmt.Fprintf(w, `{"id":"re_1","created_at":"2025-03-03 10:05:00.123456+00","raw":{"download_url":"%s/raw/re_1","expires_at":"x"}}`, srv.URL)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestResendListAndImport(t *testing.T) {
	srv := fakeResend(t)
	c := &Resend{Key: "re_good", Base: srv.URL, HTTP: srv.Client(), AllowHTTP: true}
	ctx := context.Background()

	page, err := c.List(ctx, "info@example.com", "")
	if err != nil || len(page.Emails) != 1 || page.HasMore {
		t.Fatalf("List = %+v, %v", page, err)
	}
	if want := time.Date(2025, 3, 3, 10, 5, 0, 123456000, time.UTC); !page.Emails[0].CreatedAt.Equal(want) {
		t.Errorf("created_at = %v", page.Emails[0].CreatedAt)
	}

	raw, at, err := c.Raw(ctx, "re_1")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	im, _ := newImporter(t)
	target, _ := im.Resolve(ctx, "info@example.com")
	if _, err := im.Import(ctx, target, raw, at); err != nil {
		t.Fatal(err)
	}
	// Resend's receive time, not the Date header
	if got := all(t, im)[0].ReceivedAt; !got.Equal(at) {
		t.Errorf("received_at = %v, want Resend's %v", got, at)
	}
}

func TestResendBadKeyAndLinks(t *testing.T) {
	srv := fakeResend(t)
	ctx := context.Background()
	bad := &Resend{Key: "re_bad", Base: srv.URL, HTTP: srv.Client()}
	if _, err := bad.List(ctx, "info@example.com", ""); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("bad key: %v", err)
	}
	// Without AllowHTTP, a plain-http download link is refused
	c := &Resend{Key: "re_good", Base: srv.URL, HTTP: srv.Client()}
	if _, _, err := c.Raw(ctx, "re_1"); err == nil {
		t.Error("followed a non-https download link")
	}
	if _, _, err := c.Raw(ctx, "../x"); err == nil {
		t.Error("accepted a path-like ID")
	}
}
