package auth

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/internal/user"
	"github.com/hdmavani/MailService/pkg/logger"
)

// Failed sign-ins allowed in each window before further attempts are refused.
//
// The everyday limit is per username and client address, so someone guessing
// at an account blocks only their own address, not the account's owner. The
// client address is the one Cloudflare or our own proxy saw (see
// security.ClientIP), so a caller can't make up new ones. A per-username
// limit backs it up against guessing spread over many real addresses;
// locking an owner out takes that many failures from several addresses.
const (
	loginWindow       = 15 * time.Minute
	maxFailuresByPair = 10 // one username from one address
	maxFailuresByUser = 50 // one username from anywhere
	maxFailuresByIP   = 50 // one address, any usernames
	maxUsernameKeyLen = 128
)

type Handler struct {
	service *Service
	logger  *logger.Logger
	byPair  *security.AttemptLimiter
	byUser  *security.AttemptLimiter
	byIP    *security.AttemptLimiter
}

func NewHandler(service *Service, log *logger.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  log,
		byPair:  security.NewAttemptLimiter(maxFailuresByPair, loginWindow),
		byUser:  security.NewAttemptLimiter(maxFailuresByUser, loginWindow),
		byIP:    security.NewAttemptLimiter(maxFailuresByIP, loginWindow),
	}
}

// limit is one limiter and the key an attempt counts against there
type limit struct {
	limiter *security.AttemptLimiter
	key     string
}

// reserve takes an attempt on every limit, or none: if one refuses, those
// already taken are released and the longest wait is returned
func reserve(limits []limit) time.Duration {
	for i, l := range limits {
		if wait := l.limiter.Begin(l.key); wait > 0 {
			for _, taken := range limits[:i] {
				taken.limiter.Done(taken.key, false)
			}
			return wait
		}
	}
	return 0
}

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// From the authenticator app, or a recovery code, for accounts with
	// two-step sign-in. Sent again with the password: there is no
	// half-signed-in state to keep.
	Code string `json:"code,omitempty"`
}

// TwoFactorHeader on a 401 from /api/login says the password was right and
// a code from the authenticator app is needed (or the one sent was wrong)
const TwoFactorHeader = "X-Two-Factor"

type LoginResponse struct {
	Token string     `json:"token"`
	User  *user.User `json:"user"`
}

func (h *Handler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	userKey := user.NormalizeUsername(req.Username)
	if len(userKey) > maxUsernameKeyLen {
		userKey = userKey[:maxUsernameKeyLen]
	}
	ipKey := security.ClientIP(r)
	pairKey := userKey + "\x00" + ipKey

	// Reserved before the password is checked, so a blocked caller learns
	// nothing and simultaneous attempts are all counted
	limits := []limit{{h.byPair, pairKey}, {h.byUser, userKey}, {h.byIP, ipKey}}
	if wait := reserve(limits); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		http.Error(w, "Too many failed sign-in attempts. Try again later.", http.StatusTooManyRequests)
		return
	}

	token, u, err := h.service.Login(r.Context(), req.Username, req.Password, req.Code)
	// A wrong code counts as a failed sign-in too; being asked for one doesn't
	failed := errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrInvalidCode)
	for _, l := range limits {
		l.limiter.Done(l.key, failed)
	}

	if err != nil {
		var tooMany *TooManyAttemptsError
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		case errors.Is(err, ErrCodeRequired):
			w.Header().Set(TwoFactorHeader, "required")
			http.Error(w, "Enter the code from your authenticator app", http.StatusUnauthorized)
		case errors.Is(err, ErrInvalidCode):
			w.Header().Set(TwoFactorHeader, "required")
			http.Error(w, "That code didn't work. Check it and try again.", http.StatusUnauthorized)
		case errors.As(err, &tooMany):
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooMany.RetryAfter.Seconds()))))
			http.Error(w, "Too many wrong codes. Try again later.", http.StatusTooManyRequests)
		case errors.Is(err, ErrAccountSuspended):
			http.Error(w, "This account is suspended. Contact your administrator.", http.StatusForbidden)
		default:
			h.logger.Error("login failed", "error", err)
			http.Error(w, "Internal Login Error", http.StatusInternalServerError)
		}
		return
	}

	// Only this address's count is cleared: the per-username backstop keeps
	// counting failures from elsewhere
	h.byPair.Reset(pairKey)

	// The dashboard uses the HttpOnly cookie; API clients use the token. The
	// cookie is set only for the dashboard's own requests (SessionHeader):
	// otherwise another site could post its own credentials here and sign
	// the visitor into the attacker's account (login CSRF).
	if r.Header.Get(SessionHeader) != "" {
		SetSessionCookie(w, r, token)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(LoginResponse{Token: token, User: u})
}
