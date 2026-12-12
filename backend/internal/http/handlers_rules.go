package http

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/filter"
)

// SetRules turns on each account's rules for arriving mail
func (s *Server) SetRules(rules *filter.RuleStore) {
	s.filter.Rules = rules
}

// ruleError answers a rule store error
func (s *Server) ruleError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, filter.ErrInvalidRule):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, filter.ErrRuleNotFound):
		http.Error(w, "Rule not found", http.StatusNotFound)
	default:
		s.logger.ErrorContext(r.Context(), "rule request failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

// rulesFor checks that rules are on and returns the signed-in account's ID
func (s *Server) rulesFor(w http.ResponseWriter, r *http.Request) (string, bool) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return "", false
	}
	if s.filter.Rules == nil {
		http.Error(w, "Rules are not available", http.StatusNotFound)
		return "", false
	}
	return u.ID, true
}

// GET /api/rules: the signed-in account's rules in the order they are tried
func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.rulesFor(w, r)
	if !ok {
		return
	}
	list, err := s.filter.Rules.List(r.Context(), userID)
	if err != nil {
		s.ruleError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// POST /api/rules: a new rule, tried after the others
func (s *Server) handleCreateRule(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.rulesFor(w, r)
	if !ok {
		return
	}
	var in filter.RuleInput
	if !decodeJSON(w, r, &in) {
		return
	}
	rule, err := s.filter.Rules.Create(r.Context(), userID, in)
	if err != nil {
		s.ruleError(w, r, err)
		return
	}
	respondJSON(w, http.StatusCreated, rule)
}

// PUT /api/rules/{id}
func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.rulesFor(w, r)
	if !ok {
		return
	}
	var in filter.RuleInput
	if !decodeJSON(w, r, &in) {
		return
	}
	rule, err := s.filter.Rules.Update(r.Context(), userID, chi.URLParam(r, "id"), in)
	if err != nil {
		s.ruleError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, rule)
}

// DELETE /api/rules/{id}
func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.rulesFor(w, r)
	if !ok {
		return
	}
	if err := s.filter.Rules.Delete(r.Context(), userID, chi.URLParam(r, "id")); err != nil {
		s.ruleError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/rules/reorder {"ids": [...every rule, in the new order]}
func (s *Server) handleReorderRules(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.rulesFor(w, r)
	if !ok {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.filter.Rules.Reorder(r.Context(), userID, req.IDs); err != nil {
		s.ruleError(w, r, err)
		return
	}
	s.handleListRules(w, r)
}

// maxRuleRun is how many inbox messages one run of a rule looks at
const maxRuleRun = 5000

// POST /api/rules/{id}/run: applies one rule to the mail already in the
// inbox its rules apply to: the account's own, and for admins also inboxes
// no one holds (never another account's), and answers {"matched": n}
func (s *Server) handleRunRule(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.rulesFor(w, r)
	if !ok {
		return
	}
	u, _ := s.currentUser(w, r)
	ctx := r.Context()
	rules, err := s.filter.Rules.List(ctx, userID)
	if err != nil {
		s.ruleError(w, r, err)
		return
	}
	var rule *filter.Rule
	for i := range rules {
		if rules[i].ID == chi.URLParam(r, "id") {
			rule = &rules[i]
		}
	}
	if rule == nil {
		s.ruleError(w, r, filter.ErrRuleNotFound)
		return
	}

	// Find the matches first: filing them changes what the inbox lists. A
	// rule on the body reads each message's text from disk, which takes
	// longer on a big inbox.
	needsBody := rule.NeedsBody()
	if needsBody {
		allowTime(w, 5*time.Minute)
	}
	var matched []string
	filters := email.Filters{Viewer: email.Viewer{UserID: userID}, Folder: email.FolderInbox}
	if u.IsAdmin() {
		filters.Viewer.All, filters.Personal = true, true // owner_id is the admin's or ''
	}
	for offset := 0; offset < maxRuleRun; offset += 500 {
		page, _, err := s.emailRepo.List(ctx, filters, 500, offset)
		if err != nil {
			s.ruleError(w, r, err)
			return
		}
		for _, e := range page {
			m := filter.Message{From: e.Sender, To: e.Recipients, Subject: e.Subject}
			if needsBody {
				m.Body = s.storedText(e.FilePath)
			}
			if rule.Matches(m) {
				matched = append(matched, e.ID)
			}
		}
		if len(page) < 500 {
			break
		}
	}
	for _, id := range matched {
		if err := s.applyRule(ctx, userID, id, rule.Actions); err != nil {
			s.ruleError(w, r, err)
			return
		}
	}
	respondJSON(w, http.StatusOK, map[string]int{"matched": len(matched)})
}

// applyRule does a rule's actions to a stored message
func (s *Server) applyRule(ctx context.Context, userID, id string, a filter.Actions) error {
	var err error
	switch a.Folder {
	case filter.FolderArchive:
		err = s.emailRepo.Archive(ctx, id)
	case filter.FolderPromotions:
		err = s.emailRepo.SetCategory(ctx, id, email.FlagPromotion)
	case filter.FolderSpam:
		err = s.emailRepo.SetCategory(ctx, id, email.FlagSpam)
	case filter.FolderTrash:
		err = s.emailRepo.MarkDeleted(ctx, id)
	}
	if err == nil && a.Read {
		err = s.emailRepo.MarkRead(ctx, id)
	}
	if err == nil && a.Favorite {
		err = s.emailRepo.SetFavorite(ctx, userID, id, true)
	}
	if err == nil && a.TagID != "" {
		// A tag deleted since the rule was saved is skipped
		if aerr := s.tagRepo.Assign(ctx, userID, a.TagID, id); aerr != nil {
			s.logger.WarnContext(ctx, "rule could not tag message", "email_id", id, "error", aerr)
		}
	}
	return err
}

// deleteRules removes an account's rules, for an account going away
func (s *Server) deleteRules(ctx context.Context, userID string) error {
	if s.filter.Rules == nil {
		return nil
	}
	return s.filter.Rules.DeleteByUser(ctx, userID)
}
