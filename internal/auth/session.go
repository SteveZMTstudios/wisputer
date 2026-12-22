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
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // device or admin
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"last_seen"`
	IdleUntil time.Time `json:"idle_until"`
	AbsUntil  time.Time `json:"abs_until"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent,omitempty"`
	CSRF      string    `json:"csrf"`
	tokenHash string    `json:"-"`
}

// Store is a concurrency-safe, file-backed session store.
type Store struct {
	mu     sync.Mutex
	path   string
	byHash map[string]*Session
	idle   time.Duration
	abs    time.Duration
	dirty  bool
}

// NewStore loads persisted sessions (if any) from path. Missing or corrupt
// files start empty rather than failing the daemon.
func NewStore(path string, idle, abs time.Duration) *Store {
	s := &Store{path: path, byHash: map[string]*Session{}, idle: idle, abs: abs}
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

// SetLifetimes updates idle/absolute lifetimes (used when config is reloaded).
func (s *Store) SetLifetimes(idle, abs time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idle, s.abs = idle, abs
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

// Create starts a session for kind ("device" or "admin") and returns the raw
// cookie token and the session record (including its CSRF token).
func (s *Store) Create(kind, ip, ua string, now time.Time) (string, *Session, error) {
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
		IdleUntil: now.Add(s.idle), AbsUntil: now.Add(s.abs), IP: ip, UserAgent: ua, CSRF: csrf,
	}
	hash := HashToken(token)
	rec.tokenHash = hash
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(now)
	s.byHash[hash] = rec
	s.dirty = true
	if err := s.saveLocked(); err != nil {
		return "", nil, err
	}
	cp := *rec
	cp.tokenHash = ""
	return token, &cp, nil
}

// Lookup returns the session for a raw token, sliding its idle deadline
// forward if needed. Expired sessions are removed.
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
	if !now.Before(rec.IdleUntil) || !now.Before(rec.AbsUntil) {
		delete(s.byHash, hash)
		s.dirty = true
		_ = s.saveLocked()
		return nil, false
	}
	// Throttle writes: slide idle expiry at most once per minute.
	if now.Sub(rec.LastSeen) > time.Minute {
		rec.LastSeen = now
		if next := now.Add(s.idle); next.Before(rec.AbsUntil) {
			rec.IdleUntil = next
		} else {
			rec.IdleUntil = rec.AbsUntil
		}
		s.dirty = true
		if err := s.saveLocked(); err != nil {
			return nil, true
		}
	}
	cp := *rec
	cp.tokenHash = ""
	return &cp, true
}

// Valid reports whether the session still exists and is within its idle and
// absolute deadlines without extending the idle deadline. It is used by
// long-lived connections (the web terminal) to notice revocation or expiry.
func (s *Store) Valid(token string, now time.Time) bool {
	if token == "" {
		return false
	}
	hash := HashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byHash[hash]
	if !ok {
		return false
	}
	return now.Before(rec.IdleUntil) && now.Before(rec.AbsUntil)
}

// Revoke deletes the session with the given raw token.
func (s *Store) Revoke(token string) {
	hash := HashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byHash[hash]; ok {
		delete(s.byHash, hash)
		s.dirty = true
		_ = s.saveLocked()
	}
}

// RevokeAll removes every session except keepToken (may be empty).
func (s *Store) RevokeAll(keepToken string) int {
	keep := ""
	if keepToken != "" {
		keep = HashToken(keepToken)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for h := range s.byHash {
		if h != keep {
			delete(s.byHash, h)
			n++
		}
	}
	if n > 0 {
		s.dirty = true
		_ = s.saveLocked()
	}
	return n
}

// RevokeID removes one session by its ID.
func (s *Store) RevokeID(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, rec := range s.byHash {
		if rec.ID == id {
			delete(s.byHash, h)
			s.dirty = true
			_ = s.saveLocked()
			return true
		}
	}
	return false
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
		if !now.Before(rec.IdleUntil) || !now.Before(rec.AbsUntil) {
			delete(s.byHash, h)
			s.dirty = true
		}
	}
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	type savedSession struct {
		Hash string `json:"hash"`
		Session
	}
	saved := make([]savedSession, 0, len(s.byHash))
	for h, rec := range s.byHash {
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
	s.dirty = false
	return nil
}

// VerifyAdminPassword checks pw against the configured Argon2id hash. A
// missing hash never verifies.
func VerifyAdminPassword(hash string, pw []byte) bool {
	if hash == "" || len(pw) == 0 {
		return false
	}
	return config.VerifyPassword(hash, pw)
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
