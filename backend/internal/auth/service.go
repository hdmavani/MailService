package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hdmavani/MailService/internal/apitoken"
	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/user"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountSuspended   = errors.New("account suspended")
	ErrInvalidToken       = errors.New("invalid token")
)

// Failed password confirmations allowed in each window. These checks run
// inside a signed-in session (creating an agent token, changing the password),
// where they are what stops someone holding a stolen session from taking over
// the account, so they are limited like sign-in is.
//
// The everyday limit is per account and client address, so someone guessing
// with a stolen session blocks only their own address: the owner, elsewhere,
// can still change the password and sign them out. A looser per-account limit
// backs it up against guessing spread over many addresses.
const (
	passwordCheckWindow       = 15 * time.Minute
	maxPasswordFailuresByPair = 10 // one account from one address
	maxPasswordFailuresByUser = 50 // one account from anywhere
)

// TooManyAttemptsError is returned when an account has failed too many
// password confirmations; RetryAfter says when the next one is allowed
type TooManyAttemptsError struct {
	RetryAfter time.Duration
	Codes      bool // two-step codes ran out, not passwords
}

func (e *TooManyAttemptsError) Error() string {
	if e.Codes {
		return "too many wrong two-step codes"
	}
	return "too many failed password attempts"
}

// Service handles authentication logic
type Service struct {
	userRepo *user.Repository
	tokens   *apitoken.Repository
	config   *config.Config

	// Agent tokens: failed lookups per client address, and requests per token
	tokenFailures *security.AttemptLimiter
	tokenRequests *security.AttemptLimiter

	// Failed password confirmations (VerifyPassword, ChangePassword), per
	// account and client address, and per account
	passwordByPair *security.AttemptLimiter
	passwordByUser *security.AttemptLimiter

	// Wrong two-step codes, per account (see maxCodeFailures)
	codeFailures *security.AttemptLimiter

	// dummyHash is compared against when a username doesn't exist, so the
	// response time doesn't reveal which usernames are registered.
	dummyHash []byte
}

// NewService creates a new auth service
func NewService(userRepo *user.Repository, tokens *apitoken.Repository, cfg *config.Config) *Service {
	dummyHash, _ := bcrypt.GenerateFromPassword([]byte("timing-equalizer"), bcrypt.DefaultCost)
	return &Service{
		userRepo:      userRepo,
		tokens:        tokens,
		config:        cfg,
		dummyHash:     dummyHash,
		tokenFailures: security.NewAttemptLimiter(maxTokenFailuresByIP, tokenWindow),
		tokenRequests: security.NewAttemptLimiter(maxRequestsPerToken, tokenWindow),

		passwordByPair: security.NewAttemptLimiter(maxPasswordFailuresByPair, passwordCheckWindow),
		passwordByUser: security.NewAttemptLimiter(maxPasswordFailuresByUser, passwordCheckWindow),
		codeFailures:   security.NewAttemptLimiter(maxCodeFailures, codeWindow),
	}
}

// VerifyPassword checks an account's current password, for actions that
// need it confirmed again even within a valid session
// clientIP is the caller's address (security.ClientIP); failures count against it.
func (s *Service) VerifyPassword(ctx context.Context, userID, clientIP, password string) error {
	_, err := s.confirmPassword(ctx, userID, clientIP, password)
	return err
}

// confirmPassword checks password against the account's current one, counting
// failures against the account. Once it has failed too often it refuses
// without checking and returns a *TooManyAttemptsError.
func (s *Service) confirmPassword(ctx context.Context, userID, clientIP, password string) (*user.User, error) {
	// Reserved before the check, so simultaneous guesses are all counted
	limits := []limit{{s.passwordByPair, userID + "\x00" + clientIP}, {s.passwordByUser, userID}}
	if wait := reserve(limits); wait > 0 {
		return nil, &TooManyAttemptsError{RetryAfter: wait}
	}
	failed := false
	defer func() {
		for _, l := range limits {
			l.limiter.Done(l.key, failed)
		}
	}()

	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch user: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		failed = true
		return nil, ErrInvalidCredentials
	}
	return u, nil
}

// HashPassword returns the bcrypt hash stored for an account password
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(hash), nil
}

// Login verifies credentials and returns a JWT along with the signed-in user.
// An account with two-step sign-in needs code too: without one it gets
// ErrCodeRequired, with a wrong one ErrInvalidCode.
func (s *Service) Login(ctx context.Context, username, password, code string) (string, *user.User, error) {
	// fetching user
	u, err := s.userRepo.GetByUsername(ctx, user.NormalizeUsername(username))
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
			return "", nil, ErrInvalidCredentials
		}
		return "", nil, fmt.Errorf("failed to fetch user: %w", err)
	}

	// Verify password
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return "", nil, ErrInvalidCredentials
	}

	// Checked after the password so suspension isn't revealed to guessers
	if !u.IsActive() {
		return "", nil, ErrAccountSuspended
	}

	if err := s.checkSecondFactor(ctx, u, code); err != nil {
		return "", nil, err
	}

	// Generate JWT
	token, err := s.GenerateToken(u)
	if err != nil {
		return "", nil, err
	}

	if err := s.userRepo.TouchLastLogin(ctx, u.ID); err == nil {
		now := time.Now()
		u.LastLoginAt = &now
	}

	return token, u, nil
}

// GenerateToken starts a session for a user and returns its login token
func (s *Service) GenerateToken(u *user.User) (string, error) {
	sid, err := s.userRepo.CreateSession(context.Background(), u.ID)
	if err != nil {
		return "", err
	}
	return s.signToken(u, sid)
}

// signToken issues a login token for an existing session
func (s *Service) signToken(u *user.User, sid string) (string, error) {
	expirationTime := time.Now().Add(SessionLifetime)
	claims := &Claims{
		UserID:       u.ID,
		Username:     u.Username,
		Role:         u.Role,
		TokenVersion: u.TokenVersion,
		SessionID:    sid,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "mail-service-backend",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(s.config.Auth.JWTSecret))
	if err != nil {
		return "", fmt.Errorf("failed to sign token: %w", err)
	}

	return tokenString, nil
}

// ParseToken validates a JWT and returns its claims
func (s *Service) ParseToken(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		return []byte(s.config.Auth.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

// ChangePassword verifies the old password and sets the new one. The change
// revokes every existing login token for the account, including the one used
// for this request, so it returns a fresh token for the caller to keep using.
// It also revokes all of the account's agent tokens.
func (s *Service) ChangePassword(ctx context.Context, userID, clientIP, oldPassword, newPassword string) (string, error) {
	if _, err := s.confirmPassword(ctx, userID, clientIP, oldPassword); err != nil {
		return "", err
	}

	if err := user.ValidatePassword(newPassword); err != nil {
		return "", err
	}
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return "", err
	}

	if err := s.userRepo.UpdatePassword(ctx, userID, newHash); err != nil {
		return "", fmt.Errorf("failed to update password: %w", err)
	}
	// Agent tokens go too: a password change is how an account is taken back
	// after a compromise, and a token minted by an intruder must not survive it
	if _, err := s.tokens.RevokeAllForUser(ctx, userID); err != nil {
		return "", err
	}

	// Every other session ends with it (token_version does that too; this
	// keeps the sessions table truthful)
	if err := s.userRepo.EndAllSessions(ctx, userID); err != nil {
		return "", err
	}

	// Reload for the bumped token_version
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("failed to reload user: %w", err)
	}
	return s.GenerateToken(u)
}
