// Package update shows which MailService release is installed, finds newer
// ones on GitHub and asks the root updater to install them (Settings ->
// Updates).
//
// Releases are signed: the maintainer signs each release's SHA256SUMS with a
// key kept off GitHub (scripts/release.sh) and uploads SHA256SUMS.sig. The
// root updater checks that signature against the public keys install.sh
// gave it before anything runs, so a release changed or published by
// someone with access to the GitHub account is refused. maild only offers
// releases that carry a signature; checking it is the updater's job.
//
// maild runs as an unprivileged, sandboxed user and never replaces itself.
// install.sh sets up a root updater instead: /usr/local/sbin/mailservice-update
// and a systemd path unit that starts it when maild writes a request file
// holding nothing but a version number. The updater checks that number,
// downloads that release, checks the signature of its SHA256SUMS and the
// files against it, backs
// up the database and config, switches to it, restarts maild and puts the old
// version back if the new one doesn't answer /health. It writes what happened
// to its state folder (root-owned, readable by maild), which this package
// reads back.
package update

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultStateDir is where install.sh puts the updater's state
const DefaultStateDir = "/var/lib/mailservice-update"

// Settings keys
const (
	settingAuto = "update.auto"
)

const (
	// checkEvery is how often maild looks for a new release
	checkEvery = 6 * time.Hour
	// autoAfter is how long a release must have been out before automatic
	// updates install it, so a broken release can be pulled first
	autoAfter = 24 * time.Hour
	// pickupTimeout is how long a request may wait before the dashboard says
	// the updater isn't picking it up
	pickupTimeout = 2 * time.Minute
	// runTimeout is how long an install may say it is running before it is
	// reported as interrupted (the updater itself gives up after 15 minutes)
	runTimeout = 30 * time.Minute
	// maxNotes caps the release notes passed to the dashboard
	maxNotes = 20 << 10
	// maxLog caps the updater output passed to the dashboard
	maxLog = 8 << 10
)

// Errors the handlers turn into answers
var (
	ErrUnsupported = errors.New("updates from the dashboard aren't available on this server")
	ErrNotNewer    = errors.New("that release isn't newer than the installed version")
	ErrUnknown     = errors.New("that isn't the latest release; check for updates first")
	ErrBusy        = errors.New("an update is already under way")
	ErrNoBuild     = errors.New("that release can't be installed here: it has no build for this server or isn't signed")
)

