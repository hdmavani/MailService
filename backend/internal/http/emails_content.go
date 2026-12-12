package http

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/parser"
)

// handleGetEmailContent answers with a message decoded for a mail app: its
// headers, text and HTML bodies and its attachments (parser.Content). The
// native apps read mail through this, so MIME is parsed in one place. The
// HTML is the sender's, uncleaned: the apps render it with scripts and
// remote content blocked.
func (s *Server) handleGetEmailContent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	e, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}
	f, err := s.mailStore.Open(e.FilePath)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to open eml file", "file_path", e.FilePath, "error", err)
		http.Error(w, "Failed to read email content", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	content, err := parser.ReadContent(f)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to parse eml file", "email_id", e.ID, "error", err)
		http.Error(w, "This message could not be read", http.StatusUnprocessableEntity)
		return
	}
	respondJSON(w, http.StatusOK, content)
}

// handleGetAttachment sends one attachment of a message, decoded, as a
// download. It is always application/octet-stream: content written by an
// outsider is never served with a type a browser would render on this origin.
func (s *Server) handleGetAttachment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	index, err := strconv.Atoi(chi.URLParam(r, "index"))
	if err != nil || index < 0 {
		http.Error(w, "Attachment not found", http.StatusNotFound)
		return
	}
	e, ok := s.ownedEmail(w, r)
	if !ok {
		return
	}
	f, err := s.mailStore.Open(e.FilePath)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to open eml file", "file_path", e.FilePath, "error", err)
		http.Error(w, "Failed to read email content", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	started := false
	err = parser.OpenAttachment(f, index, func(a parser.Attachment, body io.Reader) error {
		started = true
		allowTime(w, rawDownloadTime)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", attachmentDisposition(a.Filename, index))
		_, err := io.Copy(w, body)
		return err
	})
	switch {
	case errors.Is(err, parser.ErrNoAttachment):
		http.Error(w, "Attachment not found", http.StatusNotFound)
	case err != nil && !started:
		s.logger.WarnContext(ctx, "failed to parse eml file", "email_id", e.ID, "error", err)
		http.Error(w, "This message could not be read", http.StatusUnprocessableEntity)
	case err != nil:
		// Can't send an error once the body has started
		s.logger.WarnContext(ctx, "failed to stream attachment", "email_id", e.ID, "error", err)
	}
}

// attachmentDisposition names a download after the attachment, without path
// separators or control characters, falling back to a name from its index
func attachmentDisposition(filename string, index int) string {
	name := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(filename))
	name = strings.Trim(name, ". ")
	if name == "" {
		name = "attachment-" + strconv.Itoa(index+1)
	}
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}
