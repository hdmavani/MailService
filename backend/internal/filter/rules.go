package filter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hdmavani/MailService/internal/db"
)

// Rules are each account's own: when arriving mail it reads matches a
// rule's conditions, the rule files it (inbox, archive, promotions, spam or
// trash), marks it read, stars it or tags it. Like the block list, a rule
// never drops anything; the reader can always move a message back.
const (
	MaxRules      = 100
	MaxConditions = 10
	MaxValueLen   = 200
	MaxNameLen    = 100
)

// Condition fields and operators
const (
	FieldFrom    = "from"    // the From header: its name or address
	FieldTo      = "to"      // any To or Cc recipient
	FieldSubject = "subject" // the subject
	FieldBody    = "body"    // the message's text (HTML reduced to text); contains and doesn't contain only

	OpContains    = "contains"
	OpNotContains = "not_contains"
	OpIs          = "is"        // the whole address (from, to) or subject
	OpEndsWith    = "ends_with" // e.g. "@example.com" (from, to: the address)
)

// Folders a rule can file mail in
const (
	FolderInbox      = "inbox" // even what the headers would file under Promotions or Spam
	FolderArchive    = "archive"
	FolderPromotions = "promotions"
	FolderSpam       = "spam"
	FolderTrash      = "trash"
)

var (
	ErrRuleNotFound = errors.New("rule not found")
	ErrInvalidRule  = errors.New("invalid rule")
)

// Condition is one test on an arriving message
type Condition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// Actions is what a matching rule does
type Actions struct {
	Folder   string `json:"folder,omitempty"` // "" leaves it where it would go
	Read     bool   `json:"read,omitempty"`
	Favorite bool   `json:"favorite,omitempty"`
	TagID    string `json:"tag_id,omitempty"` // one of the account's tags
	Stop     bool   `json:"stop,omitempty"`   // later rules aren't tried
}

// Rule is one of an account's rules
type Rule struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	MatchAll   bool        `json:"match_all"` // every condition, or any one of them
	Conditions []Condition `json:"conditions"`
	Actions    Actions     `json:"actions"`
	CreatedAt  time.Time   `json:"created_at"`
}

// RuleInput is what a client sends to create or change a rule
type RuleInput struct {
	Name       string      `json:"name"`
	Enabled    *bool       `json:"enabled"` // nil: enabled
	MatchAll   bool        `json:"match_all"`
	Conditions []Condition `json:"conditions"`
	Actions    Actions     `json:"actions"`
}

// Message is what rules look at in an arriving message
type Message struct {
	From    string   // the From header as written
	To      []string // To and Cc recipients as written
	Subject string
	Body    string // its text (parser.ArrivalText); "" when it wasn't read
}

// Outcome is what an account's matching rules add up to
type Outcome struct {
	Folder   string // set by the first matching rule that names one
	Read     bool
	Favorite bool
	TagIDs   []string
}

// RuleStore keeps the rules
type RuleStore struct {
	db *db.DB
}

// NewRuleStore creates a rule store
func NewRuleStore(database *db.DB) *RuleStore {
	return &RuleStore{db: database}
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRule, fmt.Sprintf(format, a...))
}

