// Package search keeps the full-text index of stored mail. The index is
// filled from the .eml files in the background, so storing a message never
// waits on it or fails because of it, and it rebuilds itself when empty.
package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/hdmavani/MailService/internal/parser"
)

// MaxBodyChars is how much of a message's text is indexed
const MaxBodyChars = 100_000

// Indexer adds stored messages to email_fts
type Indexer struct {
	db   *sql.DB
	open func(filePath string) (io.ReadCloser, error)
	log  *slog.Logger
}

// NewIndexer reads messages with open, given their stored file_path
func NewIndexer(db *sql.DB, open func(filePath string) (io.ReadCloser, error), log *slog.Logger) *Indexer {
	return &Indexer{db: db, open: open, log: log}
}

// Run indexes new mail until ctx ends: a batch at a time while there is a
// backlog, otherwise every few seconds
func (x *Indexer) Run(ctx context.Context) {
	const batch = 200
	for {
		n, err := x.IndexPending(ctx, batch)
		if err != nil && ctx.Err() == nil {
			x.log.Error("failed to index mail for search", "error", err)
		}
		if n > 0 {
			x.log.Debug("indexed mail for search", "count", n)
		}
		wait := 5 * time.Second
		if n == batch && err == nil {
			wait = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

type pending struct {
	id, subject, sender, recipients, filePath string
}

// IndexPending indexes up to limit messages that aren't in the index yet,
// newest first, and returns how many it indexed. A message whose file can't
// be read is indexed by its headers only, so it isn't tried again and again.
func (x *Indexer) IndexPending(ctx context.Context, limit int) (int, error) {
	rows, err := x.db.QueryContext(ctx, `
		SELECT e.id, e.subject, e.sender, e.recipients, e.file_path FROM emails e
		WHERE NOT EXISTS (SELECT 1 FROM email_index i WHERE i.email_id = e.id)
		ORDER BY e.received_at DESC LIMIT ?`, limit)
	if err != nil {
		return 0, fmt.Errorf("failed to find mail to index: %w", err)
	}
	var todo []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.subject, &p.sender, &p.recipients, &p.filePath); err != nil {
			rows.Close()
			return 0, fmt.Errorf("failed to read mail to index: %w", err)
		}
		todo = append(todo, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("failed to read mail to index: %w", err)
	}

	done := 0
	for _, p := range todo {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		if err := x.index(ctx, p, x.body(p)); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// body is the message's text and attachment names, or "" when its file
// can't be read
func (x *Indexer) body(p pending) string {
	f, err := x.open(p.filePath)
	if err != nil {
		x.log.Warn("indexing a message without its body", "id", p.id, "error", err)
		return ""
	}
	defer f.Close()
	m, err := parser.ReadText(f, MaxBodyChars)
	if err != nil {
		x.log.Warn("indexing a message without its body", "id", p.id, "error", err)
		return ""
	}
	var b strings.Builder
	b.WriteString(m.Text)
	for _, a := range m.Attachments {
		if a.Filename != "" {
			b.WriteString("\n")
			b.WriteString(a.Filename)
		}
	}
	return b.String()
}

func (x *Indexer) index(ctx context.Context, p pending, body string) error {
	var recipients []string
	_ = json.Unmarshal([]byte(p.recipients), &recipients)

	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin: %w", err)
	}
	defer tx.Rollback()

	// Only while the message still exists: one deleted meanwhile is skipped
	var doc int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO email_index (email_id) SELECT id FROM emails WHERE id = ?
		ON CONFLICT (email_id) DO NOTHING RETURNING doc`, p.id).Scan(&doc)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to index %s: %w", p.id, err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO email_fts (rowid, subject, sender, recipients, body) VALUES (?, ?, ?, ?, ?)",
		doc, p.subject, p.sender, strings.Join(recipients, " "), body,
	); err != nil {
		return fmt.Errorf("failed to index %s: %w", p.id, err)
	}
	return tx.Commit()
}

// Match turns what someone typed into an FTS5 query: every word must appear,
// each as the start of a word ("inv" finds "invoice"), in any field. Words
// are quoted, so nothing typed is FTS5 syntax. Returns "" when nothing in it
// can be matched, such as only punctuation.
func Match(typed string) string {
	var terms []string
	for _, word := range strings.Fields(typed) {
		if !strings.ContainsFunc(word, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue
		}
		terms = append(terms, `"`+strings.ReplaceAll(word, `"`, `""`)+`"*`)
		if len(terms) == 16 {
			break
		}
	}
	return strings.Join(terms, " ")
}
