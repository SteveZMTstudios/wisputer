// Package auth: browser pairing codes. A signed-in browser is created by a
// short-lived one-time code shown only on the device (TUI or local CLI); no
// account password is accepted by the web login form.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"strings"
	"sync"
	"time"
)

const pairAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// Pairing holds at most one active browser pairing code. Issuing a new code
// invalidates the previous one; consuming a code invalidates it immediately.
type Pairing struct {
	mu      sync.Mutex
	code    string
	expires time.Time
}

func NewPairing() *Pairing { return &Pairing{} }

func randomCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var sb strings.Builder
	for i, v := range b {
		if i == 4 {
			sb.WriteByte('-')
		}
		sb.WriteByte(pairAlphabet[int(v)%len(pairAlphabet)])
	}
	return sb.String(), nil
}

func normalizePairCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Issue creates a fresh one-time code valid for ttl.
func (p *Pairing) Issue(now time.Time, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	code, err := randomCode()
	if err != nil {
		return "", time.Time{}, err
	}
	exp := now.Add(ttl)
	p.mu.Lock()
	p.code = normalizePairCode(code)
	p.expires = exp
	p.mu.Unlock()
	return code, exp, nil
}

// Consume accepts the code once before it expires.
func (p *Pairing) Consume(input string, now time.Time) bool {
	got := normalizePairCode(input)
	if len(got) != 8 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.code == "" || now.After(p.expires) {
		p.code = ""
		return false
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(p.code)) != 1 {
		return false
	}
	p.code = ""
	p.expires = time.Time{}
	return true
}

// Pending reports whether a code is currently usable.
func (p *Pairing) Pending(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.code != "" && !now.After(p.expires)
}