// clean checks a rule and puts it in its stored form (values trimmed, a
// default name)
func (s *RuleStore) clean(ctx context.Context, userID string, in RuleInput) (Rule, error) {
	r := Rule{Name: strings.TrimSpace(in.Name), Enabled: in.Enabled == nil || *in.Enabled, MatchAll: in.MatchAll, Actions: in.Actions}
	if len(in.Conditions) == 0 {
		return r, invalid("add at least one condition")
	}
	if len(in.Conditions) > MaxConditions {
		return r, invalid("a rule can have up to %d conditions", MaxConditions)
	}
	for _, c := range in.Conditions {
		c.Value = strings.TrimSpace(c.Value)
		switch c.Field {
		case FieldFrom, FieldTo, FieldSubject, FieldBody:
		default:
			return r, invalid("unknown field %q", c.Field)
		}
		switch c.Op {
		case OpContains, OpNotContains, OpIs, OpEndsWith:
		default:
			return r, invalid("unknown test %q", c.Op)
		}
		if c.Field == FieldBody && c.Op != OpContains && c.Op != OpNotContains {
			return r, invalid("the body can only be tested with contains or doesn't contain")
		}
		if c.Value == "" {
			return r, invalid("every condition needs a value")
		}
		if len([]rune(c.Value)) > MaxValueLen {
			return r, invalid("values can be up to %d characters", MaxValueLen)
		}
		r.Conditions = append(r.Conditions, c)
	}

	a := &r.Actions
	switch a.Folder {
	case "", FolderInbox, FolderArchive, FolderPromotions, FolderSpam, FolderTrash:
	default:
		return r, invalid("unknown folder %q", a.Folder)
	}
	if a.TagID != "" {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tags WHERE id = ? AND user_id = ?`, a.TagID, userID).Scan(&n); err != nil {
			return r, err
		}
		if n == 0 {
			return r, invalid("that tag doesn't exist")
		}
	}
	if a.Folder == "" && !a.Read && !a.Favorite && a.TagID == "" {
		return r, invalid("choose at least one action")
	}

	if r.Name == "" {
		c := r.Conditions[0]
		r.Name = fmt.Sprintf("%s %s %s", c.Field, strings.ReplaceAll(c.Op, "_", " "), c.Value)
	}
	if n := []rune(r.Name); len(n) > MaxNameLen {
		r.Name = string(n[:MaxNameLen])
	}
	return r, nil
}

const ruleColumns = `id, name, enabled, match_all, conditions, actions, created_at`

func scanRule(row interface{ Scan(...any) error }) (Rule, error) {
	var r Rule
	var conds, acts string
	if err := row.Scan(&r.ID, &r.Name, &r.Enabled, &r.MatchAll, &conds, &acts, &r.CreatedAt); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(conds), &r.Conditions); err != nil {
		return r, fmt.Errorf("rule %s: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(acts), &r.Actions); err != nil {
		return r, fmt.Errorf("rule %s: %w", r.ID, err)
	}
	return r, nil
}

// List returns an account's rules in the order they are tried
func (s *RuleStore) List(ctx context.Context, userID string) ([]Rule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+ruleColumns+` FROM rules WHERE user_id = ? ORDER BY position, created_at`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list rules: %w", err)
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *RuleStore) get(ctx context.Context, userID, id string) (*Rule, error) {
	r, err := scanRule(s.db.QueryRowContext(ctx, `SELECT `+ruleColumns+` FROM rules WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRuleNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Create adds a rule after the account's others
func (s *RuleStore) Create(ctx context.Context, userID string, in RuleInput) (*Rule, error) {
	r, err := s.clean(ctx, userID, in)
	if err != nil {
		return nil, err
	}
	var n, last int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(position), 0) FROM rules WHERE user_id = ?`, userID).Scan(&n, &last); err != nil {
		return nil, err
	}
	if n >= MaxRules {
		return nil, invalid("you can have up to %d rules", MaxRules)
	}
	r.ID, r.CreatedAt = uuid.NewString(), time.Now().UTC()
	conds, _ := json.Marshal(r.Conditions)
	acts, _ := json.Marshal(r.Actions)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO rules (id, user_id, name, position, enabled, match_all, conditions, actions, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, userID, r.Name, last+1, r.Enabled, r.MatchAll, string(conds), string(acts), r.CreatedAt); err != nil {
		return nil, fmt.Errorf("failed to save rule: %w", err)
	}
	return &r, nil
}

// Update replaces one of the account's rules, keeping its place
func (s *RuleStore) Update(ctx context.Context, userID, id string, in RuleInput) (*Rule, error) {
	old, err := s.get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	r, err := s.clean(ctx, userID, in)
	if err != nil {
		return nil, err
	}
	r.ID, r.CreatedAt = old.ID, old.CreatedAt
	conds, _ := json.Marshal(r.Conditions)
	acts, _ := json.Marshal(r.Actions)
	if _, err := s.db.ExecContext(ctx,
		`UPDATE rules SET name = ?, enabled = ?, match_all = ?, conditions = ?, actions = ? WHERE id = ? AND user_id = ?`,
		r.Name, r.Enabled, r.MatchAll, string(conds), string(acts), id, userID); err != nil {
		return nil, fmt.Errorf("failed to save rule: %w", err)
	}
	return &r, nil
}

// Delete removes one of the account's rules
func (s *RuleStore) Delete(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rules WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRuleNotFound
	}
	return nil
}

// Reorder sets the order rules are tried in; ids must be exactly the
// account's rules
func (s *RuleStore) Reorder(ctx context.Context, userID string, ids []string) error {
	current, err := s.List(ctx, userID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, r := range current {
		have[r.ID] = true
	}
	if len(ids) != len(current) {
		return invalid("list every rule once")
	}
	for _, id := range ids {
		if !have[id] {
			return invalid("list every rule once")
		}
		delete(have, id)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE rules SET position = ? WHERE id = ? AND user_id = ?`, i+1, id, userID); err != nil {
			return fmt.Errorf("failed to reorder rules: %w", err)
		}
	}
	return tx.Commit()
}

