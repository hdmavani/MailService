package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/user"
)

// adminUser is an account as shown to operators, with the addresses it reads
type adminUser struct {
	user.User
	Mailboxes []string `json:"mailboxes"`
}

// adminTargetUser loads the account named by the {id} URL parameter
func (s *Server) adminTargetUser(w http.ResponseWriter, r *http.Request) (*user.User, bool) {
	u, err := s.userRepo.GetByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			http.Error(w, "User not found", http.StatusNotFound)
		} else {
			s.logger.ErrorContext(r.Context(), "failed to load user", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
		return nil, false
	}
	return u, true
}

// keepsAnAdmin answers 400 unless another active admin remains after target
// stops being one, so operators can't lock themselves out.
func (s *Server) keepsAnAdmin(w http.ResponseWriter, r *http.Request, actor, target *user.User) bool {
	if target.ID == actor.ID {
		http.Error(w, "You can't demote or suspend your own account", http.StatusBadRequest)
		return false
	}
	n, err := s.userRepo.CountActiveAdmins(r.Context())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to count admins", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return false
	}
	if n <= 1 {
		http.Error(w, "At least one active admin is required", http.StatusBadRequest)
		return false
	}
	return true
}

// handleAdminListUsers returns every account with its addresses
func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	users, err := s.userRepo.List(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to list users", "error", err)
		http.Error(w, "Failed to list users", http.StatusInternalServerError)
		return
	}
	boxes, err := s.mailboxRepo.List(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to list mailboxes", "error", err)
		http.Error(w, "Failed to list users", http.StatusInternalServerError)
		return
	}

	byUser := map[string][]string{}
	for _, m := range boxes {
		byUser[m.UserID] = append(byUser[m.UserID], m.Address)
	}

	out := make([]adminUser, 0, len(users))
	for _, u := range users {
		out = append(out, adminUser{User: u, Mailboxes: nonNil(byUser[u.ID])})
	}
	respondJSON(w, http.StatusOK, out)
}

// writeAdminUser responds with one account and its current addresses
func (s *Server) writeAdminUser(w http.ResponseWriter, r *http.Request, status int, u *user.User) {
	boxes, err := s.mailboxRepo.ListByUser(r.Context(), u.ID)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to list mailboxes", "user_id", u.ID, "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	addresses := make([]string, 0, len(boxes))
	for _, m := range boxes {
		addresses = append(addresses, m.Address)
	}
	respondJSON(w, status, adminUser{User: *u, Mailboxes: addresses})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type createUserRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
	// Addresses to assign straight away, e.g. ["alice@example.com"]
	Mailboxes []string `json:"mailboxes"`
}