var (
	versionRe = regexp.MustCompile(`^v(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)
	repoRe    = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// Settings is where the automatic update choice is kept
type Settings interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

// Logger is the part of slog the service uses
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}

// Release is a published MailService release
type Release struct {
	Version     string    `json:"version"`
	Name        string    `json:"name"`
	Notes       string    `json:"notes"` // the release's description, plain text (Markdown)
	URL         string    `json:"url"`   // its page on GitHub
	PublishedAt time.Time `json:"published_at"`
	// Installable is false when the release lacks this server's build, its
	// SHA256SUMS, their signature or its installer; Problem says which
	Installable bool   `json:"installable"`
	Problem     string `json:"problem,omitempty"`
}

// Job is the updater's last install, as it reported it
type Job struct {
	State      string     `json:"state"` // requested, running, succeeded, failed
	From       string     `json:"from,omitempty"`
	To         string     `json:"to,omitempty"`
	Message    string     `json:"message,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Log        string     `json:"log,omitempty"` // the end of the updater's output, for failures
}

// Status is everything the Updates page shows
type Status struct {
	Current string `json:"current"`
	// Supported says this server can update from the dashboard; Reason
	// says why not when it can't
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
	// CanCheck says the server may look for releases even when it can't
	// install them (no updater yet)
	CanCheck        bool       `json:"can_check"`
	Auto            bool       `json:"auto"`
	Latest          *Release   `json:"latest,omitempty"`
	CheckedAt       *time.Time `json:"checked_at,omitempty"`
	CheckError      string     `json:"check_error,omitempty"`
	UpdateAvailable bool       `json:"update_available"`
	Job             *Job       `json:"job,omitempty"`
}

// Service checks for releases and hands installs to the root updater
type Service struct {
	current  string
	stateDir string
	disabled bool
	settings Settings
	log      Logger

	// apiBase is GitHub's API; tests point it elsewhere
	apiBase string
	client  *http.Client
	arch    string
	now     func() time.Time

	mu        sync.Mutex
	latest    *Release
	checkedAt time.Time
	checkErr  string
}

// New makes the service for the running version. stateDir is the updater's
// state folder ("" for DefaultStateDir); disabled turns checks and installs
// off and keeps only the version.
func New(current, stateDir string, disabled bool, settings Settings, log Logger) *Service {
	if stateDir == "" {
		stateDir = DefaultStateDir
	}
	return &Service{
		current:  current,
		stateDir: stateDir,
		disabled: disabled,
		settings: settings,
		log:      log,
		apiBase:  "https://api.github.com",
		client:   &http.Client{Timeout: 20 * time.Second},
		arch:     runtime.GOARCH,
		now:      time.Now,
	}
}

// Version is the running maild's version
func (s *Service) Version() string { return s.current }

// updaterConf is what install.sh wrote about the updater
type updaterConf struct {
	repo    string // owner/name on GitHub
	request string // the file maild writes a version into
}

// conf reads the updater's settings. A missing file means this server
// wasn't installed with an install.sh that sets up dashboard updates.
func (s *Service) conf() (updaterConf, error) {
	f, err := os.Open(filepath.Join(s.stateDir, "updater.conf"))
	if err != nil {
		return updaterConf{}, err
	}
	defer f.Close()
	var c updaterConf
	sc := bufio.NewScanner(io.LimitReader(f, 4096))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		switch k {
		case "repo":
			c.repo = v
		case "request":
			c.request = v
		}
	}
	if !repoRe.MatchString(c.repo) || !filepath.IsAbs(c.request) {
		return updaterConf{}, fmt.Errorf("%s/updater.conf is incomplete", s.stateDir)
	}
	return c, nil
}

// support says whether this server can update from the dashboard, and why not
func (s *Service) support() (updaterConf, string) {
	if s.disabled {
		return updaterConf{}, "Updates from the dashboard are turned off in maild's config (update.disabled)."
	}
	if _, ok := parseVersion(s.current); !ok {
		return updaterConf{}, fmt.Sprintf("This maild was built from source (version %q), not installed from a release. Update it the way it was built.", s.current)
	}
	c, err := s.conf()
	if err != nil {
		return updaterConf{}, "The updater isn't set up on this server yet. Run sudo mailservice-update once over SSH (it needs a release with dashboard updates, v1.2.0 or later, to be out); after that, updates can be installed from here."
	}
	return c, ""
}

// Status reports the version, the last check and the updater's last job
func (s *Service) Status(ctx context.Context) Status {
	st := Status{Current: s.current}
	c, reason := s.support()
	st.Supported = reason == ""
	st.Reason = reason
	_, parsed := parseVersion(s.current)
	st.CanCheck = parsed && !s.disabled
	st.Auto = s.auto(ctx)

	s.mu.Lock()
	if s.latest != nil {
		r := *s.latest
		st.Latest = &r
	}
	if !s.checkedAt.IsZero() {
		t := s.checkedAt
		st.CheckedAt = &t
	}
	st.CheckError = s.checkErr
	s.mu.Unlock()

	if st.Latest != nil {
		st.UpdateAvailable = newer(st.Latest.Version, s.current)
	}
	if st.Supported {
		st.Job = s.job(c)
	}
	return st
}

func (s *Service) auto(ctx context.Context) bool {
	if s.settings == nil {
		return false
	}
	v, err := s.settings.Get(ctx, settingAuto)
	return err == nil && v == "1"
}

// SetAuto turns automatic updates on or off
func (s *Service) SetAuto(ctx context.Context, on bool) error {
	if _, reason := s.support(); reason != "" && on {
		return ErrUnsupported
	}
	v := "0"
	if on {
		v = "1"
	}
	return s.settings.Set(ctx, settingAuto, v)
}

