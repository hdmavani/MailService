// Package webhook tells an account's own HTTPS endpoints when mail arrives.
//
// Events are written to webhook_deliveries when a message is stored and sent
// by Run in the background, so receiving mail never waits on someone else's
// server. Delivery is at least once: a receiver should skip an event whose
// X-MailService-Delivery it has already seen. Each request is signed with
// the webhook's secret (see Sign). The payload carries a message's details,
// never its body: a receiver that wants it reads it through the API.
package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/outbound"
)

const (
	MaxPerAccount = 10
	MaxURLLen     = 2000

	EventReceived = "email.received"
	EventPing     = "ping" // sent by Test

	// Delivered and failed events are kept this long for the dashboard
	keepFinished = 7 * 24 * time.Hour
)

// retryAfter is how long to wait after each failed attempt; an event is
// given up on after len(retryAfter)+1 attempts (about 9 hours in all)
var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

var (
	ErrNotFound = errors.New("webhook not found")
	ErrInvalid  = errors.New("invalid webhook")
	// ErrNoKey means a secret is encrypted but cloudflare.token_key isn't set
	ErrNoKey = errors.New("webhook secrets are encrypted, but cloudflare.token_key isn't set")
)

// Sealer encrypts secrets at rest (cftoken.Sealer)
type Sealer interface {
	Seal(id, plaintext string) (string, error)
	Open(id, sealed string) (string, error)
}

const sealedPrefix = "enc:v1:"

// Webhook is one of an account's endpoints, without its secret
type Webhook struct {
	ID            string     `json:"id"`
	URL           string     `json:"url"`
	Address       string     `json:"address"` // "" for every inbox the account reads
	Enabled       bool       `json:"enabled"`
	CreatedAt     time.Time  `json:"created_at"`
	LastStatus    int        `json:"last_status"`
	LastError     string     `json:"last_error,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	userID        string
	secret        string
}

// Delivery is one event for a webhook
type Delivery struct {
	ID             string     `json:"id"`
	Event          string     `json:"event"`
	Status         string     `json:"status"` // pending, delivered or failed
	Attempts       int        `json:"attempts"`
	ResponseStatus int        `json:"response_status"`
	LastError      string     `json:"last_error,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	NextAttemptAt  *time.Time `json:"next_attempt_at,omitempty"`
	Subject        string     `json:"subject,omitempty"` // of the message, for the dashboard's list
}

// Event is the JSON body of every request
type Event struct {
	ID        string    `json:"id"` // the delivery, also in X-MailService-Delivery
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Data      *Message  `json:"data,omitempty"`
}

// Message describes an arrived message
type Message struct {
	EmailID    string    `json:"email_id"`
	MessageID  string    `json:"message_id,omitempty"`
	Mailbox    string    `json:"mailbox"`
	From       string    `json:"from"`
	To         []string  `json:"to"`
	Subject    string    `json:"subject"`
	ReceivedAt time.Time `json:"received_at"`
	SizeBytes  int64     `json:"size_bytes"`
	Folder     string    `json:"folder"`         // inbox, archive, promotions, spam or trash, as filed
	Code       string    `json:"code,omitempty"` // a sign-in or verification code found in it
}

// Service keeps webhooks and delivers their events
type Service struct {
	db     *db.DB
	sealer Sealer
	log    *slog.Logger
	client *http.Client
	// AllowPrivate lets endpoints be on this machine or its network; for tests
	AllowPrivate bool
	now          func() time.Time
}

// New creates the service; sealer may be nil (secrets stored as they are)
func New(database *db.DB, sealer Sealer, log *slog.Logger) *Service {
	return &Service{
		db:     database,
		sealer: sealer,
		log:    log,
		now:    time.Now,
		client: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				DialContext:           outbound.PublicDialContext(), // never this server or its network
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
				MaxIdleConns:          10,
				IdleConnTimeout:       time.Minute,
			},
			// A redirect could point anywhere; the answer is the 3xx itself
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// SetClient replaces the HTTP client (tests)
func (s *Service) SetClient(c *http.Client) { s.client = c }

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// CheckURL accepts only https URLs on a public host, without credentials
func (s *Service) CheckURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > MaxURLLen {
		return "", invalid("enter the endpoint's URL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", invalid("that isn't a URL")
	}
	if u.Scheme != "https" {
		return "", invalid("the URL must start with https://")
	}
	if u.User != nil {
		return "", invalid("put credentials in your endpoint's checks, not the URL; requests are signed")
	}
	u.Fragment = ""
	if !s.AllowPrivate {
		if err := outbound.CheckHost(u.Hostname()); err != nil {
			return "", invalid("the URL must be on a public internet host")
		}
	}
	return u.String(), nil
}

func newSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "whsec_" + base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) seal(id, secret string) (string, error) {
	if s.sealer == nil {
		return secret, nil
	}
	v, err := s.sealer.Seal(id+"\x00secret", secret)
	if err != nil {
		return "", err
	}
	return sealedPrefix + v, nil
}

