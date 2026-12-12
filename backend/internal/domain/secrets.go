package domain

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Sealer encrypts values for one row and field (cftoken.Sealer: AES-256-GCM)
type Sealer interface {
	Seal(id, plaintext string) (string, error)
	Open(id, sealed string) (string, error)
}

// sealedPrefix marks an encrypted column value; anything else is plaintext
// written before a key was configured
const sealedPrefix = "enc:v1:"

// ErrNoKey means a stored secret is encrypted but no key is configured
var ErrNoKey = errors.New("domain secrets are encrypted, but cloudflare.token_key isn't set; restore it in maild.yaml")

// SetSealer makes the repository encrypt domain signing secrets and relay
// configs (with their SMTP passwords) at rest. Without it they're stored as
// they are, and encrypted ones can't be read.
func (r *Repository) SetSealer(s Sealer) { r.sealer = s }

// Encrypted reports whether new values are stored encrypted
func (r *Repository) Encrypted() bool { return r.sealer != nil }

// sealFor binds a value to its row and column, so a value copied elsewhere
// in the table doesn't open
func sealFor(id, field string) string { return id + "\x00" + field }

func (r *Repository) encode(id, field, value string) (string, error) {
	if r.sealer == nil || value == "" || strings.HasPrefix(value, sealedPrefix) {
		return value, nil
	}
	sealed, err := r.sealer.Seal(sealFor(id, field), value)
	if err != nil {
		return "", fmt.Errorf("failed to encrypt domain %s: %w", field, err)
	}
	return sealedPrefix + sealed, nil
}

func (r *Repository) decode(id, field, value string) (string, error) {
	if !strings.HasPrefix(value, sealedPrefix) {
		return value, nil
	}
	if r.sealer == nil {
		return "", ErrNoKey
	}
	out, err := r.sealer.Open(sealFor(id, field), strings.TrimPrefix(value, sealedPrefix))
	if err != nil {
		return "", fmt.Errorf("failed to decrypt domain %s (was cloudflare.token_key changed?): %w", field, err)
	}
	return out, nil
}

// EncryptStored encrypts signing secrets and relay configs that were stored
// before a key was set. Safe to run repeatedly; returns how many domains
// changed.
func (r *Repository) EncryptStored(ctx context.Context) (int, error) {
	if r.sealer == nil {
		return 0, nil
	}
	type row struct{ id, secret, config string }
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, COALESCE(hmac_secret, ''), COALESCE(CAST(outbound_config AS TEXT), '') FROM domains`)
	if err != nil {
		return 0, fmt.Errorf("failed to read domain secrets: %w", err)
	}
	var pending []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.secret, &x.config); err != nil {
			rows.Close()
			return 0, err
		}
		if (x.secret != "" && !strings.HasPrefix(x.secret, sealedPrefix)) ||
			(x.config != "" && x.config != "{}" && !strings.HasPrefix(x.config, sealedPrefix)) {
			pending = append(pending, x)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	for i, x := range pending {
		secret, err := r.encode(x.id, "hmac_secret", x.secret)
		if err != nil {
			return i, err
		}
		config := x.config
		if config != "{}" {
			if config, err = r.encode(x.id, "outbound_config", x.config); err != nil {
				return i, err
			}
		}
		if _, err := r.db.ExecContext(ctx, `UPDATE domains SET hmac_secret = ?, outbound_config = ? WHERE id = ?`,
			secret, []byte(config), x.id); err != nil {
			return i, fmt.Errorf("failed to encrypt domain secrets: %w", err)
		}
	}
	return len(pending), nil
}
