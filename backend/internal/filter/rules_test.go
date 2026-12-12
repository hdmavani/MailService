package filter

import "testing"

func TestRuleMatches(t *testing.T) {
	m := Message{
		From:    "Ana Lima <Ana@Shop.example>",
		To:      []string{"me@team.example", "Team <all@team.example>"},
		Subject: "Your Invoice #42",
	}
	c := func(field, op, value string) Condition { return Condition{Field: field, Op: op, Value: value} }
	for _, tc := range []struct {
		name  string
		all   bool
		conds []Condition
		want  bool
	}{
		{"name in from", true, []Condition{c("from", "contains", "ana lima")}, true},
		{"address in from", true, []Condition{c("from", "contains", "shop.EXAMPLE")}, true},
		{"from is the bare address", true, []Condition{c("from", "is", "ana@shop.example")}, true},
		{"from is not the name", true, []Condition{c("from", "is", "ana lima")}, false},
		{"from ends with domain", true, []Condition{c("from", "ends_with", "@shop.example")}, true},
		{"any recipient", true, []Condition{c("to", "is", "all@team.example")}, true},
		{"no recipient contains", true, []Condition{c("to", "not_contains", "other.example")}, true},
		{"not_contains fails if any recipient has it", true, []Condition{c("to", "not_contains", "all@")}, false},
		{"subject contains, any case", true, []Condition{c("subject", "contains", "INVOICE")}, true},
		{"subject is, trimmed", true, []Condition{c("subject", "is", " your invoice #42 ")}, true},
		{"all: one fails", true, []Condition{c("subject", "contains", "invoice"), c("from", "contains", "bank")}, false},
		{"any: one matches", false, []Condition{c("subject", "contains", "receipt"), c("from", "contains", "shop")}, true},
		{"any: none match", false, []Condition{c("subject", "contains", "receipt"), c("from", "contains", "bank")}, false},
		{"no conditions never match", true, nil, false},
	} {
		r := Rule{MatchAll: tc.all, Conditions: tc.conds}
		if got := r.Matches(m); got != tc.want {
			t.Errorf("%s: Matches = %v, want %v", tc.name, got, tc.want)
		}
	}
}