func (s *Service) open(id, stored string) (string, error) {
	if !strings.HasPrefix(stored, sealedPrefix) {
		return stored, nil
	}
	if s.sealer == nil {
		return "", ErrNoKey
	}
	return s.sealer.Open(id+"\x00secret", strings.TrimPrefix(stored, sealedPrefix))
}

const hookColumns = `id, user_id, url, address, secret, enabled, created_at, last_status, last_error, last_attempt_at`

func scanHook(row interface{ Scan(...any) error }) (*Webhook, error) {
	var h Webhook
	var last int64
	if err := row.Scan(&h.ID, &h.userID, &h.URL, &h.Address, &h.secret, &h.Enabled, &h.CreatedAt, &h.LastStatus, &h.LastError, &last); err != nil {
		return nil, err
	}
	if last > 0 {
		t := time.Unix(last, 0).UTC()
		h.LastAttemptAt = &t
	}
	return &h, nil
}

// List returns an account's webhooks, oldest first
func (s *Service) List(ctx context.Context, userID string) ([]*Webhook, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+hookColumns+` FROM webhooks WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list webhooks: %w", err)
	}
	defer rows.Close()
	out := []*Webhook{}
	for rows.Next() {
		h, err := scanHook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Service) get(ctx context.Context, userID, id string) (*Webhook, error) {
	h, err := scanHook(s.db.QueryRowContext(ctx, `SELECT `+hookColumns+` FROM webhooks WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return h, err
}

// Create adds a webhook for an account and returns it with its signing
// secret, which is never shown again. address must already be checked as
// one the account reads ("" for all of them).
func (s *Service) Create(ctx context.Context, userID, rawURL, address string) (*Webhook, string, error) {
	u, err := s.CheckURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM webhooks WHERE user_id = ?`, userID).Scan(&n); err != nil {
		return nil, "", err
	}
	if n >= MaxPerAccount {
		return nil, "", invalid("you can have up to %d webhooks", MaxPerAccount)
	}
	h := &Webhook{ID: uuid.NewString(), URL: u, Address: strings.ToLower(address), Enabled: true, CreatedAt: s.now().UTC(), userID: userID}
	secret := newSecret()
	stored, err := s.seal(h.ID, secret)
	if err != nil {
		return nil, "", err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO webhooks (id, user_id, url, address, secret, enabled, created_at) VALUES (?, ?, ?, ?, ?, 1, ?)`,
		h.ID, userID, h.URL, h.Address, stored, h.CreatedAt); err != nil {
		return nil, "", fmt.Errorf("failed to save webhook: %w", err)
	}
	return h, secret, nil
}

// Update changes a webhook's URL, inbox and whether it is on
func (s *Service) Update(ctx context.Context, userID, id, rawURL, address string, enabled bool) (*Webhook, error) {
	h, err := s.get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	u, err := s.CheckURL(rawURL)
	if err != nil {
		return nil, err
	}
	h.URL, h.Address, h.Enabled = u, strings.ToLower(address), enabled
	if _, err := s.db.ExecContext(ctx, `UPDATE webhooks SET url = ?, address = ?, enabled = ? WHERE id = ? AND user_id = ?`,
		h.URL, h.Address, h.Enabled, id, userID); err != nil {
		return nil, fmt.Errorf("failed to save webhook: %w", err)
	}
	return h, nil
}