// handleAdminCreateUser creates an account, optionally with addresses
func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	var req createUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	u := &user.User{
		Username: user.NormalizeUsername(req.Username),
		Email:    strings.TrimSpace(req.Email),
		Role:     req.Role,
		Status:   user.StatusActive,
	}
	if u.Role == "" {
		u.Role = user.RoleUser
	}

	for _, err := range []error{
		user.ValidateUsername(u.Username),
		user.ValidateEmail(u.Email),
		user.ValidatePassword(req.Password),
		user.ValidateRole(u.Role),
	} {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	addresses := make([]string, 0, len(req.Mailboxes))
	for _, raw := range req.Mailboxes {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		address, status, err := s.checkAssignable(ctx, raw)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		addresses = append(addresses, address)
	}

	// The UNIQUE index is case-sensitive; usernames are matched case-insensitively
	if _, err := s.userRepo.GetByUsername(ctx, u.Username); err == nil {
		http.Error(w, user.ErrUsernameTaken.Error(), http.StatusConflict)
		return
	} else if !errors.Is(err, user.ErrUserNotFound) {
		s.logger.ErrorContext(ctx, "failed to check username", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to hash password", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	u.PasswordHash = hash

	if err := s.userRepo.Create(ctx, u); err != nil {
		if errors.Is(err, user.ErrUsernameTaken) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.logger.ErrorContext(ctx, "failed to create user", "error", err)
		http.Error(w, "Failed to create user", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAdmin(ctx, "user.create", actor.ID, u.ID)
	for _, address := range addresses {
		if err := s.assignMailbox(ctx, actor, address, u.ID); err != nil {
			// The account exists; report the address problem without hiding that
			s.logger.ErrorContext(ctx, "failed to assign mailbox to new user", "address", address, "error", err)
			http.Error(w, "Account created, but "+address+" could not be assigned: "+err.Error(), http.StatusConflict)
			return
		}
	}
	s.writeAdminUser(w, r, http.StatusCreated, u)
}

type updateUserRequest struct {
	Email  *string `json:"email"`
	Role   *string `json:"role"`
	Status *string `json:"status"`
}

// handleAdminUpdateUser changes an account's email, role or status
func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	target, ok := s.adminTargetUser(w, r)
	if !ok {
		return
	}

	var req updateUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	wasActiveAdmin := target.IsAdmin() && target.IsActive()

	if req.Email != nil {
		email := strings.TrimSpace(*req.Email)
		if err := user.ValidateEmail(email); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		target.Email = email
	}
	if req.Role != nil {
		if err := user.ValidateRole(*req.Role); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		target.Role = *req.Role
	}
	if req.Status != nil {
		if err := user.ValidateStatus(*req.Status); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		target.Status = *req.Status
	}

	if wasActiveAdmin && !(target.IsAdmin() && target.IsActive()) && !s.keepsAnAdmin(w, r, actor, target) {
		return
	}

	if err := s.userRepo.Update(ctx, target); err != nil {
		s.logger.ErrorContext(ctx, "failed to update user", "error", err)
		http.Error(w, "Failed to update user", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAdmin(ctx, "user.update", actor.ID, target.ID)
	s.writeAdminUser(w, r, http.StatusOK, target)
}

// handleAdminResetPassword sets a new password for an account
func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	target, ok := s.adminTargetUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := user.ValidatePassword(req.Password); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to hash password", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if err := s.userRepo.UpdatePassword(ctx, target.ID, hash); err != nil {
		s.logger.ErrorContext(ctx, "failed to reset password", "error", err)
		http.Error(w, "Failed to reset password", http.StatusInternalServerError)
		return
	}
	// A reset takes the account back; agent tokens made before it go too
	if _, err := s.tokenRepo.RevokeAllForUser(ctx, target.ID); err != nil {
		s.logger.ErrorContext(ctx, "failed to revoke agent tokens", "error", err)
		http.Error(w, "Password reset, but its agent tokens could not be revoked", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAdmin(ctx, "user.password_reset", actor.ID, target.ID)
	w.WriteHeader(http.StatusNoContent)
}

// handleAdminDeleteUser removes an account and unassigns its addresses.
// Its stored mail keeps the deleted account's ID as owner: admins still read
// it, and whoever is given one of its addresses later can't claim it, since
// claiming only takes mail that never had an owner.
func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	target, ok := s.adminTargetUser(w, r)
	if !ok {
		return
	}

	if target.ID == actor.ID {
		http.Error(w, "You can't delete your own account", http.StatusBadRequest)
		return
	}
	if target.IsAdmin() && target.IsActive() && !s.keepsAnAdmin(w, r, actor, target) {
		return
	}

	// Addresses first, so new mail stops going to an account that is going away
	for _, step := range []struct {
		what string
		run  func(context.Context, string) error
	}{
		{"addresses", s.mailboxRepo.DeleteByUser},
		{"agent tokens", s.tokenRepo.DeleteByUser},
		{"templates", s.templateRepo.DeleteByOwner},
		{"favorites", s.emailRepo.DeleteFavoritesByUser},
		{"tags", s.tagRepo.DeleteByUser},
		{"contacts", s.contactRepo.DeleteByUser},
		{"signatures", s.signatureRepo.DeleteByUser},
		{"rules", s.deleteRules},
		{"webhooks", s.deleteWebhooks},
		{"account", s.userRepo.Delete},
	} {
		if err := step.run(ctx, target.ID); err != nil {
			s.logger.ErrorContext(ctx, "failed to delete user", "step", step.what, "error", err)
			http.Error(w, "Failed to delete user", http.StatusInternalServerError)
			return
		}
	}

	s.logger.AuditAdmin(ctx, "user.delete", actor.ID, target.ID)
	w.WriteHeader(http.StatusNoContent)
}

// checkAssignable normalizes an address and checks that its domain is
// configured and no one holds it yet. On failure it returns the HTTP status
// to answer with.
func (s *Server) checkAssignable(ctx context.Context, raw string) (string, int, error) {
	address, err := mailbox.Normalize(raw)
	if err != nil {
		return "", http.StatusBadRequest, err
	}
	d, err := s.domainRepo.GetByName(ctx, mailbox.DomainOf(address))
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to load domain", "error", err)
		return "", http.StatusInternalServerError, errors.New("Internal Server Error")
	}
	if d == nil {
		return "", http.StatusBadRequest, errors.New("add the domain " + mailbox.DomainOf(address) + " first")
	}
	owner, err := s.mailboxRepo.OwnerOf(ctx, address)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to look up mailbox", "error", err)
		return "", http.StatusInternalServerError, errors.New("Internal Server Error")
	}
	if owner != "" {
		return "", http.StatusConflict, mailbox.ErrTaken
	}
	return address, 0, nil
}

// assignMailbox gives an address to an account, along with the mail it
// received while no one held it
func (s *Server) assignMailbox(ctx context.Context, actor *user.User, address, userID string) error {
	if _, err := s.mailboxRepo.Assign(ctx, address, userID); err != nil {
		return err
	}
	if err := s.emailRepo.ClaimMailbox(ctx, address, userID); err != nil {
		return err
	}
	s.logger.AuditAdmin(ctx, "mailbox.assign", actor.ID, address)
	return nil
}

// handleAdminAssignMailbox gives an account an address to read and send as
func (s *Server) handleAdminAssignMailbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	target, ok := s.adminTargetUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Address string `json:"address"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	address, status, err := s.checkAssignable(ctx, req.Address)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}

	if err := s.assignMailbox(ctx, actor, address, target.ID); err != nil {
		if errors.Is(err, mailbox.ErrTaken) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.logger.ErrorContext(ctx, "failed to assign mailbox", "error", err)
		http.Error(w, "Failed to assign address", http.StatusInternalServerError)
		return
	}
	s.writeAdminUser(w, r, http.StatusOK, target)
}

// handleAdminRemoveMailbox unassigns an address. Mail it already received
// stays with the account that read it.
func (s *Server) handleAdminRemoveMailbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}

	address, err := url.PathUnescape(chi.URLParam(r, "address"))
	if err != nil {
		http.Error(w, "Invalid address", http.StatusBadRequest)
		return
	}
	if err := s.mailboxRepo.Remove(ctx, address); err != nil {
		if errors.Is(err, mailbox.ErrNotFound) {
			http.Error(w, "Address not assigned", http.StatusNotFound)
			return
		}
		s.logger.ErrorContext(ctx, "failed to remove mailbox", "error", err)
		http.Error(w, "Failed to remove address", http.StatusInternalServerError)
		return
	}

	s.logger.AuditAdmin(ctx, "mailbox.remove", actor.ID, address)
	w.WriteHeader(http.StatusNoContent)
}
