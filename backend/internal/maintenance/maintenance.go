// Package maintenance keeps a server tidy on its own: a daily snapshot of
// the database next to it, and retention, which empties the trash and the
// spam folder of mail older than an admin's setting. It also writes the
// full backup an admin downloads: a fresh database snapshot and every .eml
// file, as one .tar.gz.
//
// The .eml files are the source of truth (the database can be rebuilt from
// them), so a snapshot of mail.db alone is a safety net against a bad
// upgrade or a mistake, not a backup of the mail: that is the download, or
// copying the mailstore elsewhere.
package maintenance

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/mailstore"
	"github.com/hdmavani/MailService/internal/settings"
	"github.com/hdmavani/MailService/pkg/logger"
)

// Settings keys for retention, in days; "0" keeps mail for good
const (
	keyTrashDays = "retention.trash_days"
	keySpamDays  = "retention.spam_days"
)

// Defaults: the trash and spam keep 30 days, like most mail services
const (
	DefaultTrashDays = 30
	DefaultSpamDays  = 30
	MaxRetentionDays = 3650
	DefaultKeep      = 7
)

// How often the service looks for work, and how old the newest snapshot
// may get before a new one is taken
const (
	checkEvery = time.Hour
	// An upload still in the mailstore's staging folder after this long was
	// cut off by a crash: no request or import runs anywhere near that long
	incomingMaxAge = 24 * time.Hour
	snapshotEvery  = 24 * time.Hour
	firstCheckWait = time.Minute
)

// snapshotName is how snapshots are named; nothing else in the folder is
// listed, served or pruned
var snapshotName = regexp.MustCompile(`^mail-\d{8}-\d{6}\.db$`)

var (
	ErrNoSnapshots = errors.New("database snapshots are turned off")
	ErrNotFound    = errors.New("no such snapshot")
	ErrBadDays     = fmt.Errorf("days must be 0 (keep for good) to %d", MaxRetentionDays)
)

// Retention is how long the trash and the spam folder keep mail, in days;
// 0 keeps it for good
type Retention struct {
	TrashDays int `json:"trash_days"`
	SpamDays  int `json:"spam_days"`
}

