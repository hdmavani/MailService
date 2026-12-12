// Package totp implements time-based one-time codes (RFC 6238) as
// authenticator apps make them: HMAC-SHA1, 6 digits, a new code every 30
// seconds. It also makes the one-time recovery codes that stand in for the
// app when the phone is lost.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	period = 30 // seconds each code lasts
	digits = 6
	// Codes from one step before or after now are accepted too, for clocks
	// that drift and codes typed as they change
	skew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a random 160-bit secret, base32 as apps expect it
func NewSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

// URI is what an authenticator app scans: the account it is for, this
// server as the issuer, and the secret
func URI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(digits))
	q.Set("period", fmt.Sprint(period))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Step is the 30-second interval t falls in
func Step(t time.Time) int64 { return t.Unix() / period }

// Code is the code for one step
func Code(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("invalid secret: %w", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", digits, n%1_000_000), nil
}

// Match finds the step whose code is code, within the accepted skew of now,
// and later than after (a step already used: each code works once). It
// returns that step, or false.
func Match(secret, code string, now time.Time, after int64) (int64, bool) {
	code = Normalize(code)
	if len(code) != digits {
		return 0, false
	}
	current := Step(now)
	for step := current - skew; step <= current+skew; step++ {
		if step <= after {
			continue
		}
		want, err := Code(secret, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// Normalize drops the spaces and dashes people type or paste into codes
func Normalize(code string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimSpace(code))
}

// IsCode reports whether s looks like an app code (six digits) rather than
// a recovery code
func IsCode(s string) bool {
	s = Normalize(s)
	if len(s) != digits {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Recovery codes: ten of them, each like "k7m2-x9qp-4hdw", used once.
const (
	RecoveryCodeCount = 10
	recoveryAlphabet  = "abcdefghjkmnpqrstuvwxyz23456789" // no 0/o, 1/l/i
	recoveryLen       = 12
)

// NewRecoveryCodes returns fresh codes to show the person once
func NewRecoveryCodes() ([]string, error) {
	codes := make([]string, RecoveryCodeCount)
	buf := make([]byte, recoveryLen)
	for i := range codes {
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		var b strings.Builder
		for j, c := range buf {
			if j > 0 && j%4 == 0 {
				b.WriteByte('-')
			}
			// 31 letters: the tiny bias of c%31 doesn't matter at 59 bits
			b.WriteByte(recoveryAlphabet[int(c)%len(recoveryAlphabet)])
		}
		codes[i] = b.String()
	}
	return codes, nil
}

// HashRecoveryCode is what is stored for a recovery code. The codes are
// random and long, so a plain SHA-256 is enough; typing them in any case,
// with or without dashes and spaces, gives the same hash.
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(Normalize(code))))
	return hex.EncodeToString(sum[:])
}
