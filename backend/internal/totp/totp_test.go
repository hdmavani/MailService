package totp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// RFC 6238 Appendix B, SHA-1 key "12345678901234567890", last 6 digits
func TestCodeRFC6238(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	} {
		got, err := Code(secret, Step(time.Unix(unix, 0)))
		if err != nil || got != want {
			t.Errorf("Code at %d = %q, %v; want %q", unix, got, err, want)
		}
	}
}

func TestMatch(t *testing.T) {
	secret, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	step := Step(now)
	code := func(s int64) string { c, _ := Code(secret, s); return c }

	if got, ok := Match(secret, code(step), now, 0); !ok || got != step {
		t.Fatalf("current code: %d %v", got, ok)
	}
	// Typed with a space, from the step just before
	prev := code(step - 1)
	if got, ok := Match(secret, prev[:3]+" "+prev[3:], now, 0); !ok || got != step-1 {
		t.Errorf("previous step: %d %v", got, ok)
	}
	// Two steps away is too old
	if _, ok := Match(secret, code(step-2), now, 0); ok {
		t.Error("a code from a minute ago was accepted")
	}
	// A step already used is refused: each code works once
	if _, ok := Match(secret, code(step), now, step); ok {
		t.Error("a used code was accepted again")
	}
	if _, ok := Match(secret, "12345", now, 0); ok {
		t.Error("five digits accepted")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := NewRecoveryCodes()
	if err != nil || len(codes) != RecoveryCodeCount {
		t.Fatalf("codes = %v, %v", codes, err)
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 14 || strings.Count(c, "-") != 2 || seen[c] || IsCode(c) {
			t.Errorf("bad code %q", c)
		}
		seen[c] = true
	}
	c := codes[0]
	if HashRecoveryCode(c) != HashRecoveryCode(" "+strings.ToUpper(strings.ReplaceAll(c, "-", ""))+" ") {
		t.Error("the same code typed differently hashes differently")
	}
	if !IsCode("123 456") || IsCode("12a456") {
		t.Error("IsCode")
	}
	if !strings.HasPrefix(URI("mail.example.com", "alice", "ABC"), "otpauth://totp/mail.example.com:alice?") {
		t.Error(URI("mail.example.com", "alice", "ABC"))
	}
}