// githubRelease is the part of GitHub's release answer used here
type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

// DefaultRepo is where releases come from when the updater names none
const DefaultRepo = "hdmavani/MailService"

// Check asks GitHub for the latest release (drafts and pre-releases are
// never offered) and remembers the answer. A server without the updater can
// still check; it just can't install from here.
func (s *Service) Check(ctx context.Context) (Status, error) {
	if _, ok := parseVersion(s.current); s.disabled || !ok {
		return s.Status(ctx), ErrUnsupported
	}
	repo := DefaultRepo
	if c, err := s.conf(); err == nil {
		repo = c.repo
	}
	rel, err := s.fetchLatest(ctx, repo)
	s.mu.Lock()
	s.checkedAt = s.now()
	if err != nil {
		s.checkErr = err.Error()
	} else {
		s.checkErr = ""
		s.latest = rel
	}
	s.mu.Unlock()
	return s.Status(ctx), err
}

func (s *Service) fetchLatest(ctx context.Context, repo string) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiBase+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MailService-maild")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, errors.New("couldn't reach GitHub to look for releases; check that this server can open https://api.github.com")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("GitHub lists no releases for %s", repo)
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("GitHub is limiting requests from this server; try again in an hour")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered %d when asked for the latest release", resp.StatusCode)
	}
	var gr githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&gr); err != nil {
		return nil, errors.New("GitHub's answer about the latest release couldn't be read")
	}
	if gr.Draft || gr.Prerelease {
		return nil, errors.New("GitHub's latest release is a draft or pre-release")
	}
	if _, ok := parseVersion(gr.TagName); !ok {
		return nil, fmt.Errorf("the latest release's tag %q isn't a version number", gr.TagName)
	}
	notes := gr.Body
	if len(notes) > maxNotes {
		notes = notes[:maxNotes] + "\n…"
	}
	rel := &Release{
		Version:     gr.TagName,
		Name:        gr.Name,
		Notes:       notes,
		PublishedAt: gr.PublishedAt,
		Installable: true,
	}
	if strings.HasPrefix(gr.HTMLURL, "https://github.com/") {
		rel.URL = gr.HTMLURL
	}
	have := map[string]bool{}
	for _, a := range gr.Assets {
		have[a.Name] = true
	}
	build := fmt.Sprintf("mailservice-%s-linux-%s.tar.gz", gr.TagName, s.arch)
	for _, need := range []string{build, "SHA256SUMS", "install.sh"} {
		if !have[need] {
			rel.Installable = false
			rel.Problem = fmt.Sprintf("This release has no %s, so it can't be installed and verified here.", need)
			break
		}
	}
	if rel.Installable && !have["SHA256SUMS.sig"] {
		rel.Installable = false
		rel.Problem = "This release isn't signed with the MailService release key (it has no SHA256SUMS.sig), so it won't be installed."
	}
	return rel, nil
}

// Install asks the updater to install version, which must be the latest
// release found by the last check and newer than the running one
func (s *Service) Install(ctx context.Context, version string) (Status, error) {
	c, reason := s.support()
	if reason != "" {
		return s.Status(ctx), ErrUnsupported
	}
	s.mu.Lock()
	latest := s.latest
	s.mu.Unlock()
	if latest == nil || latest.Version != version {
		return s.Status(ctx), ErrUnknown
	}
	if !latest.Installable {
		return s.Status(ctx), ErrNoBuild
	}
	if !newer(version, s.current) {
		return s.Status(ctx), ErrNotNewer
	}
	if j := s.job(c); j != nil && (j.State == "requested" || j.State == "running") {
		return s.Status(ctx), ErrBusy
	}
	if err := writeRequest(c.request, version); err != nil {
		return s.Status(ctx), fmt.Errorf("couldn't hand the update to the updater: %w", err)
	}
	return s.Status(ctx), nil
}

