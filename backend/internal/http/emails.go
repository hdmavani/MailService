package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/email"
)

// ownedEmail loads the email named by the {id} URL parameter if the signed-in
// account may read it (its own mail, or any mail for admins). Other
// messages are reported as not found.
func (s *Server) ownedEmail(w http.ResponseWriter, r *http.Request) (*email.Email, bool) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return nil, false
	}

	emailID := chi.URLParam(r, "id")
	e, err := s.emailRepo.GetVisible(r.Context(), emailID, viewerFor(u))
	if err != nil {
		if !errors.Is(err, email.ErrNotFound) {
			s.logger.ErrorContext(r.Context(), "failed to get email", "email_id", emailID, "error", err)
		}
		http.Error(w, "Email not found", http.StatusNotFound)
		return nil, false
	}
	return e, true
}

// folderFromQuery reads the folder to list, accepting the older
// mailbox/trash parameters as well
func folderFromQuery(q url.Values) (string, bool) {
	folder := q.Get("folder")
	if folder == "" {
		switch {
		case q.Get("trash") == "true":
			folder = email.FolderTrash
		case q.Get("mailbox") == email.FolderSent || q.Get("mailbox") == email.FolderArchive || q.Get("mailbox") == email.FolderDrafts:
			folder = q.Get("mailbox")
		default:
			folder = email.FolderInbox
		}
	}

	switch folder {
	case email.FolderInbox, email.FolderSent, email.FolderScheduled, email.FolderDrafts, email.FolderArchive, email.FolderTrash, email.FolderSpam, email.FolderPromotions, email.FolderAll:
		return folder, true
	}
	return "", false
}

// handleListEmails returns a paginated list of emails
func (s *Server) handleListEmails(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	// Parse query parameters
	domain := r.URL.Query().Get("domain")
	query := r.URL.Query().Get("q") // Capture query
	folder, ok := folderFromQuery(r.URL.Query())
	if !ok {
		http.Error(w, "Unknown folder", http.StatusBadRequest)
		return
	}

	filters := email.Filters{
		Viewer:   viewerFor(u),
		OwnerID:  r.URL.Query().Get("owner"), // admins: one account's mail
		DomainID: domain,
		Address:  strings.ToLower(strings.TrimSpace(r.URL.Query().Get("address"))),
		Folder:   folder,
		Query:    query,
		Unread:   r.URL.Query().Get("unread") == "1" || r.URL.Query().Get("unread") == "true",
		// The caller's own favorites and tags; with folder=all they are
		// found wherever the message was filed
		Favorite: r.URL.Query().Get("favorite") == "1" || r.URL.Query().Get("favorite") == "true",
		TagID:    r.URL.Query().Get("tag"),
		// One row per conversation: its newest message in the folder,
		// with how many messages it has there and how many are unread
		Threads: r.URL.Query().Get("threads") == "1" || r.URL.Query().Get("threads") == "true",
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 50 // Default limit
	}

	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}

	// Query emails
	emails, total, err := s.emailRepo.List(ctx, filters, limit, offset)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to list emails", "error", err)
		http.Error(w, "Failed to list emails", http.StatusInternalServerError)
		return
	}

	// Build response
	response := map[string]interface{}{
		"emails": emails,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	}

	respondJSON(w, http.StatusOK, response)
}

// handleGetThread returns every message of the conversation the email
// belongs to that the caller may read, oldest first: drafts and the
// trash are left out, except the email itself
func (s *Server) handleGetThread(w http.ResponseWriter, r *http.Request) {
	e, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	threadID := e.ThreadID
	if threadID == "" {
		threadID = e.ID
	}
	emails, err := s.emailRepo.Thread(r.Context(), threadID, e.ID, viewerFor(u))
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to load thread", "email_id", e.ID, "error", err)
		http.Error(w, "Failed to load conversation", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"emails": emails})
}

// handleGetEmail returns a single email's metadata
func (s *Server) handleGetEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get email from database
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	// Check if raw content should be included
	includeRaw := r.URL.Query().Get("include_raw") == "true"

	if !includeRaw {
		respondJSON(w, http.StatusOK, email)
		return
	}

	// {"email": ..., "raw_content": "<base64 of the .eml>"}, streamed: a
	// message can be tens of megabytes, and holding it plus its base64 copy
	// in memory per request adds up fast
	meta, err := json.Marshal(email)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to encode email", "email_id", email.ID, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	file, err := s.mailStore.Open(email.FilePath)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to open eml file", "file_path", email.FilePath, "error", err)
		http.Error(w, "Failed to read email content", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	allowTime(w, rawDownloadTime)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	io.WriteString(w, `{"email":`)
	w.Write(meta)
	io.WriteString(w, `,"raw_content":"`)
	enc := base64.NewEncoder(base64.StdEncoding, w)
	if _, err := io.Copy(enc, file); err != nil {
		// Too late for an error status; the client sees invalid JSON
		s.logger.ErrorContext(ctx, "failed to stream eml file", "file_path", email.FilePath, "error", err)
		return
	}
	enc.Close()
	io.WriteString(w, `"}`)
}

