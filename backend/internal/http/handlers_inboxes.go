package http

import (
	"errors"
	"net/http"
	"strings"

	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/user"
)

// inbox is one address and the mail it received, as the sidebar lists it
type inbox struct {
	Address string `json:"address"`
	Domain  string `json:"domain"`
	// The account that reads it; "" means no one, so admins manage it
	UserID   string `json:"user_id"`
	Username string `json:"username,omitempty"`
	Unread   int    `json:"unread"`
}

// handleListInboxes lists the inboxes the account can read: its own
// addresses, or for admins every address, including the ones no one holds
func (s *Server) handleListInboxes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	var boxes []mailbox.Mailbox
	var err error
	names := map[string]string{}
	if u.IsAdmin() {
		boxes, err = s.mailboxRepo.List(ctx)
		if err == nil {
			var users []user.User
			if users, err = s.userRepo.List(ctx); err == nil {
				for _, a := range users {
					names[a.ID] = a.Username
				}
			}
		}
	} else {
		boxes, err = s.mailboxRepo.ListByUser(ctx, u.ID)
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to list inboxes", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	viewer := viewerFor(u)
	out := make([]inbox, 0, len(boxes))
	for _, m := range boxes {
		n, err := s.emailRepo.CountUnread(ctx, email.Filters{Viewer: viewer, Address: m.Address, Folder: email.FolderInbox})
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to count unread", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		out = append(out, inbox{Address: m.Address, Domain: m.Domain(), UserID: m.UserID, Username: names[m.UserID], Unread: n})
	}
	respondJSON(w, http.StatusOK, out)
}

// handleAdminCreateInbox creates an address on a configured domain. With a
// user_id it goes to that account, with its earlier mail; without one no one
// holds it and admins read and send as it.
func (s *Server) handleAdminCreateInbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Address string `json:"address"`
		UserID  string `json:"user_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	address, status, err := s.checkAssignable(ctx, req.Address)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}

	req.UserID = strings.TrimSpace(req.UserID)
	username := ""
	if req.UserID != "" {
		target, err := s.userRepo.GetByID(ctx, req.UserID)
		if errors.Is(err, user.ErrUserNotFound) {
			http.Error(w, "Account not found", http.StatusBadRequest)
			return
		}
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to load user", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		username = target.Username
		err = s.assignMailbox(ctx, actor, address, target.ID)
		if !s.inboxSaved(w, r, err) {
			return
		}
	} else {
		_, err := s.mailboxRepo.Assign(ctx, address, "")
		if !s.inboxSaved(w, r, err) {
			return
		}
		s.logger.AuditAdmin(ctx, "mailbox.create", actor.ID, address)
	}

	respondJSON(w, http.StatusCreated, inbox{Address: address, Domain: mailbox.DomainOf(address), UserID: req.UserID, Username: username})
}

// inboxSaved answers for a failed create and reports whether it succeeded
func (s *Server) inboxSaved(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, mailbox.ErrTaken):
		http.Error(w, "That address already exists", http.StatusConflict)
	default:
		s.logger.ErrorContext(r.Context(), "failed to create inbox", "error", err)
		http.Error(w, "Failed to create the inbox", http.StatusInternalServerError)
	}
	return false
}
