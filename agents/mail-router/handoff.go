package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Handoff sends routed messages to topic agents
type Handoff struct {
	base    string // MailService's address, for links
	secrets map[string]string
	client  *http.Client
	now     func() time.Time
}

func NewHandoff(base string, secrets map[string]string) *Handoff {
	return &Handoff{
		base:    base,
		secrets: secrets,
		client: &http.Client{
			Timeout: 30 * time.Second,
			// A redirect would carry the message somewhere not configured
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now: time.Now,
	}
}

// Event is the JSON body a topic agent receives
type Event struct {
	ID        string    `json:"id"`   // the email's ID: the same on every retry, so an agent can skip repeats
	Type      string    `json:"type"` // email.routed
	CreatedAt time.Time `json:"created_at"`
	Topic     string    `json:"topic"`
	// What the router's classifier found. Like the email, it comes from an
	// outsider's text: check it before acting on it.
	Confidence float64           `json:"confidence"`
	Summary    string            `json:"summary"`
	Details    map[string]string `json:"details"`
	Email      EventEmail        `json:"email"`
}

type EventEmail struct {
	ID          string       `json:"id"`
	Mailbox     string       `json:"mailbox"`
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
	ContentURL  string       `json:"content_url"` // GET with an agent token (mail:read) for the full message
}

// Send POSTs the event, signed like MailService's own webhooks:
// X-Router-Signature is sha256= and the hex HMAC-SHA256 of the timestamp,
// a ".", and the body.
func (h *Handoff) Send(ctx context.Context, t *Topic, job *Job, c *Content) error {
	ev := Event{
		ID:         job.EmailID,
		Type:       "email.routed",
		CreatedAt:  h.now().UTC(),
		Topic:      t.Name,
		Confidence: job.Result.Confidence,
		Summary:    job.Result.Summary,
		Details:    job.Result.Details,
		Email: EventEmail{
			ID: job.EmailID, Mailbox: job.Mailbox, MessageID: c.MessageID,
			From: c.From, ReplyTo: c.ReplyTo, To: c.To, Cc: c.Cc, Subject: c.Subject, Date: c.Date,
			Text: c.Text, Truncated: c.Truncated, Attachments: c.Attachments,
			ContentURL: h.base + "/api/emails/" + url.PathEscape(job.EmailID) + "/content",
		},
	}
	if ev.Details == nil {
		ev.Details = map[string]string{}
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	ts := strconv.FormatInt(h.now().Unix(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.Agent.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "MailService-Router/1")
	req.Header.Set("X-Router-Event", ev.Type)
	req.Header.Set("X-Router-Delivery", ev.ID)
	req.Header.Set("X-Router-Topic", t.Name)
	req.Header.Set("X-Router-Timestamp", ts)
	req.Header.Set("X-Router-Signature", Sign(h.secrets[t.Name], ts, body))
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("handoff to %s agent: %w", t.Name, err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("handoff to %s agent: answered %s", t.Name, resp.Status)
	}
	return nil
}

// Sign is the signature scheme MailService webhooks and router handoffs share
func Sign(secret, ts string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts))
	m.Write([]byte("."))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Verify checks a signature and that its timestamp is within 5 minutes
func Verify(secret, ts, sig string, body []byte, now time.Time) bool {
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	if d := now.Unix() - n; d > 300 || d < -300 {
		return false
	}
	return hmac.Equal([]byte(Sign(secret, ts, body)), []byte(sig))
}
