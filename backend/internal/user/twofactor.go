package user

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Sealer encrypts values for one row and field (cftoken.Sealer: AES-256-GCM)
type Sealer interface {
	Seal(id, plaintext string) (string, error)
	Open(id, sealed string) (string, error)
}

// sealedPrefix marks an encrypted column value, as for domain secrets
const sealedPrefix = "enc:v1:"

// ErrNoKey means an authenticator secret is encrypted but no key is set
var ErrNoKey = errors.New("authenticator secrets are encrypted, but cloudflare.token_key isn't set; restore it in maild.yaml")

// SetSealer makes the repository encrypt authenticator secrets at rest.
// Without it they're stored as they are, and encrypted ones can't be read.
func (r *Repository) SetSealer(s Sealer) { r.sealer = s }

func (r *Repository) seal(userID, field, value string) (string, error) {
	if r.sealer == nil || value == "" {
		return value, nil
	}
	sealed, err := r.sealer.Seal(userID+"\x00"+field, value)
	if err != nil {
		return "", fmt.Errorf("failed to encrypt %s: %w", field, err)
	}
	return sealedPrefix + sealed, nil
}

func (r *Repository) open(userID, field, value string) (string, error) {
	if !strings.HasPrefix(value, sealedPrefix) {
		return value, nil
	}
	if r.sealer == nil {
		return "", ErrNoKey
	}
	out, err := r.sealer.Open(userID+"\x00"+field, strings.TrimPrefix(value, sealedPrefix))
	if err != nil {
		return "", fmt.Errorf("failed to decrypt %s (was cloudflare.token_key changed?): %w", field, err)
	}
	return out, nil
}

// SetPendingTOTP keeps a new authenticator secret until the account proves
// its app has it, replacing any earlier pending one
func (r *Repository) SetPendingTOTP(ctx context.Context, userID, secret string) error {
	sealed, err := r.seal(userID, "totp_pending", secret)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `UPDATE users SET totp_pending = ? WHERE id = ?`, sealed, userID)
	if err != nil {
		return fmt.Errorf("failed to save pending secret: %w", err)
	}
	return requireRow(res)
}

// PendingTOTP returns the secret waiting to be confirmed ("" for none)
func (r *Repository) PendingTOTP(ctx context.Context, userID string) (string, error) {
	var v string
	err := r.db.QueryRowContext(ctx, `SELECT totp_pending FROM users WHERE id = ?`, userID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUserNotFound
	}
	if err != nil {
		return "", fmt.Errorf("failed to read pending secret: %w", err)
	}
	return r.open(userID, "totp_pending", v)
}

// TOTPSecret returns the account's confirmed secret ("" when two-step
// sign-in is off) and the newest step whose code was used
func (r *Repository) TOTPSecret(ctx context.Context, userID string) (string, int64, error) {
	var v string
	var last int64
	err := r.db.QueryRowContext(ctx, `SELECT totp_secret, totp_last_step FROM users WHERE id = ?`, userID).Scan(&v, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrUserNotFound
	}
	if err != nil {
		return "", 0, fmt.Errorf("failed to read secret: %w", err)
	}
	secret, err := r.open(userID, "totp_secret", v)
	return secret, last, err
}

// EnableTOTP turns two-step sign-in on with secret, whose code for step was
// just typed, and replaces the recovery codes with these hashes
func (r *Repository) EnableTOTP(ctx context.Context, userID, secret string, step int64, codeHashes []string) error {
	sealed, err := r.seal(userID, "totp_secret", secret)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET totp_secret = ?, totp_pending = '', totp_last_step = ?, updated_at = ? WHERE id = ?`,
		sealed, step, time.Now(), userID)
	if err != nil {
		return fmt.Errorf("failed to enable two-step sign-in: %w", err)
	}
	if err := requireRow(res); err != nil {
		return err
	}
	if err := replaceCodes(ctx, tx, userID, codeHashes); err != nil {
		return err
	}
	return tx.Commit()
}

// DisableTOTP turns two-step sign-in off and drops the recovery codes
func (r *Repository) DisableTOTP(ctx context.Context, userID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET totp_secret = '', totp_pending = '', totp_last_step = 0, updated_at = ? WHERE id = ?`, time.Now(), userID)
	if err != nil {
		return fmt.Errorf("failed to disable two-step sign-in: %w", err)
	}
	if err := requireRow(res); err != nil {
		return err
	}
	if err := replaceCodes(ctx, tx, userID, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// UseTOTPStep records that the code for step was used, if no code from that
// step or a later one was. Only the first of two simultaneous sign-ins with
// the same code gets true.
func (r *Repository) UseTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, userID, step)
	if err != nil {
		return false, fmt.Errorf("failed to record code: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// UseRecoveryCode spends one recovery code, reporting whether it was valid
func (r *Repository) UseRecoveryCode(ctx context.Context, userID, codeHash string) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?`, userID, codeHash)
	if err != nil {
		return false, fmt.Errorf("failed to use recovery code: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ReplaceRecoveryCodes swaps the account's recovery codes for new ones
func (r *Repository) ReplaceRecoveryCodes(ctx context.Context, userID string, codeHashes []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceCodes(ctx, tx, userID, codeHashes); err != nil {
		return err
	}
	return tx.Commit()
}

// RecoveryCodesLeft counts the account's unused recovery codes
func (r *Repository) RecoveryCodesLeft(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recovery_codes WHERE user_id = ?`, userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("failed to count recovery codes: %w", err)
	}
	return n, nil
}

func replaceCodes(ctx context.Context, tx *sql.Tx, userID string, hashes []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("failed to clear recovery codes: %w", err)
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, userID, h); err != nil {
			return fmt.Errorf("failed to save recovery code: %w", err)
		}
	}
	return nil
}
