package outbound

import (
	"fmt"
	"net/mail"
	"time"

	"github.com/hdmavani/MailService/internal/domain"
)

// SendRequest encapsulates all data needed to send an email
type SendRequest struct {
	From        *mail.Address
	To          []*mail.Address
	Cc          []*mail.Address
	Bcc         []*mail.Address // delivered to, but never written into the sent message
	Subject     string
	Body        string    // HTML
	MessageID   string    // Optional: written as the Message-ID header
	Date        time.Time // Optional: defaults to now
	InReplyTo   string    // Optional: Message-ID of the email this is replying to
	References  []string  // Optional: List of Message-IDs for the conversation thread
	Attachments []Attachment

	// RelayTo, when set, limits delivery through the relay to these
	// addresses. The rest of the envelope was delivered on this server
	// (colleagues on hosted domains), so the relay must not get it again.
	RelayTo []string

	// Raw, when set, is the finished message without its Bcc header: one
	// stored earlier and sent later (undo send, scheduled send). Message
	// returns it in place of rendering the fields above.
	Raw []byte
}

type Attachment struct {
	Filename    string
	Content     []byte
	ContentType string
}

// Sender interface for sending emails
type Sender interface {
	Send(req *SendRequest) (string, error)
}

// Factory creates Sender instances based on domain configuration
type Factory struct {
	// AllowPrivateHosts lets SMTP connect to internal addresses. Only operator
	// (admin) domains get this; customer settings must stay on the internet.
	AllowPrivateHosts bool
}

// NewFactory creates a new outbound sender factory
func NewFactory() *Factory {
	return &Factory{}
}

// GetSender returns a Sender for the given domain.
// Only "smtp" is supported. Domains with no outbound provider configured will return an error.
func (f *Factory) GetSender(d *domain.Domain) (Sender, error) {
	switch d.OutboundProvider {
	case "smtp":
		return NewSMTPSender(d.OutboundConfig, f.AllowPrivateHosts)
	default:
		return nil, fmt.Errorf("no outbound provider configured for domain: %s", d.Name)
	}
}
