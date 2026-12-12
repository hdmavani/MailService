package inbound

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/domain"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/parser"
	"github.com/hdmavani/MailService/internal/security"
	"github.com/hdmavani/MailService/pkg/logger"
)

// OwnerFunc returns the account that reads mail for an address, or "" when
// no one holds it. Such mail is still stored; only admins see it.
type OwnerFunc func(ctx context.Context, address string) (string, error)

// Handler processes inbound emails from Cloudflare worker
type Handler struct {
	config       *config.Config
	logger       *logger.Logger
	emailRepo    *email.Repository
	domainRepo   *domain.Repository
	mailStore    *mailstore.Store
	parseHeaders func(string) (*parser.Headers, error)
	hmacVerifier *security.HMACVerifier
	ownerOf      OwnerFunc
	classify     ClassifyFunc
	onStored     func(ctx context.Context, e *email.Email)
}

// ClassifyFunc files a new message for the account that will read it
// (internal/filter: spam, promotion, the reader's rules)
type ClassifyFunc func(ctx context.Context, ownerID string, h *parser.Headers, body string) filter.Filing

// OnStored is called with each message once it is stored and recorded
// (webhooks); it must not block for long
func (h *Handler) OnStored(f func(ctx context.Context, e *email.Email)) { h.onStored = f }

// NewHandler creates a new inbound email handler
func NewHandler(
	cfg *config.Config,
	log *logger.Logger,
	emailRepo *email.Repository,
	domainRepo *domain.Repository,
	mailStore *mailstore.Store,
	parseHeaders func(string) (*parser.Headers, error),
	hmacVerifier *security.HMACVerifier,
	ownerOf OwnerFunc,
	classify ClassifyFunc,
) *Handler {
	return &Handler{
		config:       cfg,
		logger:       log,
		emailRepo:    emailRepo,
		domainRepo:   domainRepo,
		mailStore:    mailStore,
		parseHeaders: parseHeaders,
		hmacVerifier: hmacVerifier,
		ownerOf:      ownerOf,
		classify:     classify,
	}
}

