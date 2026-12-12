package filter

import (
	"net/mail"
	"strings"
	"testing"
)

func header(t *testing.T, raw string) mail.Header {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(raw + "\r\n\r\nbody"))
	if err != nil {
		t.Fatal(err)
	}
	return msg.Header
}

func TestCategory(t *testing.T) {
	cases := []struct {
		name, headers, want string
	}{
		{"plain", "From: a@b.test", ""},
		{"upstream spam flag", "X-Spam-Flag: YES", FlagSpam},
		{"spam status", "X-Spam-Status: Yes, score=9.1", FlagSpam},
		{"spam status no", "X-Spam-Status: No, score=0.1", ""},
		{"dmarc fail", "Authentication-Results: mx.cloudflare.net; dkim=pass header.d=x.test; spf=pass; dmarc=fail", FlagSpam},
		{"spf fail, no dkim", "Authentication-Results: mx.cloudflare.net; spf=fail smtp.mailfrom=x.test; dkim=none", FlagSpam},
		{"spf fail, dkim pass", "Authentication-Results: mx.cloudflare.net; spf=fail; dkim=pass; dmarc=pass", ""},
		{"all pass", "Authentication-Results: mx.cloudflare.net; spf=pass; dkim=pass; dmarc=pass", ""},
		// Only the topmost (the receiver's) counts; a sender can't add a passing one above it
		{"forged lower header", "Authentication-Results: mx.cloudflare.net; dmarc=fail\r\nAuthentication-Results: evil.test; dmarc=pass", FlagSpam},
		{"one-click unsubscribe", "List-Unsubscribe: <https://x.test/u>\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click", FlagPromotion},
		{"bulk", "Precedence: bulk", FlagPromotion},
		{"marketing mailer", "X-Mailer: MailChimp Mailer - **CID123**", FlagPromotion},
		// Mailing lists and notifications stay in the inbox
		{"mailing list", "List-Id: <dev.lists.test>\r\nList-Unsubscribe: <mailto:u@lists.test>\r\nPrecedence: list", ""},
		{"spam beats promotion", "Precedence: bulk\r\nX-Spam-Flag: yes", FlagSpam},
	}
	for _, c := range cases {
		if got := Category(header(t, c.headers)); got != c.want {
			t.Errorf("%s: Category = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestResultWholeWord(t *testing.T) {
	if got := result("x; header.dkim=pass; dkim=fail", "dkim"); got != "fail" {
		t.Errorf("result = %q, want fail", got)
	}
	if got := result("spf=softfail (reason)", "spf"); got != "softfail" {
		t.Errorf("result = %q", got)
	}
}

func TestPatterns(t *testing.T) {
	norm := map[string]string{
		"News@Shop.Example":             "news@shop.example",
		"shop.example":                  "@shop.example",
		"@Shop.example":                 "@shop.example",
		"Shop News <news@shop.example>": "news@shop.example",
	}
	for in, want := range norm {
		if got, err := NormalizePattern(in); err != nil || got != want {
			t.Errorf("NormalizePattern(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "nodot", "a b@c.test", "@", "x@", "a@b@c.test", ".test"} {
		if _, err := NormalizePattern(bad); err == nil {
			t.Errorf("NormalizePattern(%q) accepted", bad)
		}
	}

	match := []struct {
		pattern, address string
		want             bool
	}{
		{"news@shop.example", "news@shop.example", true},
		{"news@shop.example", "sales@shop.example", false},
		{"@shop.example", "sales@shop.example", true},
		{"@shop.example", "a@mail.shop.example", true},
		{"@shop.example", "a@notshop.example", false},
		{"@shop.example", "", false},
	}
	for _, m := range match {
		if got := Matches(m.pattern, m.address); got != m.want {
			t.Errorf("Matches(%q, %q) = %v", m.pattern, m.address, got)
		}
	}
	if got := SenderAddress(`"Shop, Inc" <News@Shop.Example>`); got != "news@shop.example" {
		t.Errorf("SenderAddress = %q", got)
	}
}
