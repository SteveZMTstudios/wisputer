package auth

import (
	"sync"
	"time"
)

// WindowLimiter allows at most limit events per sliding window for each key.
// It is used for benign repeatable actions (such as browser pairing request
// notifications), where a failure backoff would punish normal use.
type WindowLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string][]time.Time
}

func NewWindowLimiter(limit int, window time.Duration) *WindowLimiter {
	if limit < 1 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	return &WindowLimiter{limit: limit, window: window, hits: map[string][]time.Time{}}
}

// Allow records one event when fewer than limit events happened in the
// trailing window, or returns the wait until the oldest event expires.
func (l *WindowLimiter) Allow(key string, now time.Time) (retryAfter time.Duration, allowed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	hits := l.hits[key]
	keep := hits[:0]
	for _, t := range hits {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	hits = keep
	if len(hits) >= l.limit {
		l.hits[key] = hits
		retry := hits[0].Add(l.window).Sub(now)
		if retry < time.Second {
			retry = time.Second
		}
		return retry, false
	}
	l.hits[key] = append(hits, now)
	return 0, true
}

// Refund removes the most recent event for key (for example when posting the
// notification it was reserving failed before reaching the device).
func (l *WindowLimiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	hits := l.hits[key]
	if len(hits) > 0 {
		hits = hits[:len(hits)-1]
	}
	if len(hits) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = hits
	}
}
