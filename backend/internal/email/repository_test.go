package email

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/parser"
)

func TestDecodeStoredHeaders(t *testing.T) {
	database, err := db.New("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	repo := NewRepository(database.DB)
	ctx := context.Background()

	// Mail stored before headers were decoded at ingest
	for _, e := range []*Email{
		{ID: "encoded", Sender: "=?UTF-8?B?67Cw66qF7IiZ?= <kim@example.org>", Subject: "=?UTF-8?B?7JWI64WV?=",
			Recipients: []string{"=?UTF-8?Q?Caf=C3=A9?= <cafe@x.test>"}},
		{ID: "unknown-charset", Sender: "a@example.org", Subject: "=?X-UNKNOWN?B?AAA=?="},
		{ID: "plain", Sender: "b@example.org", Subject: "Hello"},
	} {
		e.OwnerID, e.Domain, e.Mailbox, e.FilePath, e.ReceivedAt, e.Flags = "o", "x.test", "a@x.test", "p", time.Now(), []string{}
		if err := repo.Insert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	n, err := repo.DecodeStoredHeaders(ctx, parser.DecodeHeader)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("changed %d messages, want 1", n)
	}

	got, err := repo.GetByID(ctx, "encoded")
	if err != nil {
		t.Fatal(err)
	}
	if got.Sender != "배명숙 <kim@example.org>" || got.Subject != "안녕" || got.Recipients[0] != "Café <cafe@x.test>" {
		t.Errorf("decoded to %q / %q / %q", got.Sender, got.Subject, got.Recipients)
	}

	// A second run finds nothing left it can decode
	if n, err := repo.DecodeStoredHeaders(ctx, parser.DecodeHeader); err != nil || n != 0 {
		t.Errorf("second run changed %d (err %v), want 0", n, err)
	}
}
