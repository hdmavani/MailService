package mailstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreLandsInMailbox(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	res, err := s.Store(context.Background(), "example.com", "bob@example.com", strings.NewReader("Subject: hi\r\n\r\nbody\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(s.Get(res.FilePath))
	if err != nil || !strings.Contains(string(b), "body") {
		t.Fatalf("stored file: %q, %v", b, err)
	}
	left, _ := os.ReadDir(filepath.Join(root, incomingDir))
	if len(left) != 0 {
		t.Errorf("staging folder holds %d files after a store, want 0", len(left))
	}
}

func TestSweepIncoming(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	now := time.Now()
	if n, err := s.SweepIncoming(time.Hour, now); err != nil || n != 0 {
		t.Fatalf("no staging folder: %d, %v", n, err)
	}
	staging := filepath.Join(root, incomingDir)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, age time.Duration) {
		p := filepath.Join(staging, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write("stale.eml", 25*time.Hour)
	write("fresh.eml", time.Minute)

	n, err := s.SweepIncoming(24*time.Hour, now)
	if err != nil || n != 1 {
		t.Fatalf("sweep: %d, %v; want 1 removed", n, err)
	}
	if _, err := os.Stat(filepath.Join(staging, "stale.eml")); !os.IsNotExist(err) {
		t.Errorf("stale upload still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(staging, "fresh.eml")); err != nil {
		t.Errorf("upload in progress removed: %v", err)
	}
}
