package security

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestVerifyRejectsEmptySecret(t *testing.T) {
	v := NewHMACVerifier(300)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	body := []byte("Subject: hi\r\n\r\nhello")

	// Anyone can sign with an empty key, so a domain stored without a
	// secret must not accept mail, even with a "matching" signature
	forged := GenerateSignature("", ts, body)
	if err := v.Verify("", ts, forged, body); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("empty secret: err = %v, want ErrNoSecret", err)
	}

	secret := "0123456789abcdef0123456789abcdef"
	if err := v.Verify(secret, ts, GenerateSignature(secret, ts, body), body); err != nil {
		t.Fatalf("valid signature: %v", err)
	}
	if err := v.Verify(secret, ts, forged, body); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("empty-key signature against a real secret: err = %v, want ErrInvalidSignature", err)
	}
}

// A body checked in pieces passes exactly when the whole body would
func TestStreamingCheckMatchesWholeBody(t *testing.T) {
	v := NewHMACVerifier(300)
	secret := "0123456789abcdef0123456789abcdef"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	body := []byte("Subject: hi\r\n\r\nhello there")

	check, err := v.Begin(secret, ts, GenerateSignature(secret, ts, body))
	if err != nil {
		t.Fatal(err)
	}
	check.Write(body[:7])
	check.Write(body[7:])
	if err := check.Verify(); err != nil {
		t.Errorf("valid body in two pieces: %v", err)
	}

	check, _ = v.Begin(secret, ts, GenerateSignature(secret, ts, body))
	check.Write(body[:7]) // truncated
	if err := check.Verify(); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("truncated body: err = %v, want ErrInvalidSignature", err)
	}

	// Refused before any body is read
	old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	if _, err := v.Begin(secret, old, "x"); !errors.Is(err, ErrExpiredTimestamp) {
		t.Errorf("old timestamp: err = %v, want ErrExpiredTimestamp", err)
	}
}

// The same signed request is accepted once; sent again inside the skew
// window it is a replay
func TestReplayedSignatureIsRefused(t *testing.T) {
	v := NewHMACVerifier(300)
	secret := "0123456789abcdef0123456789abcdef"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	body := []byte("Subject: hi\r\n\r\nhello")
	sig := GenerateSignature(secret, ts, body)

	if err := v.Verify(secret, ts, sig, body); err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	if err := v.Verify(secret, ts, sig, body); !errors.Is(err, ErrReplayed) {
		t.Fatalf("replay: err = %v, want ErrReplayed", err)
	}

	// A different message, or the same one re-signed later, is new
	other := []byte("Subject: hi\r\n\r\nhello again")
	if err := v.Verify(secret, ts, GenerateSignature(secret, ts, other), other); err != nil {
		t.Errorf("different body: %v", err)
	}
	later := strconv.FormatInt(time.Now().Unix()+1, 10)
	if err := v.Verify(secret, later, GenerateSignature(secret, later, body), body); err != nil {
		t.Errorf("same body, new timestamp: %v", err)
	}

	// Failed attempts are never remembered
	if err := v.Verify(secret, ts, "bogus", body); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("bogus signature: %v", err)
	}
	v.mu.Lock()
	n := len(v.seen)
	v.mu.Unlock()
	if n != 3 {
		t.Errorf("remembered %d signatures, want 3", n)
	}
}