// DeleteByUser removes all of an account's rules, for an account going away
func (s *RuleStore) DeleteByUser(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM rules WHERE user_id = ?`, userID)
	return err
}

// activeAdmins lists the active admin accounts, oldest first: whose rules
// apply to mail no one holds
func (s *RuleStore) activeAdmins(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM users WHERE role = 'admin' AND status = 'active' ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Match runs the account's enabled rules over m, in order
func (s *RuleStore) Match(ctx context.Context, userID string, m Message) (Outcome, error) {
	var out Outcome
	rules, err := s.List(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, r := range rules {
		if !r.Enabled || !r.Matches(m) {
			continue
		}
		a := r.Actions
		if out.Folder == "" {
			out.Folder = a.Folder
		}
		out.Read = out.Read || a.Read
		out.Favorite = out.Favorite || a.Favorite
		if a.TagID != "" {
			out.TagIDs = append(out.TagIDs, a.TagID)
		}
		if a.Stop {
			break
		}
	}
	return out, nil
}

// NeedsBody reports whether any of the rule's conditions tests the body, so
// a caller knows to read the message's text first
func (r Rule) NeedsBody() bool {
	for _, c := range r.Conditions {
		if c.Field == FieldBody {
			return true
		}
	}
	return false
}

// Matches reports whether m meets the rule's conditions
func (r Rule) Matches(m Message) bool {
	if len(r.Conditions) == 0 {
		return false
	}
	for _, c := range r.Conditions {
		ok := c.matches(m)
		if r.MatchAll && !ok {
			return false
		}
		if !r.MatchAll && ok {
			return true
		}
	}
	return r.MatchAll
}

func (c Condition) matches(m Message) bool {
	v := strings.ToLower(strings.TrimSpace(c.Value))
	var values []target
	switch c.Field {
	case FieldFrom:
		values = []target{addressTarget(m.From)}
	case FieldTo:
		for _, to := range m.To {
			values = append(values, addressTarget(to))
		}
	case FieldSubject:
		s := strings.ToLower(strings.TrimSpace(m.Subject))
		values = []target{{text: s, exact: s}}
	case FieldBody:
		s := strings.ToLower(m.Body)
		values = []target{{text: s, exact: s}}
	}
	if c.Op == OpNotContains {
		for _, t := range values {
			if strings.Contains(t.text, v) {
				return false
			}
		}
		return true
	}
	for _, t := range values {
		switch c.Op {
		case OpContains:
			if strings.Contains(t.text, v) {
				return true
			}
		case OpIs:
			if t.exact == v {
				return true
			}
		case OpEndsWith:
			if strings.HasSuffix(t.exact, v) {
				return true
			}
		}
	}
	return false
}

// target is a value a condition tests: text for contains (all of
// "Name <address>"), exact for is and ends with (the bare address)
type target struct {
	text, exact string
}

func addressTarget(s string) target {
	t := target{text: strings.ToLower(strings.TrimSpace(s))}
	t.exact = t.text
	if a, err := mail.ParseAddress(s); err == nil {
		t.exact = strings.ToLower(a.Address)
		if a.Name != "" && !strings.Contains(t.text, strings.ToLower(a.Name)) {
			t.text += " " + strings.ToLower(a.Name) // a decoded name, when the header was encoded
		}
	}
	return t
}
