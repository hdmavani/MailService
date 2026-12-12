package auth

import (
	"context"
	"errors"
	"time"

	"github.com/hdmavani/MailService/internal/totp"
	"github.com/hdmavani/MailService/internal/user"
)

var (
	// ErrCodeRequired: the password was right and the account asks for a
	// code from its authenticator app too
	ErrCodeRequired = errors.New("two-step code required")
	// ErrInvalidCode: the code (or recovery code) was wrong or already used
	ErrInvalidCode = errors.New("invalid two-step code")
	// ErrTwoFactorOff: the account doesn't use two-step sign-in
	ErrTwoFactorOff = errors.New("two-step sign-in is not turned on")
	// ErrTwoFactorOn: it already does
	ErrTwoFactorOn = errors.New("two-step sign-in is already on")
	// ErrNoPendingSetup: no secret was set up to confirm
	ErrNoPendingSetup = errors.New("start setting up two-step sign-in first")
)

// Wrong codes allowed per account in each window. Only someone who knows the
// password reaches the code step, so a strict per-account limit locks out no
// one else, and it is what keeps a million six-digit codes out of reach.
const (
	codeWindow         = 15 * time.Minute
	maxCodeFailures    = 5
	codeAttemptsByUser = "code\x00"
)

// verifyCode checks a code from the account's authenticator app, or one of
// its recovery codes (each works once). It returns ErrInvalidCode for a
// wrong or reused code.
func (s *Service) verifyCode(ctx context.Context, userID, code string) error {
	if totp.IsCode(code) {
		secret, last, err := s.userRepo.TOTPSecret(ctx, userID)
		if err != nil {
			return err
		}
		if secret == "" {
			return ErrInvalidCode
		}
		step, ok := totp.Match(secret, code, time.Now(), last)
		if !ok {
			return ErrInvalidCode
		}
		used, err := s.userRepo.UseTOTPStep(ctx, userID, step)
		if err != nil {
			return err
		}
		if !used { // the same code, used a moment ago
			return ErrInvalidCode
		}
		return nil
	}
	if totp.Normalize(code) == "" {
		return ErrInvalidCode
	}
	ok, err := s.userRepo.UseRecoveryCode(ctx, userID, totp.HashRecoveryCode(code))
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidCode
	}
	return nil
}

// checkSecondFactor runs the code step for an account that uses it,
// counting wrong codes against the account
func (s *Service) checkSecondFactor(ctx context.Context, u *user.User, code string) error {
	if !u.TwoFactor {
		return nil
	}
	if totp.Normalize(code) == "" {
		return ErrCodeRequired
	}
	key := codeAttemptsByUser + u.ID
	if wait := s.codeFailures.Begin(key); wait > 0 {
		return &TooManyAttemptsError{RetryAfter: wait, Codes: true}
	}
	err := s.verifyCode(ctx, u.ID, code)
	s.codeFailures.Done(key, errors.Is(err, ErrInvalidCode))
	return err
}

// TwoFactorSetup is a new authenticator secret for the account to add to its
// app: Secret to type in, URI to scan
type TwoFactorSetup struct {
	Secret string
	URI    string
}

// BeginTwoFactor confirms the password and makes a new secret, kept until a
// code from it is confirmed with EnableTwoFactor
func (s *Service) BeginTwoFactor(ctx context.Context, userID, clientIP, password, issuer string) (*TwoFactorSetup, error) {
	u, err := s.confirmPassword(ctx, userID, clientIP, password)
	if err != nil {
		return nil, err
	}
	if u.TwoFactor {
		return nil, ErrTwoFactorOn
	}
	secret, err := totp.NewSecret()
	if err != nil {
		return nil, err
	}
	if err := s.userRepo.SetPendingTOTP(ctx, userID, secret); err != nil {
		return nil, err
	}
	return &TwoFactorSetup{Secret: secret, URI: totp.URI(issuer, u.Username, secret)}, nil
}

// EnableTwoFactor turns two-step sign-in on once code proves the app has the
// pending secret. It returns the recovery codes, shown once, and a new login
// token: every other session is signed out, as after a password change.
func (s *Service) EnableTwoFactor(ctx context.Context, userID, code string) ([]string, string, error) {
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	if u.TwoFactor {
		return nil, "", ErrTwoFactorOn
	}
	secret, err := s.userRepo.PendingTOTP(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	if secret == "" {
		return nil, "", ErrNoPendingSetup
	}

	key := codeAttemptsByUser + userID
	if wait := s.codeFailures.Begin(key); wait > 0 {
		return nil, "", &TooManyAttemptsError{RetryAfter: wait, Codes: true}
	}
	step, ok := totp.Match(secret, code, time.Now(), 0)
	s.codeFailures.Done(key, !ok)
	if !ok {
		return nil, "", ErrInvalidCode
	}

	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, "", err
	}
	if err := s.userRepo.EnableTOTP(ctx, userID, secret, step, hashes); err != nil {
		return nil, "", err
	}
	token, err := s.restartSessions(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	return codes, token, nil
}

// DisableTwoFactor turns two-step sign-in off after the password and a code
// (or recovery code) are confirmed
func (s *Service) DisableTwoFactor(ctx context.Context, userID, clientIP, password, code string) error {
	if err := s.confirmPasswordAndCode(ctx, userID, clientIP, password, code); err != nil {
		return err
	}
	return s.userRepo.DisableTOTP(ctx, userID)
}

// NewRecoveryCodes replaces the account's recovery codes after the password
// and a code are confirmed, returning the new ones to show once
func (s *Service) NewRecoveryCodes(ctx context.Context, userID, clientIP, password, code string) ([]string, error) {
	if err := s.confirmPasswordAndCode(ctx, userID, clientIP, password, code); err != nil {
		return nil, err
	}
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := s.userRepo.ReplaceRecoveryCodes(ctx, userID, hashes); err != nil {
		return nil, err
	}
	return codes, nil
}

func (s *Service) confirmPasswordAndCode(ctx context.Context, userID, clientIP, password, code string) error {
	u, err := s.confirmPassword(ctx, userID, clientIP, password)
	if err != nil {
		return err
	}
	if !u.TwoFactor {
		return ErrTwoFactorOff
	}
	if err := s.checkSecondFactor(ctx, u, code); err != nil {
		if errors.Is(err, ErrCodeRequired) {
			return ErrInvalidCode
		}
		return err
	}
	return nil
}

// restartSessions signs the account out everywhere and starts one new
// session for the caller, returning its token
func (s *Service) restartSessions(ctx context.Context, userID string) (string, error) {
	if err := s.userRepo.EndAllSessions(ctx, userID); err != nil {
		return "", err
	}
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return s.GenerateToken(u)
}

func newRecoveryCodes() ([]string, []string, error) {
	codes, err := totp.NewRecoveryCodes()
	if err != nil {
		return nil, nil, err
	}
	hashes := make([]string, len(codes))
	for i, c := range codes {
		hashes[i] = totp.HashRecoveryCode(c)
	}
	return codes, hashes, nil
}
