package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is router.yaml. Secrets are never written in it: each *_env key
// names the environment variable that holds one.
type Config struct {
	MailService struct {
		URL      string `yaml:"url"`       // the dashboard's address, e.g. https://mail.example.com
		TokenEnv string `yaml:"token_env"` // variable holding an mvat_ token with mail:read and mail:modify
	} `yaml:"mailservice"`

	// Webhook mode: MailService calls Listen with email.received events
	Listen           string `yaml:"listen"`
	WebhookSecretEnv string `yaml:"webhook_secret_env"`

	// Polling mode: the router lists the inbox itself every PollInterval.
	// Either mode, or both, may be on.
	PollInterval Duration `yaml:"poll_interval"`

	// Folders whose mail is routed. Mail filed elsewhere (spam, trash) is
	// left alone. Default: inbox.
	Folders []string `yaml:"folders"`

	Claude struct {
		APIKeyEnv    string `yaml:"api_key_env"`    // default ANTHROPIC_API_KEY
		Model        string `yaml:"model"`          // default claude-opus-5-5
		Effort       string `yaml:"effort"`         // low, medium, high, xhigh or max; default low
		MaxBodyChars int    `yaml:"max_body_chars"` // body text sent to Claude; default 20000
	} `yaml:"claude"`

	StateFile string `yaml:"state_file"` // default mail-router-state.json

	// MinConfidence below which a message goes to "other" (0 to 1). Default 0.5.
	MinConfidence float64 `yaml:"min_confidence"`

	Topics []Topic `yaml:"topics"`
}

// Topic is one kind of mail and the agent that handles it
type Topic struct {
	Name        string   `yaml:"name"`        // short id: finance, legal, support
	Description string   `yaml:"description"` // what belongs here, in plain words; Claude reads it
	Details     []string `yaml:"details"`     // fields to pull out for the agent, e.g. amount, due_date
	Tag         string   `yaml:"tag"`         // tag put on the message in MailService; default the name, capitalized; "-" for none
	TagColor    string   `yaml:"tag_color"`   // gray, red, orange, yellow, green, teal, blue, purple or pink
	Agent       struct {
		URL       string `yaml:"url"`        // where the handoff is POSTed; empty: tag only
		SecretEnv string `yaml:"secret_env"` // variable holding the key the handoff is signed with
	} `yaml:"agent"`
}

// OtherTopic is what Claude answers when no topic fits
const OtherTopic = "other"

var topicName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
var tagColors = []string{"gray", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink"}

// Duration reads "90s", "5m" from YAML
type Duration struct{ time.Duration }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	if n.Value == "" || n.Value == "0" {
		d.Duration = 0
		return nil
	}
	v, err := time.ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", n.Value, err)
	}
	d.Duration = v
	return nil
}

// LoadConfig reads and checks a config file, filling defaults
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

