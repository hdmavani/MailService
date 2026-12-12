package parser

import (
	"bufio"
	"fmt"
	"mime"
	"net/mail"
	"os"
	"strings"
	"time"
)

// Headers represents parsed email headers
type Headers struct {
	MessageID string
	From      string
	To        []string // Combined To and Cc
	Subject   string
	Date      time.Time
	// Message-IDs from In-Reply-To and References, each as "<id>": the
	// messages this one answers (see email.Repository.AssignThread)
	References []string
	// Every header field, for filing the message (internal/filter)
	Header mail.Header
}

// ParseHeaders extracts headers from an .eml file
// This performs lightweight header-only parsing, no full MIME parsing
func ParseHeaders(emlPath string) (*Headers, error) {
	// Open email file
	file, err := os.Open(emlPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open email file: %w", err)
	}
	defer file.Close()

	// Parse email message
	msg, err := mail.ReadMessage(bufio.NewReader(file))
	if err != nil {
		return nil, fmt.Errorf("failed to parse email: %w", err)
	}

	headers := &Headers{Header: msg.Header}

	// Extract Message-ID
	headers.MessageID = msg.Header.Get("Message-ID")
	headers.References = References(msg.Header)

	// Extract From
	headers.From = DecodeHeader(msg.Header.Get("From"))

	// Extract To and Cc (combine into recipients array)
	headers.To = extractRecipients(msg.Header)

	// Extract Subject
	headers.Subject = DecodeHeader(msg.Header.Get("Subject"))

	// Extract and parse Date
	if dateStr := msg.Header.Get("Date"); dateStr != "" {
		if parsedDate, err := mail.ParseDate(dateStr); err == nil {
			headers.Date = parsedDate
		} else {
			// If date parsing fails, use current time as fallback
			headers.Date = time.Now()
		}
	} else {
		headers.Date = time.Now()
	}

	return headers, nil
}

// extractRecipients combines To and Cc headers into a single list
func extractRecipients(header mail.Header) []string {
	recipients := []string{}

	// Extract To addresses
	if to := header.Get("To"); to != "" {
		recipients = append(recipients, splitAddresses(to)...)
	}

	// Extract Cc addresses
	if cc := header.Get("Cc"); cc != "" {
		recipients = append(recipients, splitAddresses(cc)...)
	}

	return recipients
}

// splitAddresses splits a comma-separated list of email addresses
func splitAddresses(addresses string) []string {
	var result []string

	for _, addr := range strings.Split(addresses, ",") {
		trimmed := strings.TrimSpace(addr)
		if trimmed != "" {
			result = append(result, DecodeHeader(trimmed))
		}
	}

	return result
}

// headerDecoder handles UTF-8, ISO-8859-1 and US-ASCII encoded-words; the
// dashboard decodes words in other charsets for display
var headerDecoder = new(mime.WordDecoder)

// DecodeHeader turns RFC 2047 encoded-words ("=?UTF-8?B?...?=", used for
// non-ASCII names and subjects) into text. Values it can't decode are
// returned unchanged.
func DecodeHeader(s string) string {
	if !strings.Contains(s, "=?") {
		return s
	}
	decoded, err := headerDecoder.DecodeHeader(s)
	if err != nil {
		return s
	}
	return decoded
}

// References lists the Message-IDs a message refers to, from In-Reply-To and
// References, each once and as "<id>"
func References(h mail.Header) []string {
	return MessageIDs(h.Get("In-Reply-To") + " " + h.Get("References"))
}

// MessageIDs finds the "<id>" tokens in s (a header value, or several),
// each once, in order. A bare value without angle brackets counts as one ID.
func MessageIDs(s string) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 998 || strings.ContainsAny(id, " \t\r\n<>") {
			return
		}
		id = "<" + id + ">"
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	rest := s
	found := false
	for {
		start := strings.IndexByte(rest, '<')
		if start < 0 {
			break
		}
		end := strings.IndexByte(rest[start:], '>')
		if end < 0 {
			break
		}
		add(rest[start+1 : start+end])
		found = true
		rest = rest[start+end+1:]
	}
	if !found {
		add(s)
	}
	return ids
}

// NormalizeMessageID is id as "<id>", or "" when it isn't one
func NormalizeMessageID(id string) string {
	if ids := MessageIDs(id); len(ids) > 0 {
		return ids[0]
	}
	return ""
}