// Handle processes POST /api/inbound/email requests
func (h *Handler) Handle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Validate Content-Type
	if r.Header.Get("Content-Type") != "message/rfc822" {
		h.logger.WarnContext(ctx, "rejected: invalid content-type",
			"content_type", r.Header.Get("Content-Type"),
			"client_ip", security.ClientIP(r))
		http.Error(w, "Content-Type must be message/rfc822", http.StatusBadRequest)
		return
	}

	// Extract required headers
	domain := r.Header.Get("X-Mail-Domain")
	mailbox := r.Header.Get("X-Mailbox")
	signature := r.Header.Get("X-Mail-Signature")
	timestamp := r.Header.Get("X-Mail-Timestamp")

	if domain == "" || mailbox == "" || signature == "" || timestamp == "" {
		h.logger.WarnContext(ctx, "rejected: missing headers",
			"domain", domain,
			"mailbox", mailbox,
			"has_signature", signature != "",
			"has_timestamp", timestamp != "",
			"client_ip", security.ClientIP(r))
		http.Error(w, "Missing required headers", http.StatusBadRequest)
		return
	}

	// Get domain HMAC secret
	domainRecord, err := h.domainRepo.GetByName(ctx, domain)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get domain", "domain", domain, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if domainRecord == nil {
		h.logger.AuditSecurityViolation(ctx, "unknown_domain", domain, security.ClientIP(r))
		h.logger.WarnContext(ctx, "rejected: unknown domain",
			"domain", domain,
			"mailbox", mailbox,
			"client_ip", security.ClientIP(r))
		http.Error(w, "Domain not configured", http.StatusForbidden)
		return
	}
	domainSecret := domainRecord.HMACSecret
	domain = domainRecord.Name // canonical (lowercase) name for storage

	// The mailbox becomes a directory name: exactly one address at this
	// domain, with nothing in it that could act as a path
	local, mailboxDomain, ok := strings.Cut(strings.ToLower(mailbox), "@")
	if !ok || mailboxDomain != domain || local == "" || strings.ContainsAny(local, "/\\\x00") {
		h.logger.WarnContext(ctx, "rejected: mailbox outside domain",
			"domain", domain,
			"mailbox", mailbox,
			"client_ip", security.ClientIP(r))
		http.Error(w, "Mailbox does not belong to domain", http.StatusBadRequest)
		return
	}

	// Check email size limit
	if r.ContentLength > h.config.Storage.MaxSizeBytes {
		h.logger.WarnContext(ctx, "rejected: email too large",
			"domain", domain,
			"mailbox", mailbox,
			"size", r.ContentLength,
			"max_size", h.config.Storage.MaxSizeBytes,
			"client_ip", security.ClientIP(r))
		http.Error(w, "Email too large", http.StatusRequestEntityTooLarge)
		return
	}

	// The secret and timestamp are checked before any of the body is read
	check, err := h.hmacVerifier.Begin(domainSecret, timestamp, signature)
	if err != nil {
		h.rejectSignature(w, r, domain, mailbox, timestamp, err)
		return
	}

	// Stream the body to disk through the signature check; it is kept only
	// if the signature matches. Never held in memory, so concurrent large
	// messages can't exhaust it.
	body := http.MaxBytesReader(w, r.Body, h.config.Storage.MaxSizeBytes)
	var signatureErr error
	storeResult, err := h.mailStore.StoreVerified(ctx, domain, mailbox, io.TeeReader(body, check), func() error {
		signatureErr = check.Verify()
		return signatureErr
	})
	if signatureErr != nil {
		h.rejectSignature(w, r, domain, mailbox, timestamp, signatureErr)
		return
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		h.logger.WarnContext(ctx, "rejected: email too large",
			"domain", domain,
			"mailbox", mailbox,
			"max_size", h.config.Storage.MaxSizeBytes,
			"client_ip", security.ClientIP(r))
		http.Error(w, "Email too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to store email", "error", err)
		http.Error(w, "Failed to store email", http.StatusInternalServerError)
		return
	}

	// Find who reads this address. A lookup failure still stores the message,
	// unassigned: inbound mail is never dropped because of a bookkeeping error.
	ownerID := ""
	if h.ownerOf != nil {
		if ownerID, err = h.ownerOf(ctx, mailbox); err != nil {
			h.logger.ErrorContext(ctx, "failed to look up mailbox owner; storing unassigned",
				"mailbox", mailbox, "error", err)
			ownerID = ""
		}
	}

	// Parse headers from saved .eml file
	emlPath := h.mailStore.Get(storeResult.FilePath)
	headers, err := h.parseHeaders(emlPath)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to parse headers", "file_path", emlPath, "error", err)
		// Continue anyway - we can still store metadata without parsed headers
	}

	// The Worker retries when it doesn't get our answer, so a message may
	// arrive again after it was stored. The same Message-ID in the same
	// mailbox is that retry: keep the first copy and answer as if stored. A
	// failed lookup stores it anyway; a duplicate beats a lost message.
	if headers != nil && headers.MessageID != "" {
		existing, err := h.emailRepo.IDByMessageID(ctx, mailbox, headers.MessageID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to check for a duplicate; storing it", "error", err)
		} else if existing != "" {
			if err := h.mailStore.Delete(storeResult.FilePath); err != nil {
				h.logger.ErrorContext(ctx, "failed to remove duplicate file", "file_path", storeResult.FilePath, "error", err)
			}
			h.logger.InfoContext(ctx, "duplicate inbound message skipped",
				"id", existing, "domain", domain, "mailbox", mailbox)
			writeAccepted(w, existing, "duplicate")
			return
		}
	}

	// Build email metadata
	emailRecord := &email.Email{
		ID:         storeResult.ID,
		OwnerID:    ownerID,
		Domain:     domain,
		Mailbox:    mailbox,
		FilePath:   storeResult.FilePath,
		SizeBytes:  storeResult.Size,
		Flags:      []string{}, // Start with no flags
		ReceivedAt: time.Now(),
	}

	// Add parsed headers if available
	var filing filter.Filing
	if headers != nil {
		emailRecord.MessageID = headers.MessageID
		emailRecord.Sender = headers.From
		emailRecord.Recipients = headers.To
		emailRecord.Subject = headers.Subject
		emailRecord.References = headers.References
		// The text, for a sign-in code and for rules that test the body
		text := readText(emlPath)
		emailRecord.Code = parser.FindCode(headers.Subject, text)
		if h.classify != nil {
			filing = h.classify(ctx, ownerID, headers, text)
			emailRecord.Flags = append(emailRecord.Flags, filing.Flags...)
		}
		// ReceivedAt stays the arrival time. The sender's Date header is
		// theirs to set (a future date would pin a message to the top); it
		// stays in the .eml for anyone who wants it.
	}

	// Insert metadata into database
	if err := h.emailRepo.Insert(ctx, emailRecord); err != nil {
		h.logger.ErrorContext(ctx, "failed to insert email metadata", "error", err)
		http.Error(w, "Failed to save email metadata", http.StatusInternalServerError)
		return
	}

	// The reader's rules may star or tag it; the message is stored either way
	if err := filing.Mark(ctx, storeResult.ID); err != nil {
		h.logger.ErrorContext(ctx, "failed to apply rules to email", "id", storeResult.ID, "error", err)
	}

	if h.onStored != nil {
		h.onStored(ctx, emailRecord)
	}

	// Log audit entry
	h.logger.AuditInbound(ctx, storeResult.ID, domain, mailbox, emailRecord.Sender, storeResult.Size)

	writeAccepted(w, storeResult.ID, "stored")
}

// writeAccepted answers 202 with the message's ID and what became of it
func writeAccepted(w http.ResponseWriter, id, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{"id": id, "status": status})
}

// rejectSignature answers a request whose signature or timestamp is wrong
func (h *Handler) rejectSignature(w http.ResponseWriter, r *http.Request, domain, mailbox, timestamp string, err error) {
	ctx := r.Context()
	h.logger.AuditSecurityViolation(ctx, "hmac_failure", err.Error(), security.ClientIP(r))
	h.logger.WarnContext(ctx, "rejected: HMAC verification failed",
		"domain", domain,
		"mailbox", mailbox,
		"timestamp", timestamp,
		"error", err.Error(),
		"client_ip", security.ClientIP(r))
	http.Error(w, "Invalid signature", http.StatusForbidden)
}

// readText reads a stored message's text ("" when it can't be read: the
// message is stored either way)
func readText(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	return parser.ArrivalText(f)
}
