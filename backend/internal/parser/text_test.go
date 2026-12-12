package parser

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReadTextMultipart(t *testing.T) {
	raw := strings.Join([]string{
		"From: =?UTF-8?Q?Ren=C3=A9e?= <renee@example.org>",
		"To: alice@team.example",
		"Subject: =?UTF-8?B?SGVsbG8g8J+Riw==?=",
		"Message-ID: <abc@example.org>",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="outer"`,
		"",
		"--outer",
		`Content-Type: multipart/alternative; boundary="inner"`,
		"",
		"--inner",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"Caf=C3=A9 at nine.=",
		"",
		"--inner",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<p>Caf&eacute; at <b>nine</b>.</p>",
		"--inner--",
		"--outer",
		`Content-Type: application/pdf; name="plan.pdf"`,
		"Content-Disposition: attachment; filename=\"plan.pdf\"",
		"Content-Transfer-Encoding: base64",
		"",
		"JVBERi0x",
		"LjQK",
		"--outer--",
		"",
	}, "\r\n")

	m, err := ReadText(strings.NewReader(raw), 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.Subject != "Hello 👋" || !strings.Contains(m.From, "Renée") || m.MessageID != "<abc@example.org>" {
		t.Fatalf("headers = %+v", m)
	}
	if m.Text != "Café at nine." || m.FromHTML {
		t.Fatalf("text = %q (from html %v)", m.Text, m.FromHTML)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Filename != "plan.pdf" || m.Attachments[0].SizeBytes != 9 {
		t.Fatalf("attachments = %+v", m.Attachments)
	}
}

func TestReadTextHTMLOnlyAndTruncation(t *testing.T) {
	raw := "From: a@example.org\r\nSubject: hi\r\nContent-Type: text/html\r\n\r\n" +
		"<html><head><style>p{}</style></head><body><script>alert(1)</script><p>One</p><p>Two &amp; three</p></body></html>"
	m, err := ReadText(strings.NewReader(raw), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !m.FromHTML || m.Text != "One\nTwo & three" {
		t.Fatalf("text = %q", m.Text)
	}

	m, err = ReadText(strings.NewReader(raw), 3)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "One" || !m.Truncated {
		t.Fatalf("truncated text = %q (%v)", m.Text, m.Truncated)
	}
}

const contentFixture = "From: a@example.org\r\nTo: b@example.org\r\nSubject: Plans\r\nMIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=\"m\"\r\n\r\n" +
	"--m\r\nContent-Type: multipart/related; boundary=\"r\"\r\n\r\n" +
	"--r\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>See <img src=\"cid:logo@x\"></p>\r\n" +
	"--r\r\nContent-Type: image/png\r\nContent-ID: <logo@x>\r\nContent-Transfer-Encoding: base64\r\n\r\niVBORw==\r\n" +
	"--r--\r\n" +
	"--m\r\nContent-Type: text/csv; name=\"q1.csv\"\r\nContent-Disposition: attachment; filename=\"q1.csv\"\r\n\r\na,b\r\n1,2\r\n" +
	"--m--\r\n"

func TestReadContentKeepsHTMLAndNumbersAttachments(t *testing.T) {
	c, err := ReadContent(strings.NewReader(contentFixture))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.HTML, `<img src="cid:logo@x">`) {
		t.Fatalf("html = %q", c.HTML)
	}
	if c.Text != "See" || !c.FromHTML {
		t.Fatalf("text = %q (from html %v)", c.Text, c.FromHTML)
	}
	if len(c.Attachments) != 2 {
		t.Fatalf("attachments = %+v", c.Attachments)
	}
	logo, csv := c.Attachments[0], c.Attachments[1]
	if logo.Index != 0 || logo.ContentID != "logo@x" || logo.ContentType != "image/png" || logo.SizeBytes != 4 {
		t.Errorf("logo = %+v", logo)
	}
	if csv.Index != 1 || csv.Filename != "q1.csv" || csv.SizeBytes != 8 {
		t.Errorf("csv = %+v", csv)
	}
}

func TestOpenAttachment(t *testing.T) {
	var got Attachment
	var body []byte
	err := OpenAttachment(strings.NewReader(contentFixture), 1, func(a Attachment, r io.Reader) error {
		got = a
		var err error
		body, err = io.ReadAll(r)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Filename != "q1.csv" || got.Index != 1 || string(body) != "a,b\r\n1,2" {
		t.Fatalf("attachment %+v body %q", got, body)
	}

	err = OpenAttachment(strings.NewReader(contentFixture), 0, func(a Attachment, r io.Reader) error {
		body, _ = io.ReadAll(r)
		return nil
	})
	if err != nil || string(body) != "\x89PNG" {
		t.Fatalf("logo: %v %q", err, body)
	}

	for _, i := range []int{-1, 2} {
		called := false
		err := OpenAttachment(strings.NewReader(contentFixture), i, func(Attachment, io.Reader) error { called = true; return nil })
		if !errors.Is(err, ErrNoAttachment) || called {
			t.Errorf("index %d: err %v called %v", i, err, called)
		}
	}
}

func TestMessageIDs(t *testing.T) {
	got := MessageIDs("<a@x> <b@y>\r\n <a@x>   junk <c@z>")
	want := []string{"<a@x>", "<b@y>", "<c@z>"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("MessageIDs = %v", got)
	}
	if got := MessageIDs("bare@id"); len(got) != 1 || got[0] != "<bare@id>" {
		t.Errorf("bare = %v", got)
	}
	if got := MessageIDs("two words"); len(got) != 0 {
		t.Errorf("not an id = %v", got)
	}
	if NormalizeMessageID(" <m@h> ") != "<m@h>" || NormalizeMessageID("") != "" {
		t.Error("NormalizeMessageID")
	}
}

func TestHTMLToText(t *testing.T) {
	for in, want := range map[string]string{
		"Milo Varga<div>Team Example</div>":               "Milo Varga\nTeam Example",
		"<div>One</div><div>Two</div>":                    "One\nTwo",
		"<div>One</div>\n  <div>Two</div>":                "One\nTwo",
		"<p>Para one</p><p><br></p><p>Para two</p>":       "Para one\n\nPara two",
		"Name<br>Title<br><a href=\"https://x\">Site</a>": "Name\nTitle\nSite",
	} {
		if got := HTMLToText(in); got != want {
			t.Errorf("HTMLToText(%q) = %q, want %q", in, got, want)
		}
	}
}
