package http

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/contact"
)

// Contacts are an account's address book: people saved once and offered
// again when composing. They belong to the account that saved them; nobody
// else sees them, admins included.

type contactRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Note  string `json:"note"`
}

// contactError answers a contact error with the right status
func (s *Server) contactError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, contact.ErrNotFound):
		http.Error(w, "Contact not found", http.StatusNotFound)
	case errors.Is(err, contact.ErrDuplicate):
		http.Error(w, capitalize(err.Error()), http.StatusConflict)
	case errors.Is(err, contact.ErrInvalidEmail), errors.Is(err, contact.ErrInvalidName),
		errors.Is(err, contact.ErrInvalidNote), errors.Is(err, contact.ErrTooMany):
		http.Error(w, capitalize(err.Error()), http.StatusBadRequest)
	default:
		s.logger.ErrorContext(r.Context(), "contact request failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

// handleListContacts returns the signed-in account's contacts, by name
func (s *Server) handleListContacts(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	list, err := s.contactRepo.List(r.Context(), u.ID)
	if err != nil {
		s.contactError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// handleCreateContact saves a contact for the signed-in account
func (s *Server) handleCreateContact(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req contactRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	c, err := s.contactRepo.Create(r.Context(), u.ID, req.Name, req.Email, req.Note)
	if err != nil {
		s.contactError(w, r, err)
		return
	}
	respondJSON(w, http.StatusCreated, c)
}

// handleUpdateContact changes one of the account's contacts
func (s *Server) handleUpdateContact(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req contactRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	c, err := s.contactRepo.Update(r.Context(), u.ID, chi.URLParam(r, "id"), req.Name, req.Email, req.Note)
	if err != nil {
		s.contactError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, c)
}

// handleDeleteContact removes one of the account's contacts
func (s *Server) handleDeleteContact(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if err := s.contactRepo.Delete(r.Context(), u.ID, chi.URLParam(r, "id")); err != nil {
		s.contactError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
