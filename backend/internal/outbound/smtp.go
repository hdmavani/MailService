package outbound

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"time"

	"github.com/hdmavani/MailService/internal/domain"
)

const dialTimeout = 10 * time.Second

// sessionTimeout bounds a whole SMTP conversation, so a relay that stops
// answering can't hold a request open indefinitely
const sessionTimeout = 2 * time.Minute

// MaxSendTime is the longest Send can take: connecting, then the session
const MaxSendTime = dialTimeout + sessionTimeout

type SMTPSender struct {
	config domain.OutboundConfigSMTP
	dialer *net.Dialer
}

func NewSMTPSender(configJSON json.RawMessage, allowPrivate bool) (*SMTPSender, error) {
	var cfg domain.OutboundConfigSMTP
	if err := json.Unmarshal(configJSON, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse SMTP config: %w", err)
	}
	if cfg.Port == 0 {
		// Saved before the port was required; the dashboard showed 587
		cfg.Port = domain.DefaultSMTPPort
	}
	if cfg.Host == "" {
		return nil, fmt.Errorf("SMTP config has no host; set it under Settings > Domains > Sending")
	}
	if !allowPrivate {
		if err := CheckHost(cfg.Host); err != nil {
			return nil, err
		}
		if err := CheckPort(cfg.Port); err != nil {
			return nil, err
		}
	}
	return &SMTPSender{config: cfg, dialer: newDialer(allowPrivate)}, nil
}

// Send delivers the message through the domain's relay to every To, Cc and
// Bcc recipient, or only to RelayTo when it is set. Debug lines trace each SMTP step for diagnosing delivery,
// but never log addresses, subjects or credentials: with many accounts
// they're customer data.
func (s *SMTPSender) Send(req *SendRequest) (string, error) {
	if err := req.Validate(); err != nil {
		return "", err
	}
	msg, err := req.Message(false)
	if err != nil {
		return "", err
	}

	recipients := req.RelayRecipients()
	if len(recipients) == 0 {
		return "", ErrNoRecipients
	}
	addr := fmt.Sprintf("%s:%d", s.config.Host, s.config.Port)
	implicitTLS := s.config.Port == 465
	log.Printf("[SMTP DEBUG] begin send addr=%s implicit_tls=%t recipients=%d bytes=%d", addr, implicitTLS, len(recipients), len(msg))

	if err := s.deliver(addr, implicitTLS, req.From.Address, recipients, msg); err != nil {
		log.Printf("[SMTP DEBUG] send failed: %v", err)
		return "", err
	}

	log.Printf("[SMTP DEBUG] send accepted by relay")
	return "", nil
}

// deliver runs one SMTP conversation. Port 465 wraps the connection in TLS
// from the start; every other port connects in the clear and must upgrade
// with STARTTLS before credentials are sent.
func (s *SMTPSender) deliver(addr string, implicitTLS bool, from string, recipients []string, msg []byte) error {
	host := s.config.Host
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	if implicitTLS {
		conn, err = tls.DialWithDialer(s.dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = s.dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("SMTP dial failed: %w", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(sessionTimeout))

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("SMTP greeting failed: %w", err)
	}
	defer client.Close()

	if !implicitTLS {
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("STARTTLS upgrade failed: %w", err)
		}
	}

	if s.config.User != "" {
		if err := client.Auth(smtp.PlainAuth("", s.config.User, s.config.Pass, host)); err != nil {
			return fmt.Errorf("SMTP auth failed: %w", err)
		}
	}

	if err := client.Mail(from); err != nil {
		return fmt.Errorf("SMTP MAIL FROM failed: %w", err)
	}
	// One refused recipient fails the whole message: delivering to only some
	// of them would leave the sender believing everyone received it
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("SMTP relay refused a recipient: %w", err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA command failed: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("SMTP write body failed: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("SMTP relay rejected the message: %w", err)
	}

	// The message is accepted once DATA closes; a failed QUIT changes nothing
	client.Quit()
	return nil
}
