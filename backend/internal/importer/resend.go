package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/outbound"
)

// ResendAPI is Resend's API origin
const ResendAPI = "https://api.resend.com"

// Resend reads the mail Resend received for an account, with the admin's
// API key for one import. The key is never stored or logged.
type Resend struct {
	Key  string
	Base string // ResendAPI; tests point it elsewhere
	HTTP *http.Client
	// AllowHTTP lets raw download links use http (tests only); real links
	// are signed https URLs
	AllowHTTP bool
}

// NewResend returns a client for Resend's API. Downloads dial public
// addresses only, since the raw-message link comes from Resend's answer.
func NewResend(key string) *Resend {
	return &Resend{
		Key:  strings.TrimSpace(key),
		Base: ResendAPI,
		HTTP: &http.Client{
			Timeout:   2 * time.Minute,
			Transport: &http.Transport{DialContext: outbound.PublicDialContext(), TLSHandshakeTimeout: 10 * time.Second},
		},
	}
}

// ResendEmail is one received message as Resend lists it
type ResendEmail struct {
	ID        string    `json:"id"`
	From      string    `json:"from"`
	To        []string  `json:"to"`
	Cc        []string  `json:"cc"`
	Subject   string    `json:"subject"`
	MessageID string    `json:"message_id"`
	CreatedAt time.Time `json:"created_at"`
}

// ResendPage is one page of received mail
type ResendPage struct {
	Emails  []ResendEmail
	HasMore bool
}

// ResendError is an error answer from Resend, with a message for the admin
type ResendError struct {
	Status  int
	Message string
}

func (e *ResendError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "Resend didn't accept this API key. Use a key with full access."
	case http.StatusTooManyRequests:
		return "Resend is rate limiting requests; wait a moment and try again"
	}
	if e.Message != "" {
		return "Resend: " + e.Message
	}
	return fmt.Sprintf("Resend answered %d", e.Status)
}

// get calls a Resend API path and decodes its JSON answer
func (c *Resend) get(ctx context.Context, path string, v any) error {
	if c.Key == "" {
		return errors.New("enter a Resend API key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The URL holds no secret; the key is only in a header
		return fmt.Errorf("couldn't reach Resend: %w", err)
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, 8<<20)
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Message string `json:"message"`
		}
		json.NewDecoder(body).Decode(&e)
		return &ResendError{Status: resp.StatusCode, Message: e.Message}
	}
	if err := json.NewDecoder(body).Decode(v); err != nil {
		return fmt.Errorf("unexpected answer from Resend: %w", err)
	}
	return nil
}

// List returns one page of the mail Resend received for address, newest
// first. after is the last ID of the previous page ("" for the first).
// Resend matches the address exactly and case-sensitively.
func (c *Resend) List(ctx context.Context, address, after string) (*ResendPage, error) {
	q := url.Values{"limit": {"100"}}
	if address != "" {
		q.Set("to", address)
	}
	if after != "" {
		q.Set("after", after)
	}
	var out struct {
		HasMore bool `json:"has_more"`
		Data    []struct {
			ID        string   `json:"id"`
			From      string   `json:"from"`
			To        []string `json:"to"`
			Cc        []string `json:"cc"`
			Subject   string   `json:"subject"`
			MessageID string   `json:"message_id"`
			CreatedAt string   `json:"created_at"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/emails/receiving?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	page := &ResendPage{HasMore: out.HasMore}
	for _, d := range out.Data {
		page.Emails = append(page.Emails, ResendEmail{
			ID: d.ID, From: d.From, To: d.To, Cc: d.Cc, Subject: d.Subject,
			MessageID: d.MessageID, CreatedAt: parseResendTime(d.CreatedAt),
		})
	}
	return page, nil
}

// Raw opens the original message Resend received (attachments included) and
// says when Resend received it. The caller closes it.
func (c *Resend) Raw(ctx context.Context, id string) (io.ReadCloser, time.Time, error) {
	if id == "" || strings.ContainsAny(id, "/?#%") {
		return nil, time.Time{}, errors.New("invalid Resend email ID")
	}
	var detail struct {
		CreatedAt string `json:"created_at"`
		Raw       *struct {
			DownloadURL string `json:"download_url"`
		} `json:"raw"`
	}
	if err := c.get(ctx, "/emails/receiving/"+id, &detail); err != nil {
		return nil, time.Time{}, err
	}
	if detail.Raw == nil || detail.Raw.DownloadURL == "" {
		return nil, time.Time{}, errors.New("Resend has no original copy of this message")
	}
	u, err := url.Parse(detail.Raw.DownloadURL)
	if err != nil || (u.Scheme != "https" && !(c.AllowHTTP && u.Scheme == "http")) {
		return nil, time.Time{}, errors.New("Resend gave an unexpected download link")
	}

	// The link is signed; it needs no API key, and gets none
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, time.Time{}, errors.New("couldn't download the message from Resend")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, time.Time{}, fmt.Errorf("downloading the message from Resend failed (%d)", resp.StatusCode)
	}
	return resp.Body, parseResendTime(detail.CreatedAt), nil
}

// parseResendTime reads Resend's timestamps ("2023-04-03 22:13:42.674981+00"
// or RFC 3339); zero if neither
func parseResendTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999-07", "2006-01-02 15:04:05.999999-07:00", "2006-01-02 15:04:05-07"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
