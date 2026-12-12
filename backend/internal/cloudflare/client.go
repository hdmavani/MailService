// Package cloudflare sets up a domain's inbound mail path in Cloudflare: the
// Email Worker, Email Routing and the catch-all rule. It calls the Cloudflare
// API with a token the operator supplies; this package never stores or logs
// it (internal/cftoken keeps the ones an admin chooses to save, encrypted).
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the Cloudflare API. Tests point a client elsewhere; the
// HTTP handler always uses this one, so a token is only ever sent here.
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// maxResponse bounds how much of a Cloudflare response is read
const maxResponse = 1 << 20

// Client calls the Cloudflare API with one API token
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient returns a client for baseURL that authenticates with token
func NewClient(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 20 * time.Second},
	}
}

// APIError is an error answer from Cloudflare
type APIError struct {
	Status   int    // HTTP status
	Code     int    // first Cloudflare error code, 0 if none
	Message  string // Cloudflare's messages, joined
	NotFound bool
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("Cloudflare answered HTTP %d", e.Status)
	}
	return fmt.Sprintf("Cloudflare: %s (HTTP %d)", e.Message, e.Status)
}

// Denied reports whether Cloudflare refused the token or its permissions
func (e *APIError) Denied() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden ||
		e.Code == 10000 || e.Code == 9109
}

// IsDenied reports whether err is Cloudflare refusing the token
func IsDenied(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Denied()
}

type envelope struct {
	Success bool            `json:"success"`
	Errors  []apiMessage    `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type apiMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// do sends one request and decodes the result into out (when not nil)
func (c *Client) do(ctx context.Context, method, path string, body io.Reader, contentType string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// The URL holds no secrets, but keep the message short and plain
		return fmt.Errorf("could not reach Cloudflare: %w", unwrapURLError(err))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("reading Cloudflare's answer: %w", err)
	}
	var env envelope
	if jsonErr := json.Unmarshal(raw, &env); jsonErr != nil || !env.Success || resp.StatusCode >= 300 {
		apiErr := &APIError{Status: resp.StatusCode, NotFound: resp.StatusCode == http.StatusNotFound}
		var msgs []string
		for _, m := range env.Errors {
			if apiErr.Code == 0 {
				apiErr.Code = m.Code
			}
			if m.Message != "" {
				msgs = append(msgs, m.Message)
			}
		}
		apiErr.Message = strings.Join(msgs, "; ")
		return apiErr
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("unexpected answer from Cloudflare: %w", err)
		}
	}
	return nil
}

func unwrapURLError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	contentType := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
		contentType = "application/json"
	}
	return c.do(ctx, method, path, body, contentType, out)
}

// Zone is a domain on Cloudflare and the account that holds it
type Zone struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name,omitempty"`
	Status      string `json:"status"` // "active" once the nameservers point at Cloudflare
}

// FindZone looks up the zone named exactly name. It returns nil when the
// token can't see such a zone.
func (c *Client) FindZone(ctx context.Context, name string) (*Zone, error) {
	var zones []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Status  string `json:"status"`
		Account struct {
			ID string `json:"id"`
		} `json:"account"`
	}
	q := url.Values{"name": {name}}
	if err := c.doJSON(ctx, http.MethodGet, "/zones?"+q.Encode(), nil, &zones); err != nil {
		return nil, err
	}
	for _, z := range zones {
		if strings.EqualFold(z.Name, name) {
			return &Zone{ID: z.ID, Name: z.Name, AccountID: z.Account.ID, Status: z.Status}, nil
		}
	}
	return nil, nil
}

// UploadWorker creates or replaces a module Worker with its secrets. Secrets
// go up as secret_text bindings in the same request, so the script never
// runs without them.
func (c *Client) UploadWorker(ctx context.Context, accountID, name, script string, secrets map[string]string, keepSecrets bool) error {
	type binding struct {
		Type string `json:"type"`
		Name string `json:"name"`
		Text string `json:"text"`
	}
	meta := struct {
		MainModule        string    `json:"main_module"`
		CompatibilityDate string    `json:"compatibility_date"`
		Bindings          []binding `json:"bindings"`
		// Binding types carried over from the current version; the ones in
		// Bindings replace same-named ones
		KeepBindings []string `json:"keep_bindings,omitempty"`
	}{MainModule: "index.js", CompatibilityDate: CompatibilityDate}
	if keepSecrets {
		meta.KeepBindings = []string{"secret_text"}
	}
	for k, v := range secrets {
		meta.Bindings = append(meta.Bindings, binding{Type: "secret_text", Name: k, Text: v})
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="metadata"`)
	h.Set("Content-Type", "application/json")
	part, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	part.Write(metaJSON)

	h = textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="index.js"; filename="index.js"`)
	h.Set("Content-Type", "application/javascript+module")
	part, err = mw.CreatePart(h)
	if err != nil {
		return err
	}
	part.Write([]byte(script))
	if err := mw.Close(); err != nil {
		return err
	}

	path := "/accounts/" + url.PathEscape(accountID) + "/workers/scripts/" + url.PathEscape(name)
	return c.do(ctx, http.MethodPut, path, &buf, mw.FormDataContentType(), nil)
}

// RoutingSettings is a zone's Email Routing state
type RoutingSettings struct {
	Enabled bool   `json:"enabled"`
	Status  string `json:"status"` // "ready", "unconfigured", "misconfigured", ...
}

