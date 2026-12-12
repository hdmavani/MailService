package http

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/templates"
)

type templateRequest struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// templateError answers a template error with the right status
func (s *Server) templateError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, templates.ErrNotFound):
		http.Error(w, "Template not found", http.StatusNotFound)
	case errors.Is(err, templates.ErrInvalidName), errors.Is(err, templates.ErrTooLong), errors.Is(err, templates.ErrLineBreak):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		s.logger.ErrorContext(r.Context(), "template request failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

// handleListTemplates returns the signed-in account's templates
func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	list, err := s.templateRepo.ListByOwner(r.Context(), u.ID)
	if err != nil {
		s.templateError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// handleCreateTemplate saves a new template
func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req templateRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	t := &templates.Template{OwnerID: u.ID, Name: req.Name, Subject: req.Subject, Body: req.Body}
	if err := t.Validate(); err != nil {
		s.templateError(w, r, err)
		return
	}
	if err := s.templateRepo.Create(r.Context(), t); err != nil {
		s.templateError(w, r, err)
		return
	}
	respondJSON(w, http.StatusCreated, t)
}

// handleUpdateTemplate edits one of the account's templates
func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	t, err := s.templateRepo.GetForOwner(r.Context(), chi.URLParam(r, "id"), u.ID)
	if err != nil {
		s.templateError(w, r, err)
		return
	}

	var req templateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	t.Name, t.Subject, t.Body = req.Name, req.Subject, req.Body
	if err := t.Validate(); err != nil {
		s.templateError(w, r, err)
		return
	}
	if err := s.templateRepo.Update(r.Context(), t); err != nil {
		s.templateError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, t)
}

// handleDeleteTemplate removes one of the account's templates
func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if err := s.templateRepo.Delete(r.Context(), chi.URLParam(r, "id"), u.ID); err != nil {
		s.templateError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