func (c *Config) check() error {
	c.MailService.URL = strings.TrimRight(strings.TrimSpace(c.MailService.URL), "/")
	if !strings.HasPrefix(c.MailService.URL, "https://") && !strings.HasPrefix(c.MailService.URL, "http://") {
		return errors.New("mailservice.url must be the dashboard's http(s) address")
	}
	if c.MailService.TokenEnv == "" {
		c.MailService.TokenEnv = "MAILSERVICE_TOKEN"
	}
	if c.Listen == "" && c.PollInterval.Duration == 0 {
		return errors.New("set listen (webhook mode), poll_interval (polling mode) or both")
	}
	if c.Listen != "" && c.WebhookSecretEnv == "" {
		c.WebhookSecretEnv = "MAILSERVICE_WEBHOOK_SECRET"
	}
	if c.PollInterval.Duration != 0 && c.PollInterval.Duration < 30*time.Second {
		return errors.New("poll_interval must be at least 30s")
	}
	if len(c.Folders) == 0 {
		c.Folders = []string{"inbox"}
	}
	for i, f := range c.Folders {
		f = strings.ToLower(strings.TrimSpace(f))
		switch f {
		case "inbox", "archive", "promotions", "spam":
		default:
			return fmt.Errorf("folders: %q is not inbox, archive, promotions or spam", f)
		}
		c.Folders[i] = f
	}
	if c.Claude.APIKeyEnv == "" {
		c.Claude.APIKeyEnv = "ANTHROPIC_API_KEY"
	}
	if c.Claude.Model == "" {
		c.Claude.Model = "claude-opus-5-5"
	}
	switch c.Claude.Effort {
	case "":
		c.Claude.Effort = "low"
	case "low", "medium", "high", "xhigh", "max":
	default:
		return fmt.Errorf("claude.effort %q must be low, medium, high, xhigh or max", c.Claude.Effort)
	}
	if c.Claude.MaxBodyChars <= 0 {
		c.Claude.MaxBodyChars = 20000
	}
	if c.StateFile == "" {
		c.StateFile = "mail-router-state.json"
	}
	if c.MinConfidence == 0 {
		c.MinConfidence = 0.5
	}
	if c.MinConfidence < 0 || c.MinConfidence > 1 {
		return errors.New("min_confidence must be between 0 and 1")
	}

	if len(c.Topics) == 0 {
		return errors.New("list at least one topic")
	}
	seen := map[string]bool{}
	for i := range c.Topics {
		t := &c.Topics[i]
		if !topicName.MatchString(t.Name) {
			return fmt.Errorf("topic %q: name must be lowercase letters, digits, - or _ (up to 40)", t.Name)
		}
		if t.Name == OtherTopic {
			return fmt.Errorf("topic name %q is reserved for mail that fits no topic", OtherTopic)
		}
		if seen[t.Name] {
			return fmt.Errorf("topic %q is listed twice", t.Name)
		}
		seen[t.Name] = true
		if strings.TrimSpace(t.Description) == "" {
			return fmt.Errorf("topic %q: write a description so Claude knows what belongs there", t.Name)
		}
		fields := map[string]bool{}
		for _, d := range t.Details {
			if !fieldName.MatchString(d) {
				return fmt.Errorf("topic %q: detail %q must be lowercase letters, digits or _", t.Name, d)
			}
			if fields[d] {
				return fmt.Errorf("topic %q: detail %q is listed twice", t.Name, d)
			}
			fields[d] = true
		}
		if t.Tag == "" {
			t.Tag = strings.ToUpper(t.Name[:1]) + t.Name[1:]
		}
		if t.TagColor == "" {
			t.TagColor = "blue"
		}
		if !contains(tagColors, t.TagColor) {
			return fmt.Errorf("topic %q: tag_color must be one of %s", t.Name, strings.Join(tagColors, ", "))
		}
		if u := t.Agent.URL; u != "" {
			if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
				return fmt.Errorf("topic %q: agent.url must be http(s)", t.Name)
			}
			if t.Agent.SecretEnv == "" {
				return fmt.Errorf("topic %q: set agent.secret_env so the agent can check handoffs come from the router", t.Name)
			}
		}
	}
	return nil
}

// Topic finds a topic by name
func (c *Config) Topic(name string) (*Topic, bool) {
	for i := range c.Topics {
		if c.Topics[i].Name == name {
			return &c.Topics[i], true
		}
	}
	return nil, false
}

// Secrets read from the environment at startup
type Secrets struct {
	Token         string
	WebhookSecret string
	AgentSecrets  map[string]string // by topic
}

func (c *Config) LoadSecrets(getenv func(string) string) (*Secrets, error) {
	s := &Secrets{AgentSecrets: map[string]string{}}
	s.Token = getenv(c.MailService.TokenEnv)
	if !strings.HasPrefix(s.Token, "mvat_") {
		return nil, fmt.Errorf("%s must hold a MailService agent token (mvat_...) with mail:read and mail:modify", c.MailService.TokenEnv)
	}
	if c.Listen != "" {
		s.WebhookSecret = getenv(c.WebhookSecretEnv)
		if !strings.HasPrefix(s.WebhookSecret, "whsec_") {
			return nil, fmt.Errorf("%s must hold the webhook's whsec_ secret", c.WebhookSecretEnv)
		}
	}
	for _, t := range c.Topics {
		if t.Agent.URL == "" {
			continue
		}
		v := getenv(t.Agent.SecretEnv)
		if len(v) < 16 {
			return nil, fmt.Errorf("%s (topic %s) must hold a signing key of at least 16 characters", t.Agent.SecretEnv, t.Name)
		}
		s.AgentSecrets[t.Name] = v
	}
	return s, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