// Delete removes a webhook and its events
func (s *Service) Delete(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM webhooks WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete webhook: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM webhook_deliveries WHERE webhook_id = ?`, id)
	return err
}

// DeleteByUser removes all of an account's webhooks, for an account going away
func (s *Service) DeleteByUser(ctx context.Context, userID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM webhook_deliveries WHERE webhook_id IN (SELECT id FROM webhooks WHERE user_id = ?)`, userID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM webhooks WHERE user_id = ?`, userID)
	return err
}

// Deliveries returns a webhook's latest events, newest first
func (s *Service) Deliveries(ctx context.Context, userID, id string, limit int) ([]Delivery, error) {
	if _, err := s.get(ctx, userID, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, event, status, attempts, response_status, last_error, created_at, next_attempt_at, payload
		FROM webhook_deliveries WHERE webhook_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		var created, next int64
		var payload string
		if err := rows.Scan(&d.ID, &d.Event, &d.Status, &d.Attempts, &d.ResponseStatus, &d.LastError, &created, &next, &payload); err != nil {
			return nil, err
		}
		d.CreatedAt = time.Unix(created, 0).UTC()
		if d.Status == "pending" {
			t := time.Unix(next, 0).UTC()
			d.NextAttemptAt = &t
		}
		var ev Event
		if json.Unmarshal([]byte(payload), &ev) == nil && ev.Data != nil {
			d.Subject = ev.Data.Subject
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// folderOf names where a stored message was filed
func folderOf(flags []string) string {
	has := map[string]bool{}
	for _, f := range flags {
		has[f] = true
	}
	switch {
	case has["deleted"]:
		return "trash"
	case has[email.FlagSpam]:
		return "spam"
	case has["archived"]:
		return "archive"
	case has[email.FlagPromotion]:
		return "promotions"
	}
	return "inbox"
}

// Received queues an email.received event for each enabled webhook that
// covers the message: its owner's, or every active admin's for mail no one
// holds, where the webhook is for all inboxes or this one
func (s *Service) Received(ctx context.Context, e *email.Email) error {
	query := `SELECT ` + hookColumns + ` FROM webhooks WHERE enabled = 1 AND user_id = ? AND address IN ('', ?)`
	args := []any{e.OwnerID, strings.ToLower(e.Mailbox)}
	if e.OwnerID == "" {
		query = `SELECT ` + hookColumns + ` FROM webhooks WHERE enabled = 1 AND address IN ('', ?)
			AND user_id IN (SELECT id FROM users WHERE role = 'admin' AND status = 'active')`
		args = []any{strings.ToLower(e.Mailbox)}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to find webhooks: %w", err)
	}
	var hooks []*Webhook
	for rows.Next() {
		h, err := scanHook(rows)
		if err != nil {
			rows.Close()
			return err
		}
		hooks = append(hooks, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	msg := &Message{
		EmailID: e.ID, MessageID: e.MessageID, Mailbox: e.Mailbox, From: e.Sender, To: e.Recipients,
		Subject: e.Subject, ReceivedAt: e.ReceivedAt.UTC(), SizeBytes: e.SizeBytes, Folder: folderOf(e.Flags),
		Code: e.Code,
	}
	if msg.To == nil {
		msg.To = []string{}
	}
	for _, h := range hooks {
		if _, err := s.enqueue(ctx, h.ID, EventReceived, msg); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) enqueue(ctx context.Context, hookID, event string, msg *Message) (string, error) {
	now := s.now().UTC()
	ev := Event{ID: uuid.NewString(), Type: event, CreatedAt: now, Data: msg}
	body, err := json.Marshal(ev)
	if err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO webhook_deliveries (id, webhook_id, event, payload, status, next_attempt_at, created_at)
		 VALUES (?, ?, ?, ?, 'pending', ?, ?)`,
		ev.ID, hookID, event, string(body), now.Unix(), now.Unix()); err != nil {
		return "", fmt.Errorf("failed to queue webhook event: %w", err)
	}
	return ev.ID, nil
}

// Run delivers queued events until ctx ends, checking every few seconds
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	lastPrune := time.Time{}
	for {
		if _, err := s.DeliverDue(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("failed to deliver webhook events", "error", err)
		}
		if time.Since(lastPrune) > time.Hour {
			if err := s.prune(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("failed to prune webhook events", "error", err)
			}
			lastPrune = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) prune(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM webhook_deliveries WHERE status != 'pending' AND finished_at < ?`,
		s.now().Add(-keepFinished).Unix())
	return err
}

type due struct {
	id, hookID, payload, event string
	attempts                   int
}

// DeliverDue sends every event whose time has come and returns how many
// were attempted
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, webhook_id, event, payload, attempts FROM webhook_deliveries
		WHERE status = 'pending' AND next_attempt_at <= ? ORDER BY next_attempt_at, created_at, rowid LIMIT 50`, s.now().Unix())
	if err != nil {
		return 0, err
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.hookID, &d.event, &d.payload, &d.attempts); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for i, d := range list {
		if ctx.Err() != nil {
			return i, ctx.Err()
		}
		if err := s.attempt(ctx, d); err != nil {
			return i, err
		}
	}
	return len(list), nil
}

