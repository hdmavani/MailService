package http

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/filter"
)

// SetServerBlocks turns on the server-wide block list for arriving mail
func (s *Server) SetServerBlocks(b *filter.ServerBlocks) { s.filter.Server = b }

func (s *Server) serverBlocksReady(w http.ResponseWriter) bool {
	if s.filter.Server == nil {
		http.Error(w, "The server-wide block list is not available", http.StatusNotFound)
		return false
	}
	return true
}

// GET /api/admin/blocklist
func (s *Server) handleListServerBlocks(w http.ResponseWriter, r *http.Request) {
	if !s.serverBlocksReady(w) {
		return
	}
	list, err := s.filter.Server.List(r.Context())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list server blocks", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// POST /api/admin/blocklist {"field": "from"|"subject"|"body", "value": "..."}
// Mail that arrives from now on and matches goes under Spam for every
// reader; mail already stored stays where it is.
func (s *Server) handleAddServerBlock(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok || !s.serverBlocksReady(w) {
		return
	}
	var req struct {
		Field string `json:"field"`
		Value string `json:"value"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	sb, err := s.filter.Server.Add(r.Context(), req.Field, req.Value, u.ID)
	if err != nil {
		if errors.Is(err, filter.ErrInvalidServerBlock) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.logger.ErrorContext(r.Context(), "failed to add server block", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	s.logger.AuditAdmin(r.Context(), "blocklist.add", u.ID, sb.Field+":"+sb.Value)
	respondJSON(w, http.StatusCreated, sb)
}

// DELETE /api/admin/blocklist/{id}
func (s *Server) handleRemoveServerBlock(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok || !s.serverBlocksReady(w) {
		return
	}
	id := chi.URLParam(r, "id")
	switch err := s.filter.Server.Remove(r.Context(), id); {
	case errors.Is(err, filter.ErrServerBlockNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		s.logger.ErrorContext(r.Context(), "failed to remove server block", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	default:
		s.logger.AuditAdmin(r.Context(), "blocklist.remove", u.ID, id)
		w.WriteHeader(http.StatusNoContent)
	}
}
