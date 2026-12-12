package outbound

import (
	"encoding/json"
	"testing"

	"github.com/hdmavani/MailService/internal/domain"
)

// A relay saved without a port (the dashboard only showed 587 as a hint)
// sends on 587 instead of failing
func TestSMTPSenderDefaultsPort(t *testing.T) {
	s, err := NewSMTPSender(json.RawMessage(`{"smtp_host":"smtp.resend.com","smtp_user":"resend","smtp_pass":"x"}`), false)
	if err != nil {
		t.Fatalf("NewSMTPSender: %v", err)
	}
	if s.config.Port != domain.DefaultSMTPPort {
		t.Errorf("port = %d, want %d", s.config.Port, domain.DefaultSMTPPort)
	}
	if _, err := NewSMTPSender(json.RawMessage(`{"smtp_port":587}`), false); err == nil {
		t.Error("accepted a config without a host")
	}
}