// Snapshot is one database snapshot on disk
type Snapshot struct {
	Name      string    `json:"name"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// Status is what the dashboard shows about the jobs
type Status struct {
	SnapshotDir  string     `json:"snapshot_dir"` // "" when snapshots are off
	Keep         int        `json:"keep"`
	LastError    string     `json:"last_error,omitempty"`
	LastPurgeAt  *time.Time `json:"last_purge_at,omitempty"`
	LastPurged   int        `json:"last_purged"`
	Snapshots    []Snapshot `json:"snapshots"`
	Retention    Retention  `json:"retention"`
	MailstoreDir string     `json:"mailstore_dir"`
}

// Service runs the jobs
type Service struct {
	db        *db.DB
	emails    *email.Repository
	settings  *settings.Repository
	store     *mailstore.Store
	storeRoot string
	dir       string // snapshots; "" for none
	keep      int
	log       *logger.Logger

	mu          sync.Mutex // one snapshot or purge at a time
	lastErr     string
	lastPurgeAt time.Time
	lastPurged  int
}

// New returns the service. dir is where snapshots go ("" turns them off)
// and keep how many are kept.
func New(database *db.DB, emails *email.Repository, settingsRepo *settings.Repository, store *mailstore.Store,
	storeRoot, dir string, keep int, log *logger.Logger) *Service {
	if keep <= 0 {
		keep = DefaultKeep
	}
	return &Service{db: database, emails: emails, settings: settingsRepo, store: store,
		storeRoot: storeRoot, dir: dir, keep: keep, log: log}
}

// SnapshotDirFor returns the default snapshot folder for a SQLite DSN:
// "backups" next to the database file. "" when the DSN names no file.
func SnapshotDirFor(dsn string) string {
	path := strings.TrimPrefix(dsn, "file:")
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if path == "" || path == ":memory:" {
		return ""
	}
	return filepath.Join(filepath.Dir(path), "backups")
}

// Run does the jobs until ctx ends: retention every hour, and a snapshot
// whenever the newest one is a day old
func (s *Service) Run(ctx context.Context) {
	timer := time.NewTimer(firstCheckWait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if _, err := s.Purge(ctx, time.Now()); err != nil {
			s.log.ErrorContext(ctx, "retention: failed", "error", err)
		}
		if s.store == nil {
			// nothing to sweep
		} else if n, err := s.store.SweepIncoming(incomingMaxAge, time.Now()); err != nil {
			s.log.ErrorContext(ctx, "mailstore: failed to sweep unfinished uploads", "error", err)
		} else if n > 0 {
			s.log.InfoContext(ctx, "mailstore: removed unfinished uploads", "count", n)
		}
		if s.dir != "" && s.snapshotDue() {
			if snap, err := s.SnapshotNow(ctx); err != nil {
				s.log.ErrorContext(ctx, "backup: database snapshot failed", "error", err)
			} else {
				s.log.InfoContext(ctx, "backup: database snapshot taken", "name", snap.Name, "bytes", snap.SizeBytes)
			}
		}
		timer.Reset(checkEvery)
	}
}

func (s *Service) snapshotDue() bool {
	list, err := s.Snapshots()
	if err != nil || len(list) == 0 {
		return true
	}
	return time.Since(list[0].CreatedAt) >= snapshotEvery
}

// SnapshotNow writes a consistent copy of the database into the snapshot
// folder (VACUUM INTO, safe while maild runs) and removes the oldest past
// keep
func (s *Service) SnapshotNow(ctx context.Context) (*Snapshot, error) {
	if s.dir == "" {
		return nil, ErrNoSnapshots
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	snap, err := s.snapshot(ctx)
	if err != nil {
		s.lastErr = err.Error()
		return nil, err
	}
	s.lastErr = ""
	s.prune()
	return snap, nil
}

func (s *Service) snapshot(ctx context.Context) (*Snapshot, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("can't create %s: %w", s.dir, err)
	}
	now := time.Now().UTC()
	name := "mail-" + now.Format("20060102-150405") + ".db"
	path := filepath.Join(s.dir, name)
	if err := s.vacuumInto(ctx, path); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return &Snapshot{Name: name, SizeBytes: info.Size(), CreatedAt: now}, nil
}

// vacuumInto writes the database to path, readable by maild's user only
func (s *Service) vacuumInto(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", filepath.Base(path))
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		os.Remove(path)
		return fmt.Errorf("database snapshot failed: %w", err)
	}
	return os.Chmod(path, 0o600)
}

// prune removes the oldest snapshots past keep
func (s *Service) prune() {
	list, err := s.Snapshots()
	if err != nil {
		return
	}
	for _, old := range list[min(len(list), s.keep):] {
		if err := os.Remove(filepath.Join(s.dir, old.Name)); err != nil {
			s.log.Error("backup: failed to remove an old snapshot", "name", old.Name, "error", err)
		}
	}
}

// Snapshots lists the snapshots, newest first
func (s *Service) Snapshots() ([]Snapshot, error) {
	if s.dir == "" {
		return []Snapshot{}, nil
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Snapshot{}, nil
	}
	if err != nil {
		return nil, err
	}
	list := []Snapshot{}
	for _, e := range entries {
		if e.IsDir() || !snapshotName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		created, err := time.Parse("20060102-150405", strings.TrimSuffix(strings.TrimPrefix(e.Name(), "mail-"), ".db"))
		if err != nil {
			continue
		}
		list = append(list, Snapshot{Name: e.Name(), SizeBytes: info.Size(), CreatedAt: created})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name > list[j].Name })
	return list, nil
}

// OpenSnapshot opens a snapshot by name for download
func (s *Service) OpenSnapshot(name string) (*os.File, os.FileInfo, error) {
	if s.dir == "" {
		return nil, nil, ErrNoSnapshots
	}
	if !snapshotName.MatchString(name) {
		return nil, nil, ErrNotFound
	}
	f, err := os.Open(filepath.Join(s.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// Retention returns the retention settings, defaults filled in
func (s *Service) Retention(ctx context.Context) (Retention, error) {
	r := Retention{TrashDays: DefaultTrashDays, SpamDays: DefaultSpamDays}
	for key, into := range map[string]*int{keyTrashDays: &r.TrashDays, keySpamDays: &r.SpamDays} {
		v, err := s.settings.Get(ctx, key)
		if err != nil {
			return r, err
		}
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			*into = n
		}
	}
	return r, nil
}

// SetRetention saves the retention settings
func (s *Service) SetRetention(ctx context.Context, r Retention) error {
	if r.TrashDays < 0 || r.TrashDays > MaxRetentionDays || r.SpamDays < 0 || r.SpamDays > MaxRetentionDays {
		return ErrBadDays
	}
	if err := s.settings.Set(ctx, keyTrashDays, strconv.Itoa(r.TrashDays)); err != nil {
		return err
	}
	return s.settings.Set(ctx, keySpamDays, strconv.Itoa(r.SpamDays))
}

// Purge removes for good the mail retention says has been kept long
// enough, metadata first and then the file (a file left behind is harmless;
// a record without its file is not). It returns how many went.
func (s *Service) Purge(ctx context.Context, now time.Time) (int, error) {
	r, err := s.Retention(ctx)
	if err != nil {
		return 0, err
	}
	var trashBefore, spamBefore time.Time
	if r.TrashDays > 0 {
		trashBefore = now.Add(-time.Duration(r.TrashDays) * 24 * time.Hour)
	}
	if r.SpamDays > 0 {
		spamBefore = now.Add(-time.Duration(r.SpamDays) * 24 * time.Hour)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	purged := 0
	for {
		batch, err := s.emails.Expired(ctx, trashBefore, spamBefore, 200)
		if err != nil {
			return purged, err
		}
		if len(batch) == 0 {
			break
		}
		for _, m := range batch {
			if err := s.emails.Delete(ctx, m.ID); err != nil {
				return purged, err
			}
			if err := s.store.Delete(m.FilePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				s.log.ErrorContext(ctx, "retention: failed to remove a file", "id", m.ID, "error", err)
			}
			purged++
		}
	}
	s.lastPurgeAt, s.lastPurged = now, purged
	if purged > 0 {
		s.log.InfoContext(ctx, "retention: removed old mail from the trash and spam", "count", purged)
	}
	return purged, nil
}

// Status reports the snapshots, retention and the last runs
func (s *Service) Status(ctx context.Context) (*Status, error) {
	list, err := s.Snapshots()
	if err != nil {
		return nil, err
	}
	r, err := s.Retention(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &Status{SnapshotDir: s.dir, Keep: s.keep, LastError: s.lastErr, LastPurged: s.lastPurged,
		Snapshots: list, Retention: r, MailstoreDir: s.storeRoot}
	if !s.lastPurgeAt.IsZero() {
		t := s.lastPurgeAt
		st.LastPurgeAt = &t
	}
	return st, nil
}

// WriteArchive writes a full backup to w as .tar.gz: mail.db (a fresh
// snapshot) and mailstore/ with every stored message. Files are streamed one
// at a time; nothing is held in memory. The config (with its keys) is not
// included.
func (s *Service) WriteArchive(ctx context.Context, w io.Writer) error {
	tmp, err := os.MkdirTemp("", "maild-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dbCopy := filepath.Join(tmp, "mail.db")
	if err := s.vacuumInto(ctx, dbCopy); err != nil {
		return err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := addFile(tw, dbCopy, "mail.db"); err != nil {
		return err
	}
	root := filepath.Clean(s.storeRoot)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// Uploads still being checked are not mail yet
		if d.IsDir() && (rel == ".incoming" || strings.HasPrefix(d.Name(), ".")) && rel != "." {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return addFile(tw, path, filepath.ToSlash(filepath.Join("mailstore", rel)))
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func addFile(tw *tar.Writer, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // removed while the backup ran
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr := &tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime(), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, info.Size())
	return err
}
