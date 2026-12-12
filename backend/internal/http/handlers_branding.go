package http

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Branding: an admin names the service, gives the sign-in page a picture,
// and can show every signed-in reader a short announcement. Stored in the
// settings table.
const (
	settingSiteName    = "branding.site_name"
	settingBackground  = "branding.background" // base64 of the image bytes
	settingBannerText  = "branding.banner_text"
	settingBannerLevel = "branding.banner_level"

	maxSiteNameLen   = 60
	maxBannerLen     = 500
	maxBackgroundLen = 2 << 20 // bytes of image
)

// Branding is what the sign-in page and the dashboard show (GET
// /api/branding, no sign-in needed)
type Branding struct {
	SiteName string `json:"site_name"` // "" for the default name
	// The sign-in background's address, changing whenever the picture
	// does; "" when there is none
	Background string `json:"background"`
}

// Banner is the announcement signed-in readers see (GET /api/banner)
type Banner struct {
	Text  string `json:"text"`  // "" when there is none
	Level string `json:"level"` // info or warning
	// Changes with the text, so a reader who closed one announcement sees
	// the next
	ID string `json:"id"`
}

// backgroundType names the image type of b from its bytes, or "" when it
// isn't a PNG, JPEG or WebP. What the uploader called it doesn't matter.
func backgroundType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case len(b) > 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

func (s *Server) branding(r *http.Request) (Branding, error) {
	ctx := r.Context()
	name, err := s.settingsRepo.Get(ctx, settingSiteName)
	if err != nil {
		return Branding{}, err
	}
	bg, err := s.settingsRepo.Get(ctx, settingBackground)
	if err != nil {
		return Branding{}, err
	}
	b := Branding{SiteName: name}
	if bg != "" {
		b.Background = "/api/branding/background?v=" + shortHash(bg)
	}
	return b, nil
}

// GET /api/branding
func (s *Server) handleGetBranding(w http.ResponseWriter, r *http.Request) {
	b, err := s.branding(r)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to read branding", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	respondJSON(w, http.StatusOK, b)
}

// GET /api/branding/background: the sign-in picture (no sign-in needed)
func (s *Server) handleGetBackground(w http.ResponseWriter, r *http.Request) {
	enc, err := s.settingsRepo.Get(r.Context(), settingBackground)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to read background", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	img, err := base64.StdEncoding.DecodeString(enc)
	typ := backgroundType(img)
	if enc == "" || err != nil || typ == "" {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", typ)
	// The address carries the picture's hash, so it can be kept a while
	h.Set("Cache-Control", "public, max-age=86400")
	w.Write(img)
}

// PUT /api/admin/branding/background: the picture's bytes as the body
// (PNG, JPEG or WebP, up to 2 MB)
func (s *Server) handleSetBackground(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	img, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBackgroundLen))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "The picture can be up to 2 MB", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "Couldn't read the picture", http.StatusBadRequest)
		return
	}
	if backgroundType(img) == "" {
		http.Error(w, "Use a PNG, JPEG or WebP picture", http.StatusBadRequest)
		return
	}
	if err := s.settingsRepo.Set(r.Context(), settingBackground, base64.StdEncoding.EncodeToString(img)); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to save background", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(r.Context(), "branding.background", u.ID, "set")
	b, _ := s.branding(r)
	respondJSON(w, http.StatusOK, b)
}

// DELETE /api/admin/branding/background
func (s *Server) handleDeleteBackground(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if err := s.settingsRepo.Set(r.Context(), settingBackground, ""); err != nil {
		s.logger.ErrorContext(r.Context(), "failed to remove background", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(r.Context(), "branding.background", u.ID, "removed")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) banner(r *http.Request) (Banner, error) {
	text, err := s.settingsRepo.Get(r.Context(), settingBannerText)
	if err != nil {
		return Banner{}, err
	}
	level, err := s.settingsRepo.Get(r.Context(), settingBannerLevel)
	if err != nil {
		return Banner{}, err
	}
	if level != "warning" {
		level = "info"
	}
	b := Banner{Text: text, Level: level}
	if text != "" {
		b.ID = shortHash(level + "\n" + text)
	}
	return b, nil
}

// GET /api/banner (signed in)
func (s *Server) handleGetBanner(w http.ResponseWriter, r *http.Request) {
	b, err := s.banner(r)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to read banner", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, b)
}

// PUT /api/admin/branding {"site_name", "banner_text", "banner_level"}:
// every field is replaced; "" clears it
func (s *Server) handleSetBranding(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		SiteName    string `json:"site_name"`
		BannerText  string `json:"banner_text"`
		BannerLevel string `json:"banner_level"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.Join(strings.Fields(req.SiteName), " ")
	text := strings.TrimSpace(req.BannerText)
	switch {
	case utf8.RuneCountInString(name) > maxSiteNameLen:
		http.Error(w, "The name can be up to 60 characters", http.StatusBadRequest)
		return
	case utf8.RuneCountInString(text) > maxBannerLen:
		http.Error(w, "The announcement can be up to 500 characters", http.StatusBadRequest)
		return
	case req.BannerLevel != "" && req.BannerLevel != "info" && req.BannerLevel != "warning":
		http.Error(w, "The announcement is info or warning", http.StatusBadRequest)
		return
	}
	for key, value := range map[string]string{settingSiteName: name, settingBannerText: text, settingBannerLevel: req.BannerLevel} {
		if err := s.settingsRepo.Set(r.Context(), key, value); err != nil {
			s.logger.ErrorContext(r.Context(), "failed to save branding", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
	}
	s.logger.AuditAdmin(r.Context(), "branding.update", u.ID, name)
	b, _ := s.branding(r)
	banner, _ := s.banner(r)
	respondJSON(w, http.StatusOK, map[string]any{"branding": b, "banner": banner})
}
