package mailstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Store handles persistent storage of raw email files
type Store struct {
	rootPath string
}

// New creates a new mailstore instance
func New(rootPath string) *Store {
	return &Store{rootPath: rootPath}
}

// StoreResult contains the result of storing an email
type StoreResult struct {
	ID       string // UUID
	FilePath string // Relative path to .eml file
	Size     int64  // Size in bytes
}

// ErrInvalidPath is returned for a domain or mailbox that can't be used as a directory name
var ErrInvalidPath = errors.New("domain and mailbox must be plain directory names")

// safeComponent reports whether s can be joined into a path without escaping the store root.
func safeComponent(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00")
}

// incomingDir holds messages while they are written, under the store root
// so the final rename stays on one filesystem. Nothing in it is mail.
const incomingDir = ".incoming"

// Store saves an email stream to disk with deterministic path
// Path format: {domain}/{mailbox}/YYYY/MM/{uuid}.eml
func (s *Store) Store(ctx context.Context, domain, mailbox string, emailStream io.Reader) (*StoreResult, error) {
	return s.StoreVerified(ctx, domain, mailbox, emailStream, nil)
}

// StoreVerified streams an email to disk like Store, but calls verify once
// the whole stream has been written and keeps the message only if it returns
// nil; its error is then returned as is. Until then the message sits in a
// private staging folder, so a request that fails verification leaves
// nothing behind, not even its mailbox folder.
func (s *Store) StoreVerified(ctx context.Context, domain, mailbox string, emailStream io.Reader, verify func() error) (*StoreResult, error) {
	if !safeComponent(domain) || !safeComponent(mailbox) {
		return nil, ErrInvalidPath
	}

	// Generate UUID for this email
	emailID := uuid.New().String()

	// Build deterministic path
	now := time.Now()
	year := now.Format("2006")
	month := now.Format("01")

	// Relative path (for database storage)
	relativePath := filepath.Join(domain, mailbox, year, month, emailID+".eml")

	// Absolute path (for file operations)
	absolutePath := filepath.Join(s.rootPath, relativePath)

	// Belt and braces: whatever the inputs, the file must land inside the root
	if rel, err := filepath.Rel(s.rootPath, absolutePath); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, ErrInvalidPath
	}

	staging := filepath.Join(s.rootPath, incomingDir)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create directory %s: %w", staging, err)
	}
	tempFile, err := os.CreateTemp(staging, emailID+"-*.eml")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()

	// Cleanup temp file on error
	defer func() {
		if tempFile != nil {
			tempFile.Close()
			os.Remove(tempPath)
		}
	}()

	// Stream email to temp file; stop early if the request is abandoned
	bytesWritten, err := io.Copy(tempFile, contextReader{ctx, emailStream})
	if err != nil {
		return nil, fmt.Errorf("failed to write email to disk: %w", err)
	}

	if verify != nil {
		if err := verify(); err != nil {
			return nil, err
		}
	}

	// Sync to ensure data is written to disk
	if err := tempFile.Sync(); err != nil {
		return nil, fmt.Errorf("failed to sync file: %w", err)
	}

	// Close temp file before rename
	if err := tempFile.Close(); err != nil {
		return nil, fmt.Errorf("failed to close temp file: %w", err)
	}

	// Only now does the mailbox get a folder
	dir := filepath.Dir(absolutePath)
	existing := existingAncestor(dir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory %s: %w", dir, err)
	}
	// Atomic rename to final location
	if err := os.Rename(tempPath, absolutePath); err != nil {
		return nil, fmt.Errorf("failed to rename temp file: %w", err)
	}
	tempFile = nil // Prevent deferred cleanup

	// The file's data is on disk, but its name lives in the folder: sync the
	// folder, and every folder just created up to one that already existed,
	// so a power cut after we answer can't take the message's name with it
	if err := syncDirs(dir, existing); err != nil {
		return nil, fmt.Errorf("failed to sync directory: %w", err)
	}

	return &StoreResult{
		ID:       emailID,
		FilePath: relativePath,
		Size:     bytesWritten,
	}, nil
}

// existingAncestor returns dir, or its nearest parent that already exists
func existingAncestor(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// syncDirs fsyncs dir and each of its parents up to and including stop
func syncDirs(dir, stop string) error {
	for {
		if err := syncDir(dir); err != nil {
			return err
		}
		if dir == stop {
			return nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// SweepIncoming removes uploads left in the staging folder by a crash or a
// kill mid-write that are older than maxAge, and returns how many it removed.
// Nothing in that folder is mail yet: a message is moved out the moment it
// is verified and synced.
func (s *Store) SweepIncoming(maxAge time.Duration, now time.Time) (int, error) {
	staging := filepath.Join(s.rootPath, incomingDir)
	entries, err := os.ReadDir(staging)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed meanwhile
		}
		if now.Sub(info.ModTime()) < maxAge {
			continue
		}
		if err := os.Remove(filepath.Join(staging, e.Name())); err == nil {
			removed++
		} else if !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
	}
	return removed, nil
}

// contextReader stops reading once ctx is done, so a client that goes away
// mid-upload doesn't keep a write going
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Get retrieves the absolute path for an email file
func (s *Store) Get(relativePath string) string {
	return filepath.Join(s.rootPath, relativePath)
}

// Exists checks if an email file exists
func (s *Store) Exists(relativePath string) bool {
	absolutePath := s.Get(relativePath)
	_, err := os.Stat(absolutePath)
	return err == nil
}

// Delete removes an email file from disk (use carefully!)
func (s *Store) Delete(relativePath string) error {
	absolutePath := s.Get(relativePath)
	return os.Remove(absolutePath)
}

// Open opens an email file for reading
func (s *Store) Open(relativePath string) (*os.File, error) {
	absolutePath := s.Get(relativePath)
	return os.Open(absolutePath)
}
