package outbound

import (
	"bytes"
	"net/mail"
	"strings"
	"testing"
)

// The stored Sent copy, with its Bcc header taken out, is what the
// recipients would have got from Message(false)
func TestWithoutBcc(t *testing.T) {
	req := &SendRequest{
		From:       &mail.Address{Name: "Ann", Address: "ann@example.com"},
		To:         []*mail.Address{{Address: "to@example.org"}},
		Cc:         []*mail.Address{{Address: "cc@example.org"}},
		Bcc:        []*mail.Address{{Name: "Secret One", Address: "b1@example.org"}, {Address: "b2@example.org"}},
		Subject:    "Plans",
		Body:       "<p>Bcc: not a header</p>",
		MessageID:  "<m1@example.com>",
		InReplyTo:  "<p1@example.org>",
		References: []string{"<r1@example.org>", "<p1@example.org>"},
	}
	stored, err := req.Message(true)
	if err != nil {
		t.Fatal(err)
	}
	want, err := req.Message(false)
	if err != nil {
		t.Fatal(err)
	}
	if got := WithoutBcc(stored); !bytes.Equal(got, want) {
		t.Fatalf("WithoutBcc:\n%s\nwant:\n%s", got, want)
	}

	// A folded Bcc goes with its continuation lines
	folded := []byte("From: a@x\r\nBcc: one@x,\r\n two@x\r\nSubject: s\r\n\r\nbody\r\n")
	if got := string(WithoutBcc(folded)); got != "From: a@x\r\nSubject: s\r\n\r\nbody\r\n" {
		t.Errorf("folded Bcc: %q", got)
	}

	back, err := RequestFromMessage(stored)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(back.Envelope(), ","); got != "to@example.org,cc@example.org,b1@example.org,b2@example.org" {
		t.Errorf("envelope = %s", got)
	}
	if back.Subject != "Plans" || back.MessageID != "<m1@example.com>" || back.InReplyTo != "<p1@example.org>" || len(back.References) != 2 {
		t.Errorf("rebuilt request = %+v", back)
	}
	if msg, _ := back.Message(false); !bytes.Equal(msg, want) {
		t.Error("the rebuilt request doesn't send the stored message")
	}
}
