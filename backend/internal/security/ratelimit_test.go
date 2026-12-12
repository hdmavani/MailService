package security

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fail records one failed attempt the way the login handler does
func fail(t *testing.T, l *AttemptLimiter, key string) {
	t.Helper()
	if wait := l.Begin(key); wait > 0 {
		t.Fatalf("attempt for %s refused (retry in %v)", key, wait)
	}
	l.Done(key, true)
}

func TestAttemptLimiter(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := NewAttemptLimiter(3, 10*time.Minute)
	l.now = func() time.Time { return now }

	fail(t, l, "ann")
	fail(t, l, "ann")
	fail(t, l, "ann")
	if d := l.Begin("ann"); d != 10*time.Minute {
		t.Errorf("after 3 failures retry = %v, want 10m", d)
	}
	if d := l.Begin("bob"); d != 0 {
		t.Errorf("another key is blocked (retry in %v)", d)
	}
	l.Done("bob", false)

	now = now.Add(4 * time.Minute)
	if d := l.Begin("ann"); d != 6*time.Minute {
		t.Errorf("4 minutes in, retry = %v, want 6m", d)
	}

	now = now.Add(6 * time.Minute)
	if d := l.Begin("ann"); d != 0 {
		t.Errorf("still blocked after the window (retry in %v)", d)
	}
	l.Done("ann", false)

	for i := 0; i < 3; i++ {
		fail(t, l, "ann")
	}
	l.Reset("ann")
	if d := l.Begin("ann"); d != 0 {
		t.Errorf("blocked after reset (retry in %v)", d)
	}
}

// Attempts made at the same moment are counted as they start, so no more
// than max can be under way or failed for one key, however many arrive at once
func TestAttemptLimiterCountsSimultaneousAttempts(t *testing.T) {
	l := NewAttemptLimiter(5, time.Minute)

	var allowed atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if l.Begin("ann") == 0 {
				allowed.Add(1)
				time.Sleep(5 * time.Millisecond) // the password check
				l.Done("ann", true)
			}
		}()
	}
	close(start)
	wg.Wait()

	if n := allowed.Load(); n != 5 {
		t.Errorf("%d attempts got through, want 5", n)
	}
	if d := l.Begin("ann"); d == 0 {
		t.Errorf("key not blocked after its failures")
	}
}

// An attempt still being checked holds its place, but only briefly: it may succeed
func TestAttemptLimiterInFlightAttemptsBriefly(t *testing.T) {
	l := NewAttemptLimiter(1, time.Hour)
	if l.Begin("ann") != 0 {
		t.Fatal("first attempt refused")
	}
	if d := l.Begin("ann"); d != busyRetry {
		t.Errorf("second attempt while the first is in flight: retry %v, want %v", d, busyRetry)
	}
	l.Done("ann", false)
	l.Reset("ann")
	if d := l.Begin("ann"); d != 0 {
		t.Errorf("blocked after a successful attempt (retry %v)", d)
	}
}

func TestAttemptLimiterStaysWithinItsKeyBound(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := NewAttemptLimiter(3, time.Hour)
	l.now = func() time.Time { return now }

	// A blocked key and a key part-way to its limit, both older than the flood
	for i := 0; i < 3; i++ {
		fail(t, l, "blocked")
	}
	fail(t, l, "guessing")
	fail(t, l, "guessing")

	// Many fresh keys with one failure each, none expiring
	for i := 0; i < maxTrackedKeys+500; i++ {
		now = now.Add(time.Millisecond)
		fail(t, l, "junk-"+strconv.Itoa(i))
	}
	if n := l.size(); n > maxTrackedKeys {
		t.Errorf("tracking %d keys, want at most %d", n, maxTrackedKeys)
	}

	// The flood displaced its own oldest keys, not the counters that matter
	if d := l.Begin("blocked"); d == 0 {
		t.Errorf("a blocked key was unblocked by flooding the limiter")
	}
	if e, ok := l.entries["guessing"]; !ok || e.failures != 2 {
		t.Errorf("a key with failures under way was reset by flooding the limiter")
	}
	if _, ok := l.entries["junk-0"]; ok {
		t.Errorf("the oldest single-failure key was not the one evicted")
	}
	if _, ok := l.entries["junk-"+strconv.Itoa(maxTrackedKeys+499)]; !ok {
		t.Errorf("the newest key was evicted")
	}
}