// rawDownloadTime is how long a client gets to download a stored message,
// past the server's default WriteTimeout: the largest allowed message over a
// slow connection
const rawDownloadTime = 10 * time.Minute

// handleGetRawEmail returns the raw .eml file for download
func (s *Server) handleGetRawEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get email metadata
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	// Open .eml file
	file, err := s.mailStore.Open(email.FilePath)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to open eml file", "file_path", email.FilePath, "error", err)
		http.Error(w, "Failed to read email content", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	// Set headers for file download
	allowTime(w, rawDownloadTime)
	w.Header().Set("Content-Type", "message/rfc822")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.eml\"", email.ID))

	// Stream file to response
	if _, err := io.Copy(w, file); err != nil {
		s.logger.ErrorContext(ctx, "failed to stream eml file", "file_path", email.FilePath, "error", err)
		// Can't send error response after streaming started
		return
	}
}

// handleMarkRead marks an email as read
func (s *Server) handleMarkRead(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	if err := s.emailRepo.MarkRead(ctx, email.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to mark email as read", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to mark email as read", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleMarkUnread clears an email's read flag so it shows as new again
func (s *Server) handleMarkUnread(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	if err := s.emailRepo.MarkUnread(ctx, email.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to mark email as unread", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to mark email as unread", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleUnreadCount returns how many inbox messages the caller hasn't read,
// scoped like the inbox listing (domain, and owner for admins). An admin's
// count leaves out other accounts' mail: opening it doesn't mark it read, so
// it would never go down.
func (s *Server) handleUnreadCount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	address := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("address")))
	n, err := s.emailRepo.CountUnread(ctx, email.Filters{
		Viewer:   viewerFor(u),
		OwnerID:  r.URL.Query().Get("owner"),
		DomainID: r.URL.Query().Get("domain"),
		Address:  address,
		Folder:   email.FolderInbox,
		// One inbox counts all of its mail; otherwise admins count their own
		Personal: address == "",
	})
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to count unread emails", "error", err)
		http.Error(w, "Failed to count unread emails", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]int{"inbox": n})
}

