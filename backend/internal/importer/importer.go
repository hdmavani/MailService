// Package importer stores mail that arrived somewhere else (Resend, a
// backup, an old server) in a mailbox here, the way inbound mail is stored:
// the .eml goes to the mailstore first, then its metadata to the database.
//
// It is used by the import-eml command and by the dashboard's import page
// (admins only). Neither goes through /api/inbound/email, whose Cloudflare
// IP and signature checks stay as they are for mail arriving from the edge.
package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/parser"
	"github.com/hdmavani/MailService/pkg/logger"
)

var (
	// ErrTooLarge: the message is over storage.max_size_bytes
	ErrTooLarge = errors.New("message is larger than this server accepts")
	// ErrUnknownDomain: the address isn't on a domain this server hosts
	ErrUnknownDomain = errors.New("that address isn't on a domain configured here; add the domain first")
	// ErrInvalidAddress: not a plain local@domain address
	ErrInvalidAddress = errors.New("enter one address, like info@example.com")
)

// Importer stores messages in mailboxes
type Importer struct {
	Store     *mailstore.Store
	Emails    *email.Repository
	Domains   *domain.Repository
	Mailboxes *mailbox.Repository
	Log       *logger.Logger
	MaxSize   int64 // storage.max_size_bytes; 0 means no limit
	// Filter files imported mail under Spam or Promotions as inbound does;
	// nil leaves everything in the inbox
	Filter *filter.Filter
}

// Target is a mailbox messages are imported into
type Target struct {
	Domain  string // canonical domain name, as the mailstore folder
	Mailbox string // lowercase address
}

// Resolve checks that address is a mailbox on a configured domain
func (im *Importer) Resolve(ctx context.Context, address string) (Target, error) {
	addr, err := mailbox.Normalize(address)
	if err != nil {
		return Target{}, ErrInvalidAddress
	}
	d, err := im.Domains.GetByName(ctx, mailbox.DomainOf(addr))
	if err != nil {
		return Target{}, fmt.Errorf("failed to look up domain: %w", err)
	}
	if d == nil {
		return Target{}, ErrUnknownDomain
	}
	return Target{Domain: d.Name, Mailbox: addr}, nil
}

// Result is what happened to one message
type Result struct {
	ID        string `json:"id,omitempty"` // the stored email's ID; empty for a duplicate
	Duplicate bool   `json:"duplicate"`    // the mailbox already held its Message-ID
	MessageID string `json:"message_id"`
	Subject   string `json:"subject"`
	Sender    string `json:"sender"`
}

// Import stores one raw RFC-822 message in t. receivedAt is when it arrived
// at the old provider, if known (Resend says so); zero falls back to the
// message's Date header. A message whose Message-ID the mailbox already holds
// is not stored again, so imports can be repeated.
func (im *Importer) Import(ctx context.Context, t Target, raw io.Reader, receivedAt time.Time) (*Result, error) {
	if im.MaxSize > 0 {
		raw = &limitReader{r: raw, left: im.MaxSize}
	}
	stored, err := im.Store.Store(ctx, t.Domain, t.Mailbox, raw)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return nil, ErrTooLarge
		}
		return nil, fmt.Errorf("failed to store message: %w", err)
	}
	// From here on, any failure takes the file back out: an orphan .eml
	// with no row would never show up, and the next run would store it again
	discard := func() {
		if rmErr := im.Store.Delete(stored.FilePath); rmErr != nil {
			im.Log.ErrorContext(ctx, "failed to remove imported file", "file_path", stored.FilePath, "error", rmErr)
		}
	}

	headers, err := parser.ParseHeaders(im.Store.Get(stored.FilePath))
	if err != nil {
		discard()
		return nil, fmt.Errorf("not a readable email: %w", err)
	}
	res := &Result{MessageID: headers.MessageID, Subject: headers.Subject, Sender: headers.From}

	if headers.MessageID != "" {
		dup, err := im.Emails.HasMessageID(ctx, t.Mailbox, headers.MessageID)
		if err != nil {
			discard()
			return nil, err
		}
		if dup {
			discard()
			res.Duplicate = true
			return res, nil
		}
	}

	// Mail goes to whoever holds the address now; unassigned mail is kept
	// for admins, as inbound does
	owner, err := im.Mailboxes.OwnerOf(ctx, t.Mailbox)
	if err != nil {
		im.Log.ErrorContext(ctx, "failed to look up mailbox owner; importing unassigned", "mailbox", t.Mailbox, "error", err)
		owner = ""
	}

	rec := &email.Email{
		ID:         stored.ID,
		OwnerID:    owner,
		Domain:     t.Domain,
		Mailbox:    t.Mailbox,
		MessageID:  headers.MessageID,
		Sender:     headers.From,
		Recipients: headers.To,
		Subject:    headers.Subject,
		References: headers.References,
		FilePath:   stored.FilePath,
		SizeBytes:  stored.Size,
		Flags:      []string{},
		ReceivedAt: ReceivedAt(receivedAt, headers.Date, time.Now()),
	}
	text := ""
	if f, err := os.Open(im.Store.Get(stored.FilePath)); err == nil {
		text = parser.ArrivalText(f)
		f.Close()
	}
	rec.Code = parser.FindCode(headers.Subject, text)
	filing := im.Filter.File(ctx, owner, filter.Message{From: headers.From, To: headers.To, Subject: headers.Subject, Body: text}, headers.Header)
	rec.Flags = append(rec.Flags, filing.Flags...)
	if err := im.Emails.Insert(ctx, rec); err != nil {
		discard()
		return nil, fmt.Errorf("failed to save message details: %w", err)
	}
	if err := filing.Mark(ctx, stored.ID); err != nil {
		im.Log.ErrorContext(ctx, "failed to apply rules to imported email", "id", stored.ID, "error", err)
	}

	im.Log.AuditInbound(ctx, stored.ID, t.Domain, t.Mailbox, rec.Sender, stored.Size)
	res.ID = stored.ID
	return res, nil
}

// ReceivedAt picks the time an imported message sorts by. Live inbound mail
// uses its arrival time, but imported mail arrived long ago: "now" would put
// the whole import at the top of the inbox in one block.
//
//   - The old provider's own receive time, when it gives one, is what the
//     message would have had here.
//   - Otherwise the Date header, which the sender sets. A date in the future
//     would pin the message to the top of the inbox, so it is capped at now.
//     (parser.ParseHeaders already reads a missing or broken Date as now.)
func ReceivedAt(provider, dateHeader, now time.Time) time.Time {
	if !provider.IsZero() && !provider.After(now) {
		return provider
	}
	if dateHeader.IsZero() || dateHeader.After(now) {
		return now
	}
	return dateHeader
}

// limitReader fails with ErrTooLarge once more than left bytes are read
type limitReader struct {
	r    io.Reader
	left int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n, ErrTooLarge
	}
	return n, err
}
