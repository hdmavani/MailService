package outbound

import (
	"bytes"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/hdmavani/MailService/internal/parser"
)

// WithoutBcc returns a stored message (the Sent copy, written with
// Message(true)) without its Bcc header field, continuation lines included:
// what the recipients get. The body is untouched.
func WithoutBcc(raw []byte) []byte {
	// The header ends at the first blank line; the body (from that line on)
	// is copied as it is
	end := bytes.Index(raw, []byte("\r\n\r\n"))
	if end < 0 {
		end = bytes.Index(raw, []byte("\n\n"))
	}
	if end < 0 {
		end = len(raw)
	}
	head, body := raw[:end], raw[end:]

	var out bytes.Buffer
	skipping := false
	for _, line := range bytes.SplitAfter(head, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' { // a new field, not a folded line
			name, _, _ := bytes.Cut(line, []byte(":"))
			skipping = strings.EqualFold(strings.TrimSpace(string(name)), "Bcc")
		}
		if !skipping {
			out.Write(line)
		}
	}
	kept := bytes.TrimRight(out.Bytes(), "\r\n")
	return append(append([]byte{}, kept...), body...)
}

// RequestFromMessage rebuilds a send request from a stored message, to send
// it now: the envelope (To, Cc and Bcc), and what local delivery records
// (From, Subject, Message-ID, In-Reply-To, References). The message itself
// goes out as stored, without its Bcc header.
func RequestFromMessage(raw []byte) (*SendRequest, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("stored message can't be read: %w", err)
	}
	h := msg.Header
	from, err := mail.ParseAddress(h.Get("From"))
	if err != nil {
		return nil, fmt.Errorf("stored message has no valid From: %w", err)
	}
	req := &SendRequest{
		From:       from,
		Subject:    parser.DecodeHeader(h.Get("Subject")),
		MessageID:  strings.TrimSpace(h.Get("Message-ID")),
		References: parser.MessageIDs(h.Get("References")),
		Raw:        WithoutBcc(raw),
	}
	if ids := parser.MessageIDs(h.Get("In-Reply-To")); len(ids) > 0 {
		req.InReplyTo = ids[0]
	}
	for _, field := range []struct {
		name string
		into *[]*mail.Address
	}{{"To", &req.To}, {"Cc", &req.Cc}, {"Bcc", &req.Bcc}} {
		if v := h.Get(field.name); v != "" {
			list, err := mail.ParseAddressList(v)
			if err != nil {
				return nil, fmt.Errorf("stored message has an unreadable %s: %w", field.name, err)
			}
			*field.into = list
		}
	}
	if len(req.Envelope()) == 0 {
		return nil, errors.New("stored message has no recipients")
	}
	return req, nil
}