// handleDeleteEmail marks an email as deleted
func (s *Server) handleDeleteEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	// Mail waiting to go out is cancelled first: it goes to the trash as a draft
	if err := s.unscheduleForTrash(ctx, email); err != nil {
		s.logger.ErrorContext(ctx, "failed to cancel scheduled email", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to delete email", http.StatusInternalServerError)
		return
	}

	// Mark as deleted in repository
	if err := s.emailRepo.MarkDeleted(ctx, email.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to delete email", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to delete email", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleArchiveEmail moves an email to the archive
func (s *Server) handleArchiveEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	// Archive in repository
	if err := s.emailRepo.Archive(ctx, email.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to archive email", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to archive email", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleRestoreEmail restores a deleted or archived email
func (s *Server) handleRestoreEmail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	// Restore in repository
	if err := s.emailRepo.Restore(ctx, email.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to restore email", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to restore email", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleDeletePermanently permanently deletes an email
func (s *Server) handleDeletePermanently(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get email metadata to find file path
	email, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}

	// Delete file from disk
	if err := s.mailStore.Delete(email.FilePath); err != nil {
		// Log error but continue to delete metadata (best effort)
		s.logger.ErrorContext(ctx, "failed to delete email file", "file_path", email.FilePath, "error", err)
	}

	// Delete from repository
	if err := s.emailRepo.Delete(ctx, email.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to delete email metadata", "email_id", email.ID, "error", err)
		http.Error(w, "Failed to delete email", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleSaveDraft saves an email as a draft
func (s *Server) handleSaveDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	// Parse multipart form, bounded like a send: without a cap the upload
	// would spill to temporary files without limit
	r.Body = http.MaxBytesReader(w, r.Body, maxSendBody)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		s.logger.ErrorContext(ctx, "handleSaveDraft: failed to parse form", "error", err)
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	from := r.FormValue("from")
	to := r.FormValue("to")
	cc := r.FormValue("cc")
	bcc := r.FormValue("bcc")
	subject := r.FormValue("subject")
	body := r.FormValue("body")
	// A reply's threading, kept so the draft still answers the original
	// when it is sent later
	inReplyTo := strings.TrimSpace(r.FormValue("in_reply_to"))
	references := referenceList(r.MultipartForm.Value["references"])

	if from == "" {
		http.Error(w, "from field is required", http.StatusBadRequest)
		return
	}
	for _, id := range append([]string{inReplyTo}, references...) {
		if id != "" && !isMessageID(id) {
			http.Error(w, "in_reply_to and references must be Message-IDs like <id@host>", http.StatusBadRequest)
			return
		}
	}

	// These values are written into message headers (see handleSendEmail)
	for _, v := range append([]string{from, to, cc, bcc, subject, inReplyTo}, references...) {
		if strings.ContainsAny(v, "\r\n") {
			http.Error(w, "Header fields must not contain line breaks", http.StatusBadRequest)
			return
		}
	}

	// The From address may carry a display name ("Ann <ann@example.org>")
	fromAddr, fromDomain, err := senderAddress(from)
	if err != nil {
		http.Error(w, "Invalid from address format", http.StatusBadRequest)
		return
	}

	// Drafts are only saved as the account's own addresses
	d, err := s.domainRepo.GetByName(ctx, fromDomain)
	if err != nil {
		s.logger.ErrorContext(ctx, "handleSaveDraft: failed to get domain", "domain", fromDomain, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	allowed, err := s.mayUseAddress(ctx, u, fromAddr.Address)
	if err != nil {
		s.logger.ErrorContext(ctx, "handleSaveDraft: failed to check address", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if d == nil || !allowed {
		http.Error(w, "You can only save drafts from your own addresses", http.StatusForbidden)
		return
	}
	domainName := d.Name

	// Generate Message-ID and timestamp
	messageID := fmt.Sprintf("<%s@%s>", uuid.New().String(), domainName)
	now := time.Now()

	// Build RFC-822 content. A draft keeps its fields as typed, complete or
	// not; they're only parsed as addresses when the message is sent.
	var copies string
	if cc != "" {
		copies += "Cc: " + cc + "\r\n"
	}
	if bcc != "" {
		copies += "Bcc: " + bcc + "\r\n"
	}
	var thread string
	if inReplyTo != "" {
		thread += "In-Reply-To: " + inReplyTo + "\r\n"
	}
	if len(references) > 0 {
		thread += "References: " + strings.Join(references, " ") + "\r\n"
	}
	rfc822Content := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\n%sSubject: %s\r\nDate: %s\r\nMessage-ID: %s\r\n%sMIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s",
		from, to, copies, subject, now.Format(time.RFC1123Z), messageID, thread, body,
	)

	// Store .eml to disk under drafts mailbox
	storeResult, err := s.mailStore.Store(ctx, domainName, "drafts", strings.NewReader(rfc822Content))
	if err != nil {
		s.logger.ErrorContext(ctx, "handleSaveDraft: failed to store draft", "error", err)
		http.Error(w, "Failed to save draft", http.StatusInternalServerError)
		return
	}

	// Build recipients list
	recipients := []string{}
	if to != "" {
		recipients = append(recipients, to)
	}

	// Insert metadata record
	draftEmail := &email.Email{
		ID:         storeResult.ID,
		OwnerID:    u.ID,
		Domain:     domainName,
		Mailbox:    "drafts",
		MessageID:  messageID,
		References: append([]string{inReplyTo}, references...),
		Sender:     from,
		Recipients: recipients,
		Subject:    subject,
		ReceivedAt: now,
		FilePath:   storeResult.FilePath,
		SizeBytes:  storeResult.Size,
		Flags:      []string{"draft"},
	}

	if err := s.emailRepo.Insert(ctx, draftEmail); err != nil {
		s.logger.ErrorContext(ctx, "handleSaveDraft: failed to insert draft record", "id", draftEmail.ID, "error", err)
		http.Error(w, "Failed to save draft record", http.StatusInternalServerError)
		return
	}

	s.logger.InfoContext(ctx, "draft saved", "id", draftEmail.ID, "from", from)
	respondJSON(w, http.StatusAccepted, map[string]string{
		"id":     draftEmail.ID,
		"status": "draft",
	})
}

// isMessageID reports whether s looks like one RFC 5322 Message-ID, <left@right>
func isMessageID(s string) bool {
	return len(s) <= 998 && strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") &&
		strings.Count(s, "<") == 1 && strings.Count(s, ">") == 1 && !strings.ContainsAny(s, " \t\r\n")
}

// respondJSON writes a JSON response
func respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
