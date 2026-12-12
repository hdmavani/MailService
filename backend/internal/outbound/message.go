package outbound

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
)

// MaxRecipients caps To, Cc and Bcc together for one message
const MaxRecipients = 50

var (
	ErrNoRecipients      = errors.New("at least one recipient is required")
	ErrTooManyRecipients = fmt.Errorf("a message can have at most %d recipients", MaxRecipients)
)

// ParseAddressList parses addresses written as header text: bare
// ("a@example.org"), with a display name ("Ann <a@example.org>"), or several
// separated by commas. Empty entries are skipped.
func ParseAddressList(values ...string) ([]*mail.Address, error) {
	var out []*mail.Address
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			continue
		}
		list, err := mail.ParseAddressList(v)
		if err != nil {
			return nil, fmt.Errorf("invalid address %q", v)
		}
		out = append(out, list...)
	}
	return out, nil
}

// Envelope returns the bare addresses the message is delivered to: To, Cc and
// Bcc with duplicates removed.
func (r *SendRequest) Envelope() []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]*mail.Address{r.To, r.Cc, r.Bcc} {
		for _, a := range list {
			key := strings.ToLower(a.Address)
			if !seen[key] {
				seen[key] = true
				out = append(out, a.Address)
			}
		}
	}
	return out
}

// RelayRecipients returns the addresses the relay should deliver to: RelayTo
// when it is set, otherwise the whole envelope
func (r *SendRequest) RelayRecipients() []string {
	if r.RelayTo != nil {
		return r.RelayTo
	}
	return r.Envelope()
}

// Validate checks the parts of a request that every provider needs
func (r *SendRequest) Validate() error {
	if r.From == nil {
		return errors.New("sender address is required")
	}
	n := len(r.Envelope())
	if n == 0 {
		return ErrNoRecipients
	}
	if n > MaxRecipients {
		return ErrTooManyRecipients
	}
	return nil
}

// Message renders the request as an RFC 5322 message. The copy kept in the
// Sent folder includes the Bcc header (withBcc); the copy handed to the relay
// must not, or every recipient would see the blind copies.
func (r *SendRequest) Message(withBcc bool) ([]byte, error) {
	if r.Raw != nil {
		if withBcc {
			return nil, errors.New("a stored message has no Bcc header to restore")
		}
		return r.Raw, nil
	}
	var b bytes.Buffer

	header := func(name, value string) {
		fmt.Fprintf(&b, "%s: %s\r\n", name, headerValue(value))
	}
	addresses := func(name string, list []*mail.Address) {
		if len(list) == 0 {
			return
		}
		parts := make([]string, len(list))
		for i, a := range list {
			parts[i] = a.String()
		}
		header(name, strings.Join(parts, ", "))
	}

	date := r.Date
	if date.IsZero() {
		date = time.Now()
	}

	header("From", r.From.String())
	addresses("To", r.To)
	addresses("Cc", r.Cc)
	if withBcc {
		addresses("Bcc", r.Bcc)
	}
	header("Subject", mime.QEncoding.Encode("utf-8", headerValue(r.Subject)))
	header("Date", date.Format(time.RFC1123Z))
	if r.MessageID != "" {
		header("Message-ID", angle(r.MessageID))
	}
	if r.InReplyTo != "" {
		header("In-Reply-To", angle(r.InReplyTo))
	}
	if len(r.References) > 0 {
		refs := make([]string, len(r.References))
		for i, ref := range r.References {
			refs[i] = angle(ref)
		}
		header("References", strings.Join(refs, " "))
	}
	header("MIME-Version", "1.0")

	if len(r.Attachments) == 0 {
		header("Content-Type", "text/html; charset=UTF-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := writeQuotedPrintable(&b, r.Body); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}

	mw := multipart.NewWriter(&b)
	header("Content-Type", mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": mw.Boundary()}))
	b.WriteString("\r\n")

	body, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/html; charset=UTF-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to write message body: %w", err)
	}
	if err := writeQuotedPrintable(body, r.Body); err != nil {
		return nil, err
	}

	for _, a := range r.Attachments {
		part, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {attachmentType(a.ContentType)},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": attachmentName(a.Filename)})},
		})
		if err != nil {
			return nil, fmt.Errorf("failed to write attachment %q: %w", a.Filename, err)
		}
		writeBase64(part, a.Content)
	}

	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("failed to finish message: %w", err)
	}
	return b.Bytes(), nil
}

// headerValue strips line breaks so a value can't start a header of its own.
// Callers already reject them; this keeps the message well-formed regardless.
var headerValue = strings.NewReplacer("\r", "", "\n", "").Replace

// angle wraps a message ID in angle brackets unless it already has them
func angle(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "<") {
		return id
	}
	return "<" + id + ">"
}

// attachmentType returns a well-formed media type for an uploaded file. The
// browser's value is used when it parses; anything else is sent as opaque bytes.
func attachmentType(contentType string) string {
	if mediaType, params, err := mime.ParseMediaType(contentType); err == nil {
		if formatted := mime.FormatMediaType(mediaType, params); formatted != "" {
			return formatted
		}
	}
	return "application/octet-stream"
}

// attachmentName keeps only the file name: no directories, no line breaks
func attachmentName(name string) string {
	name = headerValue(name)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if strings.TrimSpace(name) == "" {
		return "attachment"
	}
	return name
}

// writeQuotedPrintable encodes the HTML body so no line exceeds SMTP's length
// limit, whatever the editor produced
func writeQuotedPrintable(w io.Writer, body string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(body)); err != nil {
		return fmt.Errorf("failed to encode message body: %w", err)
	}
	if err := qp.Close(); err != nil {
		return fmt.Errorf("failed to encode message body: %w", err)
	}
	return nil
}

// writeBase64 writes content as base64 in 76-character lines (RFC 2045)
func writeBase64(w io.Writer, content []byte) {
	const lineLength = 76
	encoded := base64.StdEncoding.EncodeToString(content)
	for len(encoded) > lineLength {
		w.Write([]byte(encoded[:lineLength]))
		w.Write([]byte("\r\n"))
		encoded = encoded[lineLength:]
	}
	if len(encoded) > 0 {
		w.Write([]byte(encoded))
		w.Write([]byte("\r\n"))
	}
}
