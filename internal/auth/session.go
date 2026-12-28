// Package auth implements wisputer's web sessions, CSRF tokens and login rate
// limiting. Password checking itself lives with gh0st (unix_chkpwd) and
// config (Argon2id).
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"wisputer/internal/config"
)

// Session is one signed-in browser. The raw token is only in the cookie; the
// store keeps its SHA-256 as the map key.
type Session struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"` // pair
	Created    time.Time `json:"created"`
	LastSeen   time.Time `json:"last_seen"`
	AbsUntil   time.Time `json:"abs_until"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent,omitempty"`
	CSRF       string    `json:"csrf"`
	Persistent bool      `json:"persistent,omitempty"`
	tokenHash  string    `json:"-"`
}

// Store is a concurrency-safe, file-backed session store.
type Store struct {
	mu     sync.Mutex
	path   string
	byHash map[string]*Session
	dirty  bool
}

// NewStore loads persisted sessions (if any) from path. Missing or corrupt
// files start empty rather than failing the daemon.
func NewStore(path string) *Store {
	s := &Store{path: path, byHash: map[string]*Session{}}
	if data, err := os.ReadFile(path); err == nil {
		var saved []struct {
			Hash string `json:"hash"`
			Session
		}
		if json.Unmarshal(data, &saved) == nil {
			for i := range saved {
				rec := saved[i].Session
				rec.tokenHash = saved[i].Hash
				s.byHash[saved[i].Hash] = &rec
			}
		}
	}
	return s
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the hex SHA-256 used as the store key.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Create starts a session for kind ("pair") lasting lifetime. Persistent
// sessions are kept in the session store and last until lifetime (or logout);
// temporary sessions have the same absolute deadline and are marked separately.
func (s *Store) Create(kind, ip, ua string, now time.Time, lifetime time.Duration, persistent bool) (string, *Session, error) {
	if lifetime <= 0 {
		return "", nil, errors.New("session lifetime must be positive")
	}
	token, err := randomToken(32)
	if err != nil {
		return "", nil, err
	}
	id, err := newID()
	if err != nil {
		return "", nil, err
	}
	csrf, err := randomToken(32)
	if err != nil {
		return "", nil, err
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	rec := &Session{
		ID: id, Kind: kind, Created: now, LastSeen: now,
		AbsUntil: now.Add(lifetime), IP: ip, UserAgent: ua, CSRF: csrf,
		Persistent: persistent,
	}
	hash := HashToken(token)
	rec.tokenHash = hash
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]*Session, len(s.byHash)+1)
	for h, existing := range s.byHash {
		if now.Before(existing.AbsUntil) {
			next[h] = existing
		}
	}
	next[hash] = rec
	if err := s.saveStateLocked(next); err != nil {
		return "", nil, err
	}
	s.byHash = next
	s.dirty = true
	cp := *rec
	cp.tokenHash = ""
	return token, &cp, nil
}

// Lookup returns the session for a raw token, refreshing LastSeen in memory at
// most once per minute, and removes sessions past their absolute deadline.
func (s *Store) Lookup(token string, now time.Time) (*Session, bool) {
	if token == "" {
		return nil, false
	}
	hash := HashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byHash[hash]
	if !ok {
		return nil, false
	}
	if !now.Before(rec.AbsUntil) {
		delete(s.byHash, hash)
		s.dirty = true
		_ = s.saveLocked()
		return nil, false
	}
	if now.Sub(rec.LastSeen) > time.Minute {
		rec.LastSeen = now
	}
	cp := *rec
	cp.tokenHash = ""
	return &cp, true
}

// Valid reports whether the session still exists and is within its absolute
// deadline without changing it. It is used by long-lived connections (the web
// terminal) to notice revocation or expiry.
func (s *Store) Valid(token string, now time.Time) bool {
	if token == "" {
		return false
	}
	hash := HashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byHash[hash]
	return ok && now.Before(rec.AbsUntil)
}

// Revoke deletes the session with the given raw token.
func (s *Store) Revoke(token string) error {
	hash := HashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byHash[hash]; !ok {
		return nil
	}
	next := make(map[string]*Session, len(s.byHash))
	for h, rec := range s.byHash {
		if h != hash {
			next[h] = rec
		}
	}
	if err := s.saveStateLocked(next); err != nil {
		return err
	}
	s.byHash = next
	s.dirty = true
	return nil
}

// RevokeAll removes every session except keepToken (may be empty).
func (s *Store) RevokeAll(keepToken string) (int, error) {
	keep := ""
	if keepToken != "" {
		keep = HashToken(keepToken)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]*Session, len(s.byHash))
	n := 0
	for h, rec := range s.byHash {
		if h == keep {
			next[h] = rec
			continue
		}
		n++
	}
	if n == 0 {
		return 0, nil
	}
	if err := s.saveStateLocked(next); err != nil {
		return 0, err
	}
	s.byHash = next
	s.dirty = true
	return n, nil
}

// RevokeID removes one session by its ID.
func (s *Store) RevokeID(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	next := make(map[string]*Session, len(s.byHash))
	for h, rec := range s.byHash {
		if rec.ID == id {
			found = true
			continue
		}
		next[h] = rec
	}
	if !found {
		return false, nil
	}
	if err := s.saveStateLocked(next); err != nil {
		return false, err
	}
	s.byHash = next
	s.dirty = true
	return true, nil
}

// Count returns the number of live sessions.
func (s *Store) Count(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(now)
	return len(s.byHash)
}

// List returns safe copies of all live sessions (no hashes/tokens).
func (s *Store) List(now time.Time) []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(now)
	out := make([]Session, 0, len(s.byHash))
	for _, rec := range s.byHash {
		cp := *rec
		cp.tokenHash = ""
		out = append(out, cp)
	}
	return out
}

func (s *Store) purgeLocked(now time.Time) {
	for h, rec := range s.byHash {
		if !now.Before(rec.AbsUntil) {
			delete(s.byHash, h)
			s.dirty = true
		}
	}
}

func (s *Store) saveLocked() error {
	return s.saveStateLocked(s.byHash)
}

func (s *Store) saveStateLocked(byHash map[string]*Session) error {
	if s.path == "" {
		return nil
	}
	type savedSession struct {
		Hash string `json:"hash"`
		Session
	}
	saved := make([]savedSession, 0, len(byHash))
	for h, rec := range byHash {
		saved = append(saved, savedSession{Hash: h, Session: *rec})
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := config.WriteAtomic(s.path, data, 0o600); err != nil {
		return err
	}
	return nil
}

var ErrNoSecret = errors.New("csrf token mismatch")

// CheckCSRF compares the request header against the session's CSRF token.
func CheckCSRF(sess *Session, header string) error {
	if sess == nil || sess.CSRF == "" || header == "" {
		return ErrNoSecret
	}
	a := sha256.Sum256([]byte(sess.CSRF))
	b := sha256.Sum256([]byte(header))
	if string(a[:]) != string(b[:]) {
		return fmt.Errorf("%w", ErrNoSecret)
	}
	return nil
}