// EmailRouting returns the zone's Email Routing settings
func (c *Client) EmailRouting(ctx context.Context, zoneID string) (*RoutingSettings, error) {
	var s RoutingSettings
	if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/email/routing", nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// EnableEmailRouting turns Email Routing on; Cloudflare adds its MX and SPF records
func (c *Client) EnableEmailRouting(ctx context.Context, zoneID string) (*RoutingSettings, error) {
	var s RoutingSettings
	if err := c.doJSON(ctx, http.MethodPost, "/zones/"+url.PathEscape(zoneID)+"/email/routing/dns", struct{}{}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// RuleAction is what a routing rule does with a message
type RuleAction struct {
	Type  string   `json:"type"` // "forward", "worker" or "drop"
	Value []string `json:"value,omitempty"`
}

// CatchAll is the zone's catch-all routing rule
type CatchAll struct {
	Enabled bool         `json:"enabled"`
	Actions []RuleAction `json:"actions"`
}

// CatchAllRule returns the zone's catch-all rule
func (c *Client) CatchAllRule(ctx context.Context, zoneID string) (*CatchAll, error) {
	var r CatchAll
	if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/email/routing/rules/catch_all", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SendCatchAllToWorker makes the catch-all rule hand every message to the Worker
func (c *Client) SendCatchAllToWorker(ctx context.Context, zoneID, worker string) error {
	body := map[string]any{
		"name":     "MailService",
		"enabled":  true,
		"matchers": []map[string]string{{"type": "all"}},
		"actions":  []RuleAction{{Type: "worker", Value: []string{worker}}},
	}
	return c.doJSON(ctx, http.MethodPut, "/zones/"+url.PathEscape(zoneID)+"/email/routing/rules/catch_all", body, nil)
}

// RuleMatcher selects the messages a routing rule applies to
type RuleMatcher struct {
	Type  string `json:"type"`            // "literal" for one address, "all" for the catch-all
	Field string `json:"field,omitempty"` // "to"
	Value string `json:"value,omitempty"` // the address, for a literal matcher
}

// Rule is one of a zone's routing rules
type Rule struct {
	ID       string        `json:"id,omitempty"`
	Tag      string        `json:"tag,omitempty"` // older name for the ID
	Name     string        `json:"name,omitempty"`
	Enabled  bool          `json:"enabled"`
	Priority int           `json:"priority"`
	Matchers []RuleMatcher `json:"matchers"`
	Actions  []RuleAction  `json:"actions"`
}

// RuleID is the identifier to update the rule by
func (r Rule) RuleID() string {
	if r.ID != "" {
		return r.ID
	}
	return r.Tag
}

// rulesPerPage is the page size for listing rules; a zone holds at most 200
const rulesPerPage = 50

// RoutingRules lists the zone's routing rules
func (c *Client) RoutingRules(ctx context.Context, zoneID string) ([]Rule, error) {
	var all []Rule
	for page := 1; page <= 10; page++ {
		var rules []Rule
		path := fmt.Sprintf("/zones/%s/email/routing/rules?page=%d&per_page=%d", url.PathEscape(zoneID), page, rulesPerPage)
		if err := c.doJSON(ctx, http.MethodGet, path, nil, &rules); err != nil {
			return nil, err
		}
		all = append(all, rules...)
		if len(rules) < rulesPerPage {
			break
		}
	}
	return all, nil
}

// UpdateRule replaces a routing rule with r, keeping its ID
func (c *Client) UpdateRule(ctx context.Context, zoneID string, r Rule) error {
	body := map[string]any{
		"name":     r.Name,
		"enabled":  r.Enabled,
		"priority": r.Priority,
		"matchers": r.Matchers,
		"actions":  r.Actions,
	}
	return c.doJSON(ctx, http.MethodPut, "/zones/"+url.PathEscape(zoneID)+"/email/routing/rules/"+url.PathEscape(r.RuleID()), body, nil)
}

// CheckToken confirms Cloudflare accepts the token by listing one zone. A
// token that can't list zones couldn't set up a domain either.
func (c *Client) CheckToken(ctx context.Context) error {
	var zones []json.RawMessage
	return c.doJSON(ctx, http.MethodGet, "/zones?per_page=1", nil, &zones)
}

// zonesPerPage is the page size for listing zones
const zonesPerPage = 50

// ListZones returns every zone the token can see, across its accounts
func (c *Client) ListZones(ctx context.Context) ([]Zone, error) {
	var out []Zone
	for page := 1; page <= 20; page++ {
		var zones []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Status  string `json:"status"`
			Account struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"account"`
		}
		path := fmt.Sprintf("/zones?page=%d&per_page=%d", page, zonesPerPage)
		if err := c.doJSON(ctx, http.MethodGet, path, nil, &zones); err != nil {
			return nil, err
		}
		for _, z := range zones {
			out = append(out, Zone{ID: z.ID, Name: z.Name, AccountID: z.Account.ID, AccountName: z.Account.Name, Status: z.Status})
		}
		if len(zones) < zonesPerPage {
			break
		}
	}
	return out, nil
}

// WorkerNames lists the account's Worker scripts
func (c *Client) WorkerNames(ctx context.Context, accountID string) ([]string, error) {
	var scripts []struct {
		ID string `json:"id"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/workers/scripts", nil, &scripts); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(scripts))
	for _, s := range scripts {
		names = append(names, s.ID)
	}
	return names, nil
}

// WorkerBindingNames returns the names of a Worker's bindings (variables and
// secrets). Cloudflare never returns secret values, only their names.
func (c *Client) WorkerBindingNames(ctx context.Context, accountID, name string) ([]string, error) {
	var settings struct {
		Bindings []struct {
			Name string `json:"name"`
		} `json:"bindings"`
	}
	path := "/accounts/" + url.PathEscape(accountID) + "/workers/scripts/" + url.PathEscape(name) + "/settings"
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &settings); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(settings.Bindings))
	for _, b := range settings.Bindings {
		names = append(names, b.Name)
	}
	return names, nil
}
