package security

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// CloudflareIPChecker knows Cloudflare's address ranges and this server's own
// reverse proxies. It works out who a request really came from, trusting
// forwarding headers only as far as those proxies and Cloudflare vouch for
// them, and restricts the inbound mail API to Cloudflare.
type CloudflareIPChecker struct {
	allowedRanges []*net.IPNet // Cloudflare
	proxies       []*net.IPNet // our own reverse proxies, e.g. nginx on loopback
}

// defaultTrustedProxies is used when none are configured: a reverse proxy on
// the same machine, as in the standard nginx setup
var defaultTrustedProxies = []string{"127.0.0.1/32", "::1/128"}

func parseRanges(list []string) ([]*net.IPNet, error) {
	var ranges []*net.IPNet
	for _, ipRange := range list {
		_, ipNet, err := net.ParseCIDR(strings.TrimSpace(ipRange))
		if err != nil {
			return nil, fmt.Errorf("invalid IP range %s: %w", ipRange, err)
		}
		ranges = append(ranges, ipNet)
	}
	return ranges, nil
}

// NewCloudflareIPChecker creates a checker for Cloudflare's ranges, trusting
// forwarding headers from trustedProxies (loopback when empty)
func NewCloudflareIPChecker(ipRanges, trustedProxies []string) (*CloudflareIPChecker, error) {
	ranges, err := parseRanges(ipRanges)
	if err != nil {
		return nil, err
	}
	if len(ranges) == 0 {
		return nil, fmt.Errorf("no valid IP ranges provided")
	}

	if len(trustedProxies) == 0 {
		trustedProxies = defaultTrustedProxies
	}
	proxies, err := parseRanges(trustedProxies)
	if err != nil {
		return nil, fmt.Errorf("trusted proxies: %w", err)
	}

	return &CloudflareIPChecker{allowedRanges: ranges, proxies: proxies}, nil
}

func contains(ranges []*net.IPNet, ip string) bool {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	for _, n := range ranges {
		if n.Contains(parsed) {
			return true
		}
	}
	return false
}

// IsAllowed reports whether ip is one of Cloudflare's addresses
func (c *CloudflareIPChecker) IsAllowed(ip string) bool {
	return contains(c.allowedRanges, ip)
}

type addressKey int

const (
	hopKey addressKey = iota
	clientKey
	httpsKey
)

// remoteHost is the address of whoever opened the connection
func remoteHost(r *http.Request) string {
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return r.RemoteAddr
}

// resolve works out two addresses for a request:
//
//   - hop: whoever connected to this server's own proxies. Taken from the
//     right-hand end of X-Forwarded-For, which those proxies append to, so
//     a caller can't choose it.
//   - client: the end user. When the hop is Cloudflare, it is the entry to
//     the hop's left, which Cloudflare appended; otherwise it is the hop.
//
// Entries further left were sent by the caller and are never trusted. Only
// one Cloudflare hop is stepped past, so a caller relaying through their own
// Worker shows up as that Worker's Cloudflare address, not one they made up.
func (c *CloudflareIPChecker) resolve(r *http.Request) (hop, client string) {
	peer := remoteHost(r)
	chain := []string{}
	if contains(c.proxies, peer) {
		for _, h := range r.Header.Values("X-Forwarded-For") {
			for _, part := range strings.Split(h, ",") {
				if part = strings.TrimSpace(part); part != "" {
					chain = append(chain, part)
				}
			}
		}
	}
	chain = append(chain, peer)

	i := len(chain) - 1
	for i > 0 && contains(c.proxies, chain[i]) {
		i--
	}
	hop, client = chain[i], chain[i]
	if i > 0 && c.IsAllowed(hop) && net.ParseIP(chain[i-1]) != nil {
		client = chain[i-1]
	}
	return hop, client
}

// ResolveAddresses records each request's hop and client addresses for
// HopIP and ClientIP. Install it before anything that reads them.
func (c *CloudflareIPChecker) ResolveAddresses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hop, client := c.resolve(r)
		ctx := context.WithValue(r.Context(), hopKey, hop)
		ctx = context.WithValue(ctx, clientKey, client)
		// The browser's connection was HTTPS: maild's own TLS, or a trusted
		// proxy (nginx) that terminated it and says so. Others can't claim it.
		https := r.TLS != nil ||
			(contains(c.proxies, remoteHost(r)) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
		ctx = context.WithValue(ctx, httpsKey, https)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// IsHTTPS reports whether the browser reached this server over HTTPS. Without
// ResolveAddresses it trusts only maild's own TLS.
func IsHTTPS(r *http.Request) bool {
	if v, ok := r.Context().Value(httpsKey).(bool); ok {
		return v
	}
	return r.TLS != nil
}

// HopIP returns the address that connected to this server's own proxies
func HopIP(r *http.Request) string {
	if v, ok := r.Context().Value(hopKey).(string); ok {
		return v
	}
	return remoteHost(r)
}

// ClientIP returns the end user's address, for rate limits and logs. Without
// ResolveAddresses it falls back to the connecting address, never a header.
func ClientIP(r *http.Request) string {
	if v, ok := r.Context().Value(clientKey).(string); ok {
		return v
	}
	return remoteHost(r)
}

// Middleware admits only requests that reached this server from Cloudflare.
// It checks the hop, which a caller can't forge with headers.
func (c *CloudflareIPChecker) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clientIP := HopIP(r)

		if !c.IsAllowed(clientIP) {
			// Extract email metadata from headers for better tracking
			domain := r.Header.Get("X-Mail-Domain")
			mailbox := r.Header.Get("X-Mailbox")
			timestamp := r.Header.Get("X-Mail-Timestamp")

			// Build detailed error response
			errorMsg := "Forbidden: Request not from Cloudflare IP"
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("X-Rejection-Reason", "ip_not_allowed")
			w.Header().Set("X-Client-IP", clientIP)
			w.WriteHeader(http.StatusForbidden)

			// Send detailed error for worker logging
			fmt.Fprintf(w, "%s\nReason: IP validation failed\nClient IP: %s\nDomain: %s\nMailbox: %s\nTimestamp: %s",
				errorMsg, clientIP, domain, mailbox, timestamp)
			return
		}

		next.ServeHTTP(w, r)
	})
}