// attempt sends one event once and records what happened
func (s *Service) attempt(ctx context.Context, d due) error {
	h, err := scanHook(s.db.QueryRowContext(ctx, `SELECT `+hookColumns+` FROM webhooks WHERE id = ?`, d.hookID))
	if errors.Is(err, sql.ErrNoRows) {
		_, err = s.db.ExecContext(ctx, `DELETE FROM webhook_deliveries WHERE id = ?`, d.id)
		return err
	}
	if err != nil {
		return err
	}
	now := s.now().UTC()
	if !h.Enabled && d.event != EventPing {
		_, err := s.db.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status = 'failed', last_error = 'the webhook is turned off', finished_at = ? WHERE id = ?`,
			now.Unix(), d.id)
		return err
	}

	status, sendErr := s.send(ctx, h, d.id, d.event, []byte(d.payload))
	attempts := d.attempts + 1
	msg := ""
	if sendErr != nil {
		msg = sendErr.Error()
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE webhooks SET last_status = ?, last_error = ?, last_attempt_at = ? WHERE id = ?`,
		status, msg, now.Unix(), h.ID); err != nil {
		return err
	}
	switch {
	case sendErr == nil:
		_, err = s.db.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status = 'delivered', attempts = ?, response_status = ?, last_error = '', finished_at = ? WHERE id = ?`,
			attempts, status, now.Unix(), d.id)
	case attempts > len(retryAfter) || d.event == EventPing:
		_, err = s.db.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status = 'failed', attempts = ?, response_status = ?, last_error = ?, finished_at = ? WHERE id = ?`,
			attempts, status, msg, now.Unix(), d.id)
	default:
		_, err = s.db.ExecContext(ctx,
			`UPDATE webhook_deliveries SET attempts = ?, response_status = ?, last_error = ?, next_attempt_at = ? WHERE id = ?`,
			attempts, status, msg, now.Add(retryAfter[attempts-1]).Unix(), d.id)
	}
	return err
}

// Sign is the X-MailService-Signature of a request: "sha256=" and the hex
// HMAC-SHA256, keyed with the webhook's secret, of the X-MailService-Timestamp
// value, a ".", and the exact body
func Sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// send POSTs one event; any 2xx answer is delivered
func (s *Service) send(ctx context.Context, h *Webhook, deliveryID, event string, body []byte) (int, error) {
	secret, err := s.open(h.ID, h.secret)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(s.now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "MailService-Webhook/1")
	req.Header.Set("X-MailService-Event", event)
	req.Header.Set("X-MailService-Delivery", deliveryID)
	req.Header.Set("X-MailService-Timestamp", ts)
	req.Header.Set("X-MailService-Signature", Sign(secret, ts, body))
	res, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, outbound.ErrPrivateHost) {
			return 0, errors.New("the endpoint resolved to a private address")
		}
		return 0, fmt.Errorf("couldn't reach the endpoint: %s", shortError(err))
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("the endpoint answered %d", res.StatusCode)
	}
	return res.StatusCode, nil
}

// shortError says why a request failed without the request line Go adds
// or any address of this server's network (its DNS resolver, say)
func shortError(err error) string {
	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr):
		if dnsErr.IsNotFound {
			return "no such host " + dnsErr.Name
		}
		return "couldn't look up " + dnsErr.Name
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return "timed out"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return "its TLS certificate isn't valid"
	}
	return "the connection failed"
}

// Test sends a ping to a webhook now and returns its delivery
func (s *Service) Test(ctx context.Context, userID, id string) (*Delivery, error) {
	h, err := s.get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	deliveryID, err := s.enqueue(ctx, h.ID, EventPing, nil)
	if err != nil {
		return nil, err
	}
	var payload string
	if err := s.db.QueryRowContext(ctx, `SELECT payload FROM webhook_deliveries WHERE id = ?`, deliveryID).Scan(&payload); err != nil {
		return nil, err
	}
	if err := s.attempt(ctx, due{id: deliveryID, hookID: h.ID, event: EventPing, payload: payload}); err != nil {
		return nil, err
	}
	list, err := s.Deliveries(ctx, userID, id, 50)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		if d.ID == deliveryID {
			return &d, nil
		}
	}
	return nil, ErrNotFound
}
