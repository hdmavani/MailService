package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// MailService is the part of MailService's REST API the router uses, with an
// agent token: mail:read to list and read, mail:modify to tag.
type MailService struct {
	base   string
	token  string
	client *http.Client

	mu   sync.Mutex
	tags map[string]string // lowercase name -> ID
}

func NewMailService(base, token string) *MailService {
	return &MailService{base: base, token: token, client: &http.Client{Timeout: 30 * time.Second}}
}

// ErrNotFound: the message is gone or this token's account doesn't read it
var ErrNotFound = errors.New("not found")

// Content is GET /api/emails/{id}/content
type Content struct {
	MessageID   string       `json:"message_id"`
	From        string       `json:"from"`
	ReplyTo     string       `json:"reply_to,omitempty"`
	To          string       `json:"to,omitempty"`
	Cc          string       `json:"cc,omitempty"`
	Subject     string       `json:"subject"`
	Date        string       `json:"date,omitempty"`
	Text        string       `json:"text"`
	Truncated   bool         `json:"truncated,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

type Attachment struct {
	Index       int    `json:"index"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	SizeBytes   int    `json:"size_bytes"`
}

// Listed is one row of GET /api/emails
type Listed struct {
	ID         string    `json:"id"`
	Mailbox    string    `json:"mailbox"`
	Sender     string    `json:"sender"`
	Subject    string    `json:"subject"`
	ReceivedAt time.Time `json:"received_at"`
}

func (m *MailService) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

// Content reads a message's headers, text and attachment list
func (m *MailService) Content(ctx context.Context, id string) (*Content, error) {
	var c Content
	if err := m.do(ctx, http.MethodGet, "/api/emails/"+url.PathEscape(id)+"/content", nil, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// List gives a folder's newest messages
func (m *MailService) List(ctx context.Context, folder string, limit int) ([]Listed, error) {
	var out struct {
		Emails []Listed `json:"emails"`
	}
	q := url.Values{"folder": {folder}, "limit": {fmt.Sprint(limit)}}
	if err := m.do(ctx, http.MethodGet, "/api/emails?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.Emails, nil
}

// Tag puts the named tag on a message, creating the tag the first time
func (m *MailService) Tag(ctx context.Context, emailID, name, color string) error {
	id, err := m.tagID(ctx, name, color)
	if err != nil {
		return err
	}
	return m.do(ctx, http.MethodPost, "/api/emails/"+url.PathEscape(emailID)+"/tags/"+url.PathEscape(id), nil, nil)
}

func (m *MailService) tagID(ctx context.Context, name, color string) (string, error) {
	key := strings.ToLower(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.tags[key]; ok {
		return id, nil
	}
	var list []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := m.do(ctx, http.MethodGet, "/api/tags", nil, &list); err != nil {
		return "", err
	}
	m.tags = map[string]string{}
	for _, t := range list {
		m.tags[strings.ToLower(t.Name)] = t.ID
	}
	if id, ok := m.tags[key]; ok {
		return id, nil
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := m.do(ctx, http.MethodPost, "/api/tags", map[string]string{"name": name, "color": color}, &made); err != nil {
		return "", err
	}
	m.tags[key] = made.ID
	return made.ID, nil
}
