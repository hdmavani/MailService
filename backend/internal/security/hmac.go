package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strconv"
	"sync"
	"time"
)

var (
	// ErrInvalidSignature indicates HMAC signature mismatch
	ErrInvalidSignature = errors.New("invalid HMAC signature")

	// ErrExpiredTimestamp indicates timestamp is outside allowed skew
	ErrExpiredTimestamp = errors.New("timestamp outside allowed skew")

	// ErrInvalidTimestamp indicates timestamp format is invalid
	ErrInvalidTimestamp = errors.New("invalid timestamp format")

	// ErrNoSecret indicates the domain has no signing secret. Domains added
	// before secrets existed were stored with ''; an empty HMAC key is public
	// knowledge, so mail for such a domain is refused until a secret is set.
	ErrNoSecret = errors.New("domain has no HMAC secret")

	// ErrReplayed indicates a signature that was already accepted: the same
	// signed request sent again, which would store the message twice
	ErrReplayed = errors.New("signature already used")
)

// maxRemembered bounds the accepted signatures kept for replay detection.
// Each is kept only until its timestamp falls outside the allowed skew, so
// this allows thousands of messages a minute; past it, new signatures go
// unremembered rather than mail being refused.
const maxRemembered = 20000

// MinSecretLength is the shortest HMAC secret an admin may set (the
// dashboard generates 64 hex characters)
const MinSecretLength = 32

// HMACVerifier handles HMAC signature verification for inbound emails
type HMACVerifier struct {
	timestampSkewSecs int

	mu   sync.Mutex
	seen map[string]int64 // accepted signature → unix time it can no longer pass the skew check
}

// NewHMACVerifier creates a new HMAC verifier
func NewHMACVerifier(timestampSkewSecs int) *HMACVerifier {
	return &HMACVerifier{
		timestampSkewSecs: timestampSkewSecs,
		seen:              map[string]int64{},
	}
}

// Verify validates the HMAC signature for an email held in memory. Inbound
// mail is checked as it streams instead, with Begin.
// The signature is computed as: HMAC_SHA256(secret, timestamp + '\n' + emailBody)
func (v *HMACVerifier) Verify(secret, timestamp, signature string, emailBody []byte) error {
	check, err := v.Begin(secret, timestamp, signature)
	if err != nil {
		return err
	}
	check.Write(emailBody)
	return check.Verify()
}

// SignatureCheck verifies a signature over a body that is written to it in
// pieces, so a message never has to be held in memory to be checked
type SignatureCheck struct {
	verifier  *HMACVerifier
	mac       hash.Hash
	signature string
	expires   int64 // when the timestamp leaves the allowed skew
}

// Begin starts checking a signed body. The secret and timestamp are checked
// at once, so a request that can never pass is refused before its body is
// read. Write the body to the result, then call Verify.
func (v *HMACVerifier) Begin(secret, timestamp, signature string) (*SignatureCheck, error) {
	if secret == "" {
		return nil, ErrNoSecret
	}
	if err := v.validateTimestamp(timestamp); err != nil {
		return nil, err
	}
	ts, _ := strconv.ParseInt(timestamp, 10, 64) // validated above
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n"))
	return &SignatureCheck{
		verifier:  v,
		mac:       mac,
		signature: signature,
		expires:   ts + int64(v.timestampSkewSecs) + 1,
	}, nil
}

// Write adds the next piece of the body. It never fails.
func (c *SignatureCheck) Write(p []byte) (int, error) {
	return c.mac.Write(p)
}

// Verify reports whether the body written so far carries the signature, and
// that the signature hasn't been accepted before. A signature is accepted at
// most once, so a captured request can't be replayed within the skew window.
func (c *SignatureCheck) Verify() error {
	expected := hex.EncodeToString(c.mac.Sum(nil))
	// Constant-time comparison to prevent timing attacks
	if !hmac.Equal([]byte(c.signature), []byte(expected)) {
		return ErrInvalidSignature
	}
	return c.verifier.remember(expected, c.expires)
}

// remember records an accepted signature, or reports it as replayed. Only
// valid signatures get here, so the map can't be filled with junk by someone
// without the secret.
func (v *HMACVerifier) remember(signature string, expires int64) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	now := time.Now().Unix()
	if until, ok := v.seen[signature]; ok && now < until {
		return ErrReplayed
	}
	if len(v.seen) >= maxRemembered {
		for sig, until := range v.seen {
			if now >= until {
				delete(v.seen, sig)
			}
		}
	}
	if len(v.seen) < maxRemembered {
		v.seen[signature] = expires
	}
	return nil
}

// validateTimestamp checks if timestamp is within allowed skew
func (v *HMACVerifier) validateTimestamp(timestampStr string) error {
	// Parse timestamp as Unix epoch
	timestamp, err := strconv.ParseInt(timestampStr, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTimestamp, err)
	}

	// Get current time
	now := time.Now().Unix()

	// Check skew: |now - timestamp| <= timestampSkewSecs
	diff := now - timestamp
	if diff < 0 {
		diff = -diff
	}

	if diff > int64(v.timestampSkewSecs) {
		return fmt.Errorf("%w: diff=%ds, allowed=%ds", ErrExpiredTimestamp, diff, v.timestampSkewSecs)
	}

	return nil
}

// GenerateSignature is a helper for testing - generates a valid signature
func GenerateSignature(secret, timestamp string, emailBody []byte) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(timestamp + "\n"))
	h.Write(emailBody)
	return hex.EncodeToString(h.Sum(nil))
}
