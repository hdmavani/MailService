// Package cftoken keeps Cloudflare API tokens an admin saved for setting up
// domains. Tokens are encrypted at rest with AES-256-GCM under a key from the
// config (cloudflare.token_key), so the database or a backup of it alone
// doesn't give them away. They are never sent back to the dashboard.
package cftoken

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
)

// KeySize is the length of the encryption key in bytes (AES-256)
const KeySize = 32

// Sealer encrypts and decrypts saved tokens
type Sealer struct {
	aead cipher.AEAD
}

// NewSealer takes the key as hex, 64 characters (openssl rand -hex 32)
func NewSealer(hexKey string) (*Sealer, error) {
	key, err := hex.DecodeString(hexKey)
	if err != nil || len(key) != KeySize {
		return nil, fmt.Errorf("the Cloudflare token key must be %d hex characters (openssl rand -hex 32)", KeySize*2)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

// Seal encrypts plaintext for the row id. The id is bound in as associated
// data, so a sealed value copied onto another row doesn't open.
func (s *Sealer) Seal(id, plaintext string) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := s.aead.Seal(nonce, nonce, []byte(plaintext), []byte(id))
	return base64.StdEncoding.EncodeToString(out), nil
}

// ErrCannotOpen means a saved token can't be decrypted, usually because the
// key changed since it was saved
var ErrCannotOpen = errors.New("this saved Cloudflare token can't be decrypted (was cloudflare.token_key changed?); delete it and add it again")

// Open decrypts a value Seal made for the row id
func (s *Sealer) Open(id, sealed string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	n := s.aead.NonceSize()
	if err != nil || len(raw) < n {
		return "", ErrCannotOpen
	}
	out, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(id))
	if err != nil {
		return "", ErrCannotOpen
	}
	return string(out), nil
}
