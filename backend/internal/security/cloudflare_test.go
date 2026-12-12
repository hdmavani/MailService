package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveAddresses(t *testing.T) {
	c, err := NewCloudflareIPChecker([]string{"173.245.48.0/20", "2a06:98c0::/29"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	const edge = "173.245.48.7" // a Cloudflare edge address
	for name, tc := range map[string]struct {
		remote, xff, cfIP string
		hop, client       string
	}{
		"straight to maild":                {"203.0.113.5:1", "", "", "203.0.113.5", "203.0.113.5"},
		"straight to maild, forged header": {"203.0.113.5:1", "198.51.100.1", "198.51.100.1", "203.0.113.5", "203.0.113.5"},
		"through nginx only":               {"127.0.0.1:1", "203.0.113.5", "", "203.0.113.5", "203.0.113.5"},
		"through nginx, forged leftmost":   {"127.0.0.1:1", "198.51.100.1, 203.0.113.5", "", "203.0.113.5", "203.0.113.5"},
		"through Cloudflare and nginx":     {"127.0.0.1:1", "203.0.113.5, " + edge, "203.0.113.5", edge, "203.0.113.5"},
		"through Cloudflare, forged":       {"127.0.0.1:1", "198.51.100.1, 203.0.113.5, " + edge, "198.51.100.1", edge, "203.0.113.5"},
		"Cloudflare Worker":                {"127.0.0.1:1", "2a06:98c0:3600::103, " + edge, "2a06:98c0:3600::103", edge, "2a06:98c0:3600::103"},
		"forger behind their own Worker":   {"127.0.0.1:1", "198.51.100.1, 2a06:98c0:3600::103, " + edge, "", edge, "2a06:98c0:3600::103"},
		"IPv6 loopback proxy":              {"[::1]:1", "203.0.113.5", "", "203.0.113.5", "203.0.113.5"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = tc.remote
		if tc.xff != "" {
			req.Header.Set("X-Forwarded-For", tc.xff)
		}
		if tc.cfIP != "" {
			req.Header.Set("CF-Connecting-IP", tc.cfIP) // never trusted on its own
		}

		var hop, client string
		c.ResolveAddresses(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hop, client = HopIP(r), ClientIP(r)
		})).ServeHTTP(httptest.NewRecorder(), req)

		if hop != tc.hop || client != tc.client {
			t.Errorf("%s: hop %q client %q, want %q %q", name, hop, client, tc.hop, tc.client)
		}
	}
}

func TestInboundMiddlewareChecksTheHop(t *testing.T) {
	c, err := NewCloudflareIPChecker([]string{"173.245.48.0/20"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := c.ResolveAddresses(c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))

	for name, tc := range map[string]struct {
		remote, xff string
		want        int
	}{
		"Cloudflare through nginx":        {"127.0.0.1:1", "2a06:98c0:3600::103, 173.245.48.7", http.StatusOK},
		"Cloudflare straight to maild":    {"173.245.48.7:1", "", http.StatusOK},
		"forged header straight to maild": {"203.0.113.5:1", "173.245.48.7", http.StatusForbidden},
		"forged header through nginx":     {"127.0.0.1:1", "173.245.48.7, 203.0.113.5", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/inbound/email", nil)
		req.RemoteAddr = tc.remote
		if tc.xff != "" {
			req.Header.Set("X-Forwarded-For", tc.xff)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s = %d, want %d", name, rec.Code, tc.want)
		}
	}
}
