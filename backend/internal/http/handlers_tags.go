package http

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/tag"
)

// Favorites and tags are how an account finds a message again. Both belong
// to the account that set them: an admin reading someone else's mail stars
// and tags it for themselves, and neither sees the other's marks.

// handleSetFavorite stars a message for the signed-in account (POST) or
// takes the star off (DELETE)
func (s *Server) handleSetFavorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.currentUser(w, r)
		if !ok {
			return
		}
		e, ok := s.ownedEmail(w, r)
		if !ok {
			return
		}
		if err := s.emailRepo.SetFavorite(r.Context(), u.ID, e.ID, on); err != nil {
			s.logger.ErrorContext(r.Context(), "failed to set favorite", "email_id", e.ID, "error", err)
			http.Error(w, "Failed to update favorite", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

// tagError answers a tag error with the right status
func (s *Server) tagError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, tag.ErrNotFound):
		http.Error(w, "Tag not found", http.StatusNotFound)
	case errors.Is(err, tag.ErrDuplicate):
		http.Error(w, "You already have a tag with that name", http.StatusConflict)
	case errors.Is(err, tag.ErrInvalidName), errors.Is(err, tag.ErrInvalidColor), errors.Is(err, tag.ErrTooMany):
		http.Error(w, capitalize(err.Error()), http.StatusBadRequest)
	default:
		s.logger.ErrorContext(r.Context(), "tag request failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

// capitalize makes an error message a sentence for a person
func capitalize(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}

type tagRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"` // one of tag.Colors; empty for the default
}

// GET /api/tags
func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	list, err := s.tagRepo.List(r.Context(), u.ID)
	if err != nil {
		s.tagError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// POST /api/tags {"name": "Invoices", "color": "green"}
func (s *Server) handleCreateTag(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req tagRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	t, err := s.tagRepo.Create(r.Context(), u.ID, req.Name, req.Color)
	if err != nil {
		s.tagError(w, r, err)
		return
	}
	respondJSON(w, http.StatusCreated, t)
}

// PUT /api/tags/{id} {"name": "Bills", "color": "blue"}
// Renames or recolors a tag; the messages it is on keep it.
func (s *Server) handleUpdateTag(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req tagRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	t, err := s.tagRepo.Update(r.Context(), u.ID, chi.URLParam(r, "id"), req.Name, req.Color)
	if err != nil {
		s.tagError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, t)
}

// DELETE /api/tags/{id}
// Deletes a tag and takes it off every message. No mail is deleted.
func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if err := s.tagRepo.Delete(r.Context(), u.ID, chi.URLParam(r, "id")); err != nil {
		s.tagError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTagEmail puts one of the signed-in account's tags on a message
// (POST /api/emails/{id}/tags/{tag}) or takes it off (DELETE)
func (s *Server) handleTagEmail(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.currentUser(w, r)
		if !ok {
			return
		}
		e, ok := s.ownedEmail(w, r)
		if !ok {
			return
		}
		change := s.tagRepo.Unassign
		if on {
			change = s.tagRepo.Assign
		}
		if err := change(r.Context(), u.ID, chi.URLParam(r, "tag"), e.ID); err != nil {
			s.tagError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}
