package auth

import (
	"sync"
	"time"
)

// Limiter is a small in-memory exponential backoff limiter for login and
// privileged-password attempts. After free failed attempts, each further
// failure locks the key for base, 2*base, 4*base ... capped at max. A
// successful attempt clears the key. Limiter never grows without bound: a
// sweep drops entries idle for over an hour.
type Limiter struct {
	mu     sync.Mutex
	keys   map[string]*limitEntry
	free   int
	base   time.Duration
	max    time.Duration
	lastGC time.Time
}

type limitEntry struct {
	fails    int
	lockedTo time.Time
	updated  time.Time
}

// NewLimiter creates a limiter. free is the number of failures allowed before
// any wait, base the first wait and max the cap.
func NewLimiter(free int, base, max time.Duration) *Limiter {
	if free < 0 {
		free = 0
	}
	if base <= 0 {
		base = time.Second
	}
	if max < base {
		max = base
	}
	return &Limiter{keys: map[string]*limitEntry{}, free: free, base: base, max: max}
}

// Check reports whether key may attempt now. If not, retryAfter is the time
// left before the next attempt.
func (l *Limiter) Check(key string, now time.Time) (retryAfter time.Duration, allowed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.keys[key]
	if !ok {
		return 0, true
	}
	if now.Before(e.lockedTo) {
		return e.lockedTo.Sub(now), false
	}
	return 0, true
}

// Fail records a failed attempt for key.
func (l *Limiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.keys[key]
	if !ok {
		e = &limitEntry{}
		l.keys[key] = e
	}
	e.fails++
	e.updated = now
	// The first `free` failures cost nothing; from failure number free+1 on,
	// the next attempt waits base, 2*base, ... capped at max (matching the
	// gh0st-helper lockout curve).
	if e.fails >= l.free {
		shift := e.fails - l.free
		if l.free == 0 {
			shift = e.fails - 1
		}
		if shift < 0 {
			shift = 0
		}
		if shift > 16 {
			shift = 16
		}
		wait := l.base << uint(shift)
		if wait > l.max || wait <= 0 {
			wait = l.max
		}
		e.lockedTo = now.Add(wait)
	}
	l.gcLocked(now)
}

// Success clears all failure state for key.
func (l *Limiter) Success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys, key)
}

func (l *Limiter) gcLocked(now time.Time) {
	if now.Sub(l.lastGC) < time.Minute {
		return
	}
	l.lastGC = now
	for k, e := range l.keys {
		if now.Sub(e.updated) > time.Hour && now.After(e.lockedTo) {
			delete(l.keys, k)
		}
	}
}
