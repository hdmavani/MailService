package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/hdmavani/MailService/internal/update"
)

// The installed version (everyone signed in) and updates (admins, Settings ->
// Updates). maild never replaces itself: an install writes a request that the
// root updater set up by install.sh carries out (internal/update).

// SetUpdater gives the server the version and update service
func (s *Server) SetUpdater(u *update.Service) {
	s.updater = u
}

// handleAbout answers which version of MailService this server runs
func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	version := "dev"
	if s.updater != nil {
		version = s.updater.Version()
	}
	respondJSON(w, http.StatusOK, map[string]string{"version": version})
}

func (s *Server) needUpdater(w http.ResponseWriter) bool {
	if s.updater == nil {
		http.Error(w, "Updates aren't available on this server", http.StatusNotFound)
		return false
	}
	return true
}

// handleUpdateStatus returns the version, the last check and the last install
func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !s.needUpdater(w) {
		return
	}
	respondJSON(w, http.StatusOK, s.updater.Status(r.Context()))
}

// handleUpdateCheck asks GitHub for the latest release now. A failed check
// still answers 200 with the status, whose check_error says what went wrong.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if !s.needUpdater(w) {
		return
	}
	st, err := s.updater.Check(r.Context())
	if errors.Is(err, update.ErrUnsupported) {
		http.Error(w, st.Reason, http.StatusConflict)
		return
	}
	respondJSON(w, http.StatusOK, st)
}

// handleUpdateInstall asks the updater to install the latest release
func (s *Server) handleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if !s.needUpdater(w) {
		return
	}
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || req.Version == "" {
		http.Error(w, "Say which version to install", http.StatusBadRequest)
		return
	}
	st, err := s.updater.Install(r.Context(), req.Version)
	switch {
	case errors.Is(err, update.ErrUnsupported):
		http.Error(w, st.Reason, http.StatusConflict)
		return
	case errors.Is(err, update.ErrUnknown), errors.Is(err, update.ErrNotNewer),
		errors.Is(err, update.ErrBusy), errors.Is(err, update.ErrNoBuild):
		http.Error(w, capitalize(err.Error()), http.StatusConflict)
		return
	case err != nil:
		s.logger.ErrorContext(r.Context(), "failed to request an update", "version", req.Version, "error", err)
		http.Error(w, capitalize(err.Error()), http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(r.Context(), "update.install", u.ID, req.Version)
	respondJSON(w, http.StatusAccepted, st)
}

// handleUpdateAuto turns automatic updates on or off
func (s *Server) handleUpdateAuto(w http.ResponseWriter, r *http.Request) {
	if !s.needUpdater(w) {
		return
	}
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Auto *bool `json:"auto"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || req.Auto == nil {
		http.Error(w, "Say whether to update automatically", http.StatusBadRequest)
		return
	}
	if err := s.updater.SetAuto(r.Context(), *req.Auto); err != nil {
		if errors.Is(err, update.ErrUnsupported) {
			http.Error(w, s.updater.Status(r.Context()).Reason, http.StatusConflict)
			return
		}
		s.logger.ErrorContext(r.Context(), "failed to save the automatic update setting", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	action := "update.auto_off"
	if *req.Auto {
		action = "update.auto_on"
	}
	s.logger.AuditAdmin(r.Context(), action, u.ID, "")
	respondJSON(w, http.StatusOK, s.updater.Status(r.Context()))
}
