package outbound

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"syscall"
)

// ErrPrivateHost is returned when an SMTP host is, or resolves to, an address
// on this server or its private network (the local MTA, metadata services,
// LAN hosts). Customers' SMTP settings must not reach those.
var ErrPrivateHost = errors.New("SMTP host must be a public internet address")

// ErrSMTPPort is returned for a customer SMTP port outside the mail ports
var ErrSMTPPort = errors.New("SMTP port must be 25, 465, 587 or 2525")

// smtpPorts are the only ports customer SMTP settings may use, so the relay
// can't be turned into a proxy to arbitrary services
var smtpPorts = map[int]bool{25: true, 465: true, 587: true, 2525: true}

// blockedPrefixes are ranges that net.IP doesn't flag but that never belong
// to a public mail relay, including IPv6 forms that embed an IPv4 address
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),      // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),  // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),    // reserved, incl. broadcast
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64
	netip.MustParsePrefix("64:ff9b:1::/48"), // local-use NAT64
	netip.MustParsePrefix("2002::/16"),      // 6to4
	netip.MustParsePrefix("2001::/32"),      // Teredo
}

// interfaceAddrs lists this machine's addresses; a variable so tests can stub it
var interfaceAddrs = net.InterfaceAddrs

// isOwnAddress reports whether ip is assigned to this machine. Its public IP
// reaches local services such as the MTA just like loopback does.
func isOwnAddress(ip net.IP) bool {
	addrs, err := interfaceAddrs()
	if err != nil {
		return true // can't tell, so refuse
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// isPublicIP reports whether ip is routable on the public internet and isn't this machine
func isPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if addr, ok := netip.AddrFromSlice(ip); ok {
		addr = addr.Unmap()
		for _, p := range blockedPrefixes {
			if p.Contains(addr) {
				return false
			}
		}
	}
	return !isOwnAddress(ip)
}

// CheckHost rejects SMTP hosts that are plainly internal: localhost or a
// non-public IP literal. Hostnames that resolve to internal addresses are
// refused when dialing instead.
func CheckHost(host string) error {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return ErrPrivateHost
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil && !isPublicIP(ip) {
		return ErrPrivateHost
	}
	return nil
}

// CheckPort rejects ports other than the standard mail submission ports
func CheckPort(port int) error {
	if !smtpPorts[port] {
		return ErrSMTPPort
	}
	return nil
}

// PublicDialContext dials only public addresses, checked on the IP actually
// dialed. For HTTP clients that follow URLs a third party hands back, such
// as a provider's signed download link.
func PublicDialContext() func(ctx context.Context, network, address string) (net.Conn, error) {
	return newDialer(false).DialContext
}

// newDialer returns the dialer used for SMTP connections. Unless private hosts
// are allowed, it checks the IP actually being dialed, so a hostname that
// passed CheckHost can't be re-pointed at an internal address (DNS rebinding).
// The error leaves out the resolved address; the host is the caller's own.
func newDialer(allowPrivate bool) *net.Dialer {
	d := &net.Dialer{Timeout: dialTimeout}
	if allowPrivate {
		return d
	}
	d.Control = func(network, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if ip := net.ParseIP(host); ip == nil || !isPublicIP(ip) {
			return ErrPrivateHost
		}
		return nil
	}
	return d
}
