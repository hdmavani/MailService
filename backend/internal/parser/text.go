package parser

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Limits on reading a message for its text
const (
	maxTextInput  = 25 << 20 // bytes of .eml read at most
	maxMIMEDepth  = 10       // nested multiparts followed
	maxMIMEParts  = 200      // parts looked at
	maxPartBuffer = 5 << 20  // decoded bytes kept from one text part
)

// Attachment describes a part of a message that isn't its body text
type Attachment struct {
	Index       int    `json:"index"` // position among the message's attachments, for OpenAttachment
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	SizeBytes   int    `json:"size_bytes"`           // decoded size
	ContentID   string `json:"content_id,omitempty"` // without <>; HTML refers to it as cid:
}

// Message is the readable content of an email: its headers decoded, its body
// as plain text and a list of its attachments
type Message struct {
	MessageID   string       `json:"message_id"`
	InReplyTo   string       `json:"in_reply_to,omitempty"`
	References  string       `json:"references,omitempty"`
	From        string       `json:"from"`
	ReplyTo     string       `json:"reply_to,omitempty"`
	To          string       `json:"to,omitempty"`
	Cc          string       `json:"cc,omitempty"`
	Subject     string       `json:"subject"`
	Date        string       `json:"date,omitempty"`
	Text        string       `json:"text"`
	FromHTML    bool         `json:"text_from_html,omitempty"` // the message had no plain-text part
	Truncated   bool         `json:"truncated,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// ReadText parses a raw RFC 822 message for an agent or other plain-text
// reader. The text keeps at most maxChars characters (0: no limit). Nothing
// in the message is run or fetched; HTML is reduced to its text.
func ReadText(r io.Reader, maxChars int) (*Message, error) {
	m, err := readMessage(r, nil)
	if err != nil {
		return nil, err
	}
	if maxChars > 0 && utf8.RuneCountInString(m.Text) > maxChars {
		m.Text = string([]rune(m.Text)[:maxChars])
		m.Truncated = true
	}
	return m, nil
}

// readMessage parses headers, text and attachments; seen, when set, gets the
// walker afterwards for what Message doesn't carry
func readMessage(r io.Reader, seen func(*walker)) (*Message, error) {
	msg, err := mail.ReadMessage(io.LimitReader(r, maxTextInput))
	if err != nil {
		return nil, fmt.Errorf("failed to parse email: %w", err)
	}

	h := msg.Header
	out := &Message{
		MessageID:  strings.TrimSpace(h.Get("Message-ID")),
		InReplyTo:  strings.TrimSpace(h.Get("In-Reply-To")),
		References: strings.TrimSpace(h.Get("References")),
		From:       DecodeHeader(h.Get("From")),
		ReplyTo:    DecodeHeader(h.Get("Reply-To")),
		To:         DecodeHeader(h.Get("To")),
		Cc:         DecodeHeader(h.Get("Cc")),
		Subject:    DecodeHeader(h.Get("Subject")),
		Date:       h.Get("Date"),
	}

	w := &walker{want: -1}
	w.walk(h, msg.Body, 0)

	switch {
	case w.plain != "":
		out.Text = w.plain
	case w.html != "":
		out.Text = htmlToText(w.html)
		out.FromHTML = true
	}
	out.Text = strings.TrimSpace(strings.ReplaceAll(out.Text, "\r\n", "\n"))
	out.Attachments = w.attachments
	if seen != nil {
		seen(w)
	}
	return out, nil
}

// Content is a message as an app shows it: Message, plus the HTML body as the
// sender wrote it. The HTML is not cleaned here; whoever renders it must keep
// scripts and remote content out (the apps render it in a locked-down view).
type Content struct {
	Message
	HTML string `json:"html,omitempty"`
}

// ReadContent parses a raw RFC 822 message for a mail app: decoded headers,
// the plain-text body (reduced from the HTML when there is none), the HTML
// body, and the attachments, which OpenAttachment opens by index
func ReadContent(r io.Reader) (*Content, error) {
	var w *walker
	m, err := readMessage(r, func(ww *walker) { w = ww })
	if err != nil {
		return nil, err
	}
	return &Content{Message: *m, HTML: w.html}, nil
}

// ErrNoAttachment means the message has no attachment at the index asked for
var ErrNoAttachment = errors.New("no such attachment")

// OpenAttachment finds the attachment at index (as ReadContent numbers them)
// and calls open with its description and its decoded content. Size is not
// known yet when open is called, so it is 0. Returns ErrNoAttachment when
// there is none at index, or what open returned.
func OpenAttachment(r io.Reader, index int, open func(Attachment, io.Reader) error) error {
	if index < 0 {
		return ErrNoAttachment
	}
	msg, err := mail.ReadMessage(io.LimitReader(r, maxTextInput))
	if err != nil {
		return fmt.Errorf("failed to parse email: %w", err)
	}
	w := &walker{want: index, open: open}
	w.walk(msg.Header, msg.Body, 0)
	if !w.found {
		return ErrNoAttachment
	}
	return w.openErr
}

// header is the part of a MIME header the walker reads
type header interface {
	Get(key string) string
}

type walker struct {
	parts       int
	plain, html string
	attachments []Attachment

	// With want >= 0 the walker looks for that attachment only, hands it to
	// open and stops
	want    int
	open    func(Attachment, io.Reader) error
	found   bool
	openErr error
}

// stop reports whether the walk is over
func (w *walker) stop() bool {
	return w.parts > maxMIMEParts || w.found
}

func (w *walker) walk(h header, body io.Reader, depth int) {
	if w.stop() {
		return
	}
	w.parts++
	if w.parts > maxMIMEParts {
		return
	}

	mediaType, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		mediaType, params = "text/plain", map[string]string{}
	}
	disposition, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	filename := DecodeHeader(dparams["filename"])
	if filename == "" {
		filename = DecodeHeader(params["name"])
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		if depth >= maxMIMEDepth || params["boundary"] == "" {
			return
		}
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextRawPart() // raw: the transfer encoding is decoded below
			if err != nil {
				return
			}
			w.walk(p.Header, p, depth+1)
			if w.stop() {
				return
			}
		}
	}

	decoded := decodeTransfer(h.Get("Content-Transfer-Encoding"), body)
	isText := mediaType == "text/plain" || mediaType == "text/html"
	if disposition == "attachment" || filename != "" || !isText {
		if mediaType == "message/rfc822" && filename == "" {
			filename = "forwarded message.eml"
		}
		a := Attachment{
			Index:       len(w.attachments),
			Filename:    filename,
			ContentType: mediaType,
			ContentID:   strings.Trim(strings.TrimSpace(h.Get("Content-ID")), "<>"),
		}
		if w.want >= 0 {
			if a.Index == w.want {
				w.found = true
				w.openErr = w.open(a, decoded)
				return
			}
			w.attachments = append(w.attachments, a) // counted, not read
			return
		}
		n, _ := io.Copy(io.Discard, decoded)
		a.SizeBytes = int(n)
		w.attachments = append(w.attachments, a)
		return
	}
	if w.want >= 0 {
		return // looking for an attachment: text isn't kept
	}

	raw, _ := io.ReadAll(io.LimitReader(decoded, maxPartBuffer))
	text := toUTF8(raw, params["charset"])
	// The first body of each kind wins; later ones are usually quoted copies
	if mediaType == "text/plain" && w.plain == "" {
		w.plain = text
	} else if mediaType == "text/html" && w.html == "" {
		w.html = text
	}
}

func decodeTransfer(encoding string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, &base64Cleaner{r: r})
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	}
	return r
}

// base64Cleaner drops the line breaks and spaces base64 bodies are wrapped with
type base64Cleaner struct{ r io.Reader }

func (c *base64Cleaner) Read(p []byte) (int, error) {
	for {
		n, err := c.r.Read(p)
		k := 0
		for _, b := range p[:n] {
			if b != '\r' && b != '\n' && b != ' ' && b != '\t' {
				p[k] = b
				k++
			}
		}
		if k > 0 || err != nil {
			return k, err
		}
	}
}

// toUTF8 converts a text part to UTF-8. Latin-1 and Windows-1252, the common
// legacy charsets, are converted; anything else invalid is replaced.
func toUTF8(b []byte, charset string) string {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "iso-8859-1", "latin1", "latin-1", "windows-1252", "cp1252", "iso-8859-15":
		if !utf8.Valid(b) {
			var sb strings.Builder
			for _, c := range b {
				sb.WriteRune(rune(c))
			}
			return sb.String()
		}
	}
	return strings.ToValidUTF8(string(b), "�")
}

var (
	htmlDropBlocks = regexp.MustCompile(`(?is)<(script|style|head|title)\b[^>]*>.*?</(script|style|head|title)\s*>`)
	htmlComments   = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlBreaks     = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|tr|li|h[1-6]|blockquote|table|pre)\s*>`)
	htmlItems      = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	// A block that opens mid-line ("Name<div>Company</div>", as editors
	// write a new line) starts a new line, without doubling one already there
	htmlBlockOpens = regexp.MustCompile(`(?i)<(p|div|tr|h[1-6]|blockquote|table|pre)\b[^>]*>`)
	blockMarks     = regexp.MustCompile(`(?:\n[ \t]*)*\x00`)
	htmlTags       = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRuns      = regexp.MustCompile(`[ \t\x{00A0}]+`)
	blankLines     = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// htmlToText reduces an HTML body to readable text
func htmlToText(s string) string {
	s = htmlDropBlocks.ReplaceAllString(s, "")
	s = htmlComments.ReplaceAllString(s, "")
	s = htmlBreaks.ReplaceAllString(s, "\n")
	s = htmlItems.ReplaceAllString(s, "\n- ")
	s = htmlBlockOpens.ReplaceAllString(s, "\x00")
	s = htmlTags.ReplaceAllString(s, "")
	s = blockMarks.ReplaceAllString(s, "\n")
	s = html.UnescapeString(s)
	s = spaceRuns.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
}

// HTMLToText reduces HTML to readable plain text, as the mobile apps need
// for a signature written in the dashboard's editor
func HTMLToText(s string) string {
	return strings.TrimSpace(htmlToText(s))
}
