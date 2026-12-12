package outbound

import (
	"errors"
	"net"
	"testing"
)

func TestCheckHost(t *testing.T) {
	for host, wantBlocked := range map[string]bool{
		"smtp.resend.com":  false,
		"203.0.113.10":     false, // documentation range, but publicly routable syntax
		"localhost":        true,
		"mail.localhost":   true,
		"127.0.0.1":        true,
		"10.1.2.3":         true,
		"192.168.0.25":     true,
		"169.254.169.254":  true, // cloud metadata
		"100.64.0.1":       true, // carrier-grade NAT
		"0.0.0.0":          true,
		"::1":              true,
		"[::1]":            true,
		"fd00::1":          true,
		"::ffff:127.0.0.1": true,
		"0.1.2.3":          true, // "this network"
		"255.255.255.255":  true,
		"64:ff9b::a00:1":   true, // NAT64 form of 10.0.0.1
		"2002:a00:1::1":    true, // 6to4 form of 10.0.0.1
	} {
		err := CheckHost(host)
		if blocked := errors.Is(err, ErrPrivateHost); blocked != wantBlocked {
			t.Errorf("CheckHost(%q) = %v, want blocked=%v", host, err, wantBlocked)
		}
	}
}

// The server's own public IP reaches its local MTA just like loopback
func TestCheckHostRefusesThisServersAddresses(t *testing.T) {
	own := net.ParseIP("198.51.100.7")
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: own, Mask: net.CIDRMask(24, 32)}}, nil
	}
	t.Cleanup(func() { interfaceAddrs = net.InterfaceAddrs })

	if err := CheckHost(own.String()); !errors.Is(err, ErrPrivateHost) {
		t.Errorf("CheckHost(own address) = %v, want ErrPrivateHost", err)
	}
	if err := CheckHost("198.51.100.8"); err != nil {
		t.Errorf("CheckHost(neighbouring public address) = %v, want nil", err)
	}
}

func TestCheckPort(t *testing.T) {
	for port, wantOK := range map[int]bool{25: true, 465: true, 587: true, 2525: true, 22: false, 6379: false, 0: false} {
		if err := CheckPort(port); (err == nil) != wantOK {
			t.Errorf("CheckPort(%d) = %v, want ok=%v", port, err, wantOK)
		}
	}
}

// The dialer is the real guard: it sees the address after DNS resolution
func TestDialerRefusesInternalAddresses(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	if _, err := newDialer(false).Dial("tcp", ln.Addr().String()); !errors.Is(err, ErrPrivateHost) {
		t.Fatalf("customer dial to loopback = %v, want ErrPrivateHost", err)
	}

	conn, err := newDialer(true).Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("operator dial to loopback = %v, want success", err)
	}
	conn.Close()
}

func TestNewSMTPSenderRejectsInternalHostsForCustomers(t *testing.T) {
	config := []byte(`{"smtp_host":"127.0.0.1","smtp_port":25}`)

	if _, err := NewSMTPSender(config, false); !errors.Is(err, ErrPrivateHost) {
		t.Errorf("customer sender for 127.0.0.1 = %v, want ErrPrivateHost", err)
	}
	if _, err := NewSMTPSender(config, true); err != nil {
		t.Errorf("operator sender for 127.0.0.1 = %v, want nil", err)
	}
}
