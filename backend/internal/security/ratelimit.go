package security

import (
	"sync"
	"time"
)

// maxTrackedKeys is a hard bound on the keys a limiter remembers. When full,
// expired keys are dropped first, then the key with the fewest failures.
const maxTrackedKeys = 10000

// busyRetry is the wait suggested when a key is at its limit only because of
// attempts still being checked; they may yet succeed
const busyRetry = time.Second

// AttemptLimiter counts failed attempts per key (a username, a client IP) and
// blocks the key once it has failed too often within a window. It lives in
// memory: a restart clears it, which is acceptable for slowing down guessing.
//
// An attempt is reserved with Begin before it is checked and settled with
// Done afterwards, so attempts made at the same moment can't all slip past
// the limit before any of them has been counted as a failure.
type AttemptLimiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*attempts
}

type attempts struct {
	failures int       // failed attempts in this window
	inflight int       // attempts reserved by Begin and not yet settled by Done
	expires  time.Time // when the window that began with the first attempt ends
}

// NewAttemptLimiter allows max failures per key in each window
func NewAttemptLimiter(max int, window time.Duration) *AttemptLimiter {
	return &AttemptLimiter{max: max, window: window, now: time.Now, entries: map[string]*attempts{}}
}

// Begin reserves one attempt for key. It returns 0 when the attempt may go
// ahead, in which case the caller must call Done for it; otherwise it returns
// how long to wait before trying again.
func (l *AttemptLimiter) Begin(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	e := l.current(key, now)
	if e != nil && e.failures+e.inflight >= l.max {
		if e.failures >= l.max {
			return e.expires.Sub(now)
		}
		return busyRetry
	}
	if e == nil {
		e = l.add(key, now)
	}
	e.inflight++
	return 0
}

// Done settles an attempt reserved by Begin, counting it if it failed
func (l *AttemptLimiter) Done(key string, failed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	e := l.current(key, now)
	if e == nil {
		// Evicted while the attempt was being checked
		if !failed {
			return
		}
		e = l.add(key, now)
	} else if e.inflight > 0 {
		e.inflight--
	}
	if failed {
		e.failures++
	}
}

// Reset forgets key's failures, after a successful attempt. Attempts still
// in flight keep their reservations.
func (l *AttemptLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.entries[key]; ok {
		if e.inflight == 0 {
			delete(l.entries, key)
		} else {
			e.failures = 0
		}
	}
}

// current returns key's entry for the window in force at now, or nil. An
// expired window is dropped, or restarted if attempts are still in flight.
func (l *AttemptLimiter) current(key string, now time.Time) *attempts {
	e, ok := l.entries[key]
	if !ok {
		return nil
	}
	if now.Before(e.expires) {
		return e
	}
	if e.inflight == 0 {
		delete(l.entries, key)
		return nil
	}
	e.failures = 0
	e.expires = now.Add(l.window)
	return e
}

// add starts a new window for key, keeping the map within maxTrackedKeys
func (l *AttemptLimiter) add(key string, now time.Time) *attempts {
	if len(l.entries) >= maxTrackedKeys {
		l.makeRoom(now)
	}
	e := &attempts{expires: now.Add(l.window)}
	l.entries[key] = e
	return e
}

// makeRoom drops every expired, idle key. If none can go, it evicts the key
// with the fewest failures (the oldest window among equals), preferring one
// with nothing in flight. Flooding the limiter with fresh keys, which each
// carry a single failure, therefore can't push out a counter that is close
// to or past its limit: that would take as many requests as the guesses it
// would buy back.
func (l *AttemptLimiter) makeRoom(now time.Time) {
	var victim, busyVictim string
	less := func(a, b string) bool {
		ea, eb := l.entries[a], l.entries[b]
		if ea.failures != eb.failures {
			return ea.failures < eb.failures
		}
		return ea.expires.Before(eb.expires)
	}
	for k, e := range l.entries {
		if !now.Before(e.expires) && e.inflight == 0 {
			delete(l.entries, k)
			continue
		}
		if e.inflight == 0 {
			if victim == "" || less(k, victim) {
				victim = k
			}
		} else if busyVictim == "" || less(k, busyVictim) {
			busyVictim = k
		}
	}
	if len(l.entries) < maxTrackedKeys {
		return
	}
	if victim == "" {
		victim = busyVictim
	}
	delete(l.entries, victim)
}

// size reports how many keys are tracked (for tests)
func (l *AttemptLimiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}
