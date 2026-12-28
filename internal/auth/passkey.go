package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// PasskeyCredential is one registered FIDO2/WebAuthn credential. PublicKeyX/Y
// are the base64url-encoded uncompressed P-256 coordinates (ES256 only).
type PasskeyCredential struct {
	ID         string    `json:"id"`
	PublicKeyX string    `json:"public_key_x"`
	PublicKeyY string    `json:"public_key_y"`
	UserHandle string    `json:"user_handle"`
	Name       string    `json:"name"`
	SignCount  uint32    `json:"sign_count"`
	Created    time.Time `json:"created"`
	LastUsed   time.Time `json:"last_used,omitempty"`
}

// PasskeyStore is a small file-backed credential store.
type PasskeyStore struct {
	mu    sync.Mutex
	path  string
	creds []PasskeyCredential
}

func NewPasskeyStore(path string) *PasskeyStore {
	s := &PasskeyStore{path: path}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s.creds)
	}
	return s
}

func (s *PasskeyStore) saveLocked(creds []PasskeyCredential) error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return writeAtomic(s.path, data)
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".passkeys-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func (s *PasskeyStore) List() []PasskeyCredential {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]PasskeyCredential(nil), s.creds...)
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

func (s *PasskeyStore) Find(id string) (PasskeyCredential, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.creds {
		if c.ID == id {
			return c, true
		}
	}
	return PasskeyCredential{}, false
}

func (s *PasskeyStore) Add(c PasskeyCredential) error {
	if c.ID == "" || c.PublicKeyX == "" || c.PublicKeyY == "" {
		return errors.New("incomplete passkey credential")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.creds {
		if existing.ID == c.ID {
			return errors.New("credential already registered")
		}
	}
	next := append(append([]PasskeyCredential(nil), s.creds...), c)
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.creds = next
	return nil
}

func (s *PasskeyStore) UpdateCounter(id string, count uint32, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := append([]PasskeyCredential(nil), s.creds...)
	for i := range next {
		if next[i].ID == id {
			next[i].SignCount = count
			next[i].LastUsed = now
			if err := s.saveLocked(next); err != nil {
				return err
			}
			s.creds = next
			return nil
		}
	}
	return errors.New("credential not found")
}

func (s *PasskeyStore) Remove(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]PasskeyCredential, 0, len(s.creds))
	found := false
	for _, c := range s.creds {
		if c.ID == id {
			found = true
			continue
		}
		next = append(next, c)
	}
	if !found {
		return false, nil
	}
	if err := s.saveLocked(next); err != nil {
		return false, err
	}
	s.creds = next
	return true, nil
}

func (s *PasskeyStore) UserHandle() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.creds) > 0 && s.creds[0].UserHandle != "" {
		return s.creds[0].UserHandle
	}
	return ""
}