// writeRequest writes the version into the request file in one step, so the
// updater never reads half a request
func writeRequest(path, version string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".update-request-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(version + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// job reads what the updater last did. A request still waiting is reported
// as requested; one waiting too long, or an install that never finished,
// as failed with what to look at.
func (s *Service) job(c updaterConf) *Job {
	var j *Job
	if fields, err := readKV(filepath.Join(s.stateDir, "status")); err == nil {
		j = &Job{
			State:   fields["state"],
			From:    fields["from"],
			To:      fields["to"],
			Message: fields["message"],
		}
		j.StartedAt = unixTime(fields["started"])
		j.FinishedAt = unixTime(fields["finished"])
		switch j.State {
		case "running", "succeeded", "failed":
		default:
			j = nil
		}
	}

	if info, err := os.Lstat(c.request); err == nil {
		// A request newer than the last job is waiting for the updater
		if j == nil || j.StartedAt == nil || info.ModTime().After(*j.StartedAt) {
			waiting := &Job{State: "requested", From: s.current, Message: "Waiting for the updater to start"}
			if v, err := os.ReadFile(c.request); err == nil {
				waiting.To = strings.TrimSpace(string(v))
			}
			t := info.ModTime()
			waiting.StartedAt = &t
			if s.now().Sub(t) > pickupTimeout {
				waiting.State = "failed"
				waiting.Message = "The updater hasn't picked up the request. On the server, check: systemctl status mailservice-update.path"
			}
			return waiting
		}
	}
	if j == nil {
		return nil
	}
	if j.State == "running" && j.StartedAt != nil && s.now().Sub(*j.StartedAt) > runTimeout {
		j.State = "failed"
		j.Message = "The update didn't finish (the server may have restarted during it). On the server, check: journalctl -u mailservice-update"
	}
	if j.State == "failed" {
		j.Log = tail(filepath.Join(s.stateDir, "last.log"), maxLog)
	}
	return j
}

// RunAuto checks for releases now and then and, with automatic updates on,
// installs a newer one once it has been out a day. A release whose install
// failed is not tried again on its own.
func (s *Service) RunAuto(ctx context.Context) {
	if s.disabled {
		return
	}
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.autoOnce(ctx)
		timer.Reset(checkEvery)
	}
}

func (s *Service) autoOnce(ctx context.Context) {
	if _, ok := parseVersion(s.current); !ok {
		return
	}
	st, err := s.Check(ctx)
	if err != nil {
		s.log.Warn("checking for a new release failed", "error", err)
		return
	}
	if !st.UpdateAvailable || st.Latest == nil {
		return
	}
	if !st.Auto || !st.Supported {
		s.log.Info("a new release is available", "current", s.current, "latest", st.Latest.Version)
		return
	}
	c, _ := s.support()
	if !st.Latest.Installable || s.now().Sub(st.Latest.PublishedAt) < autoAfter {
		return
	}
	if j := s.job(c); j != nil && j.To == st.Latest.Version && j.State != "succeeded" {
		return // under way, or it failed: an admin decides
	}
	if _, err := s.Install(ctx, st.Latest.Version); err != nil {
		s.log.Warn("automatic update failed to start", "version", st.Latest.Version, "error", err)
		return
	}
	s.log.Info("automatic update requested", "from", s.current, "to", st.Latest.Version)
}

// parseVersion reads vX.Y.Z
func parseVersion(v string) ([3]int, bool) {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < 3; i++ {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out, true
}

// newer says whether a is a later release than b
func newer(a, b string) bool {
	va, ok := parseVersion(a)
	if !ok {
		return false
	}
	vb, ok := parseVersion(b)
	if !ok {
		return false
	}
	for i := 0; i < 3; i++ {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

func readKV(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(f, 16<<10))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok {
			out[k] = v
		}
	}
	return out, sc.Err()
}

func unixTime(s string) *time.Time {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return nil
	}
	t := time.Unix(n, 0).UTC()
	return &t
}

// tail returns the last n bytes of a file, "" when it can't be read
func tail(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	if info.Size() > n {
		if _, err := f.Seek(info.Size()-n, io.SeekStart); err != nil {
			return ""
		}
	}
	b, _ := io.ReadAll(io.LimitReader(f, n))
	return strings.ToValidUTF8(string(b), "")
}
