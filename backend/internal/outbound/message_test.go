package outbound

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
)

func addrs(t *testing.T, s string) []*mail.Address {
	t.Helper()
	list, err := ParseAddressList(s)
	if err != nil {
		t.Fatalf("parsing %q: %v", s, err)
	}
	return list
}

func build(t *testing.T, req *SendRequest, withBcc bool) *mail.Message {
	t.Helper()
	raw, err := req.Message(withBcc)
	if err != nil {
		t.Fatalf("building message: %v", err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Errorf("line of %d bytes exceeds the SMTP limit", len(line))
		}
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("message does not parse: %v", err)
	}
	return msg
}

func TestMessageKeepsHeadersOnOneLine(t *testing.T) {
	raw, err := (&SendRequest{
		From:       &mail.Address{Address: "a@example.com"},
		To:         addrs(t, "b@example.com"),
		Subject:    "Hi\r\nBcc: victim@example.com",
		References: []string{"<x@example.com>\r\nX-Injected: yes"},
		Body:       "body",
	}).Message(false)
	if err != nil {
		t.Fatal(err)
	}
	headers, _, _ := strings.Cut(string(raw), "\r\n\r\n")
	for _, line := range strings.Split(headers, "\r\n") {
		if strings.HasPrefix(line, "Bcc:") || strings.HasPrefix(line, "X-Injected:") {
			t.Errorf("injected header line %q", line)
		}
	}
}

func TestMessageCarriesAttachments(t *testing.T) {
	pdf := bytes.Repeat([]byte{0x00, 0xff, 0x25, 0x50, 0x44, 0x46}, 5000)
	msg := build(t, &SendRequest{
		From:      &mail.Address{Name: "Ann Lee", Address: "ann@example.com"},
		To:        addrs(t, "b@example.com"),
		Subject:   "Invoice",
		Body:      "<p>Attached.</p>",
		MessageID: "<id-1@example.com>",
		Attachments: []Attachment{
			{Filename: "invoice.pdf", ContentType: "application/pdf", Content: pdf},
			{Filename: "../../etc/रिपोर्ट.txt", ContentType: "not a media type", Content: []byte("hello")},
		},
	}, false)

	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("Content-Type = %q (%v), want multipart/mixed", msg.Header.Get("Content-Type"), err)
	}
	if got := msg.Header.Get("Message-ID"); got != "<id-1@example.com>" {
		t.Errorf("Message-ID = %q", got)
	}

	// multipart.Reader decodes quoted-printable itself; base64 is left to us
	reader := multipart.NewReader(msg.Body, params["boundary"])
	type part struct {
		name, contentType string
		content           []byte
	}
	var parts []part
	for {
		p, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("reading part: %v", err)
		}
		content, _ := io.ReadAll(p)
		if p.Header.Get("Content-Transfer-Encoding") == "base64" {
			decoded, err := io.ReadAll(newBase64Reader(content))
			if err != nil {
				t.Fatalf("decoding attachment: %v", err)
			}
			content = decoded
		}
		parts = append(parts, part{p.FileName(), p.Header.Get("Content-Type"), content})
	}

	if len(parts) != 3 {
		t.Fatalf("message has %d parts, want body + 2 attachments", len(parts))
	}
	if got := string(parts[0].content); got != "<p>Attached.</p>" {
		t.Errorf("body = %q", got)
	}
	if parts[1].name != "invoice.pdf" || parts[1].contentType != "application/pdf" || !bytes.Equal(parts[1].content, pdf) {
		t.Errorf("first attachment arrived as %q (%s), %d bytes", parts[1].name, parts[1].contentType, len(parts[1].content))
	}
	if parts[2].name != "रिपोर्ट.txt" || parts[2].contentType != "application/octet-stream" || string(parts[2].content) != "hello" {
		t.Errorf("second attachment arrived as %q (%s) %q", parts[2].name, parts[2].contentType, parts[2].content)
	}
}

func TestMessageAddressesAndBcc(t *testing.T) {
	req := &SendRequest{
		From:    &mail.Address{Name: "Ann Lee", Address: "ann@example.com"},
		To:      addrs(t, "Bob <b@example.com>, c@example.com"),
		Cc:      addrs(t, "d@example.com"),
		Bcc:     addrs(t, "secret@example.com, B@example.com"),
		Subject: "नमस्ते",
		Body:    strings.Repeat("long line without a break ", 200),
	}

	if got, want := strings.Join(req.Envelope(), " "), "b@example.com c@example.com d@example.com secret@example.com"; got != want {
		t.Errorf("envelope = %q, want %q", got, want)
	}

	sent := build(t, req, false)
	if sent.Header.Get("Bcc") != "" {
		t.Errorf("message handed to the relay exposes Bcc: %q", sent.Header.Get("Bcc"))
	}
	from, err := mail.ParseAddress(sent.Header.Get("From"))
	if err != nil || from.Name != "Ann Lee" || from.Address != "ann@example.com" {
		t.Errorf("From = %q (%v)", sent.Header.Get("From"), err)
	}
	to, err := sent.Header.AddressList("To")
	if err != nil || len(to) != 2 || to[0].Name != "Bob" {
		t.Errorf("To = %q (%v)", sent.Header.Get("To"), err)
	}
	if subject, _ := new(mime.WordDecoder).DecodeHeader(sent.Header.Get("Subject")); subject != "नमस्ते" {
		t.Errorf("Subject decodes to %q", subject)
	}

	if kept := build(t, req, true); !strings.Contains(kept.Header.Get("Bcc"), "secret@example.com") {
		t.Errorf("stored copy lost Bcc: %q", kept.Header.Get("Bcc"))
	}
}

func TestValidate(t *testing.T) {
	from := &mail.Address{Address: "a@example.com"}
	if err := (&SendRequest{From: from}).Validate(); err != ErrNoRecipients {
		t.Errorf("no recipients: got %v", err)
	}

	var many []string
	for i := 0; i <= MaxRecipients; i++ {
		many = append(many, "u"+strings.Repeat("x", i)+"@example.com")
	}
	if err := (&SendRequest{From: from, To: addrs(t, strings.Join(many, ","))}).Validate(); err != ErrTooManyRecipients {
		t.Errorf("%d recipients: got %v", len(many), err)
	}

	if _, err := ParseAddressList("not an address"); err == nil {
		t.Error("malformed address was accepted")
	}
}

func newBase64Reader(encoded []byte) io.Reader {
	return base64.NewDecoder(base64.StdEncoding, bytes.NewReader(bytes.ReplaceAll(encoded, []byte("\r\n"), nil)))
}

func TestRelayRecipientsDefaultsToTheEnvelope(t *testing.T) {
	to, _ := ParseAddressList("a@here.example, B@there.example")
	bcc, _ := ParseAddressList("c@there.example")
	req := &SendRequest{To: to, Bcc: bcc}

	if got := strings.Join(req.RelayRecipients(), ","); got != "a@here.example,B@there.example,c@there.example" {
		t.Errorf("without RelayTo = %q, want the whole envelope", got)
	}
	req.RelayTo = []string{"B@there.example", "c@there.example"}
	if got := strings.Join(req.RelayRecipients(), ","); got != "B@there.example,c@there.example" {
		t.Errorf("with RelayTo = %q, want only the outside addresses", got)
	}
}
