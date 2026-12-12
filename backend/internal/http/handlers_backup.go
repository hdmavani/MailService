package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/maintenance"
)

// Backups and retention, for admins (Settings -> Backups). maild takes a
// database snapshot every day next to the database and empties the trash
// and spam of old mail (internal/maintenance); these routes show that, take
// a snapshot now, download one, download a full backup of the database and
// every message, and change how long the trash and spam keep mail.

// SetMaintenance gives the server the backup and retention jobs
func (s *Server) SetMaintenance(m *maintenance.Service) {
	s.maintenance = m
}

func (s *Server) needMaintenance(w http.ResponseWriter) bool {
	if s.maintenance == nil {
		http.Error(w, "Backups aren't available on this server", http.StatusNotFound)
		return false
	}
	return true
}

// handleBackupStatus returns the snapshots, retention and the last runs
func (s *Server) handleBackupStatus(w http.ResponseWriter, r *http.Request) {
	if !s.needMaintenance(w) {
		return
	}
	st, err := s.maintenance.Status(r.Context())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to read backup status", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, st)
}

// handleBackupNow takes a database snapshot now
func (s *Server) handleBackupNow(w http.ResponseWriter, r *http.Request) {
	if !s.needMaintenance(w) {
		return
	}
	snap, err := s.maintenance.SnapshotNow(r.Context())
	switch {
	case errors.Is(err, maintenance.ErrNoSnapshots):
		http.Error(w, "Database snapshots are turned off in maild's config (backup.disabled)", http.StatusConflict)
		return
	case err != nil:
		s.logger.ErrorContext(r.Context(), "database snapshot failed", "error", err)
		http.Error(w, "The snapshot failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if u, ok := s.currentUser(w, r); ok {
		s.logger.AuditAdmin(r.Context(), "backup.snapshot", u.ID, snap.Name)
	}
	respondJSON(w, http.StatusCreated, snap)
}

// handleBackupDownload sends one database snapshot
func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	if !s.needMaintenance(w) {
		return
	}
	name := chi.URLParam(r, "name")
	f, info, err := s.maintenance.OpenSnapshot(name)
	if errors.Is(err, maintenance.ErrNotFound) || errors.Is(err, maintenance.ErrNoSnapshots) {
		http.Error(w, "No such snapshot", http.StatusNotFound)
		return
	}
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to open snapshot", "name", name, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	if u, ok := s.currentUser(w, r); ok {
		s.logger.AuditAdmin(r.Context(), "backup.download", u.ID, name)
	}
	allowTime(w, 30*time.Minute)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name))
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// handleBackupArchive streams a full backup: a fresh database snapshot and
// every message, as .tar.gz. It can be large; nothing is held in memory.
func (s *Server) handleBackupArchive(w http.ResponseWriter, r *http.Request) {
	if !s.needMaintenance(w) {
		return
	}
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	s.logger.AuditAdmin(r.Context(), "backup.archive", u.ID, "")
	allowTime(w, 6*time.Hour)
	name := "mailservice-backup-" + time.Now().UTC().Format("20060102-150405") + ".tar.gz"
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name))
	if err := s.maintenance.WriteArchive(r.Context(), w); err != nil {
		// Headers are gone by now; the download ends early and the archive
		// is incomplete, which tar and gzip both report
		s.logger.ErrorContext(r.Context(), "full backup failed", "error", err)
	}
}

// handleSetRetention changes how long the trash and spam keep mail
func (s *Server) handleSetRetention(w http.ResponseWriter, r *http.Request) {
	if !s.needMaintenance(w) {
		return
	}
	var req maintenance.Retention
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if err := s.maintenance.SetRetention(r.Context(), req); err != nil {
		if errors.Is(err, maintenance.ErrBadDays) {
			http.Error(w, capitalize(err.Error()), http.StatusBadRequest)
			return
		}
		s.logger.ErrorContext(r.Context(), "failed to save retention", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if u, ok := s.currentUser(w, r); ok {
		s.logger.AuditAdmin(r.Context(), "retention.update", u.ID, fmt.Sprintf("trash=%d spam=%d", req.TrashDays, req.SpamDays))
	}
	respondJSON(w, http.StatusOK, req)
}
