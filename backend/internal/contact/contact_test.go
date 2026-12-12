package contact

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		name, email, note             string
		wantName, wantEmail, wantNote string
		wantErr                       error
	}{
		{name: "  Priya   Raman ", email: " Priya@Northwind.Example ", note: " Accountant ",
			wantName: "Priya Raman", wantEmail: "priya@northwind.example", wantNote: "Accountant"},
		// An address alone is a contact
		{email: "dev@studio.example", wantEmail: "dev@studio.example"},
		// Pasted with its name: the name is used when none was typed
		{email: `"Shah, Dev" <Dev@Studio.example>`, wantName: "Shah, Dev", wantEmail: "dev@studio.example"},
		{name: "Dev", email: "Someone Else <dev@studio.example>", wantName: "Dev", wantEmail: "dev@studio.example"},
		{name: "Jörg Müller", email: "joerg@example.de", wantName: "Jörg Müller", wantEmail: "joerg@example.de"},
		{name: "A", email: "a@example.com", note: "line one\r\nline two", wantName: "A", wantEmail: "a@example.com", wantNote: "line one\nline two"},

		{name: "A", email: "", wantErr: ErrInvalidEmail},
		{name: "A", email: "not an address", wantErr: ErrInvalidEmail},
		{name: "A", email: "a@example.com, b@example.com", wantErr: ErrInvalidEmail},
		{name: "A", email: strings.Repeat("a", 250) + "@example.com", wantErr: ErrInvalidEmail},
		{name: strings.Repeat("n", MaxNameLength+1), email: "a@example.com", wantErr: ErrInvalidName},
		// A name goes into a To header, so nothing unprintable
		{name: "Eve\x00", email: "a@example.com", wantErr: ErrInvalidName},
		{name: "A", email: "a@example.com", note: strings.Repeat("x", MaxNoteLength+1), wantErr: ErrInvalidNote},
		{name: "A", email: "a@example.com", note: "bell\x07", wantErr: ErrInvalidNote},
	}
	for _, c := range cases {
		name, email, note, err := Normalize(c.name, c.email, c.note)
		if !errors.Is(err, c.wantErr) {
			t.Errorf("Normalize(%q, %q): err = %v, want %v", c.name, c.email, err, c.wantErr)
			continue
		}
		if name != c.wantName || email != c.wantEmail || note != c.wantNote {
			t.Errorf("Normalize(%q, %q, %q) = %q, %q, %q", c.name, c.email, c.note, name, email, note)
		}
	}
}

func TestMatches(t *testing.T) {
	c := Contact{Name: "Priya Raman", Email: "priya@northwind.example", Note: "Our accountant"}
	for query, want := range map[string]bool{
		"":           true,
		"  ":         true,
		"priya":      true,
		"RAMAN":      true,
		"northwind":  true,
		"Accountant": true,
		"lawyer":     false,
	} {
		if got := c.Matches(query); got != want {
			t.Errorf("Matches(%q) = %v, want %v", query, got, want)
		}
	}
}
