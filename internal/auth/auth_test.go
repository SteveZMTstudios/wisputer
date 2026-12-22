package auth

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionLifecycleAndPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	st := NewStore(path, 30*time.Minute, 12*time.Hour)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, sess, err := st.Create("web", "192.168.1.9", "UA", now)
	if err != nil {
		t.Fatal(err)
	}
	if tok == "" || sess.ID == "" || sess.CSRF == "" || sess.Kind != "web" {
		t.Fatalf("session = %+v", sess)
	}
	// File must not contain the raw token or csrf? CSRF is stored by design;
	// raw session token must never be on disk.
	raw, _ := os.ReadFile(path)
	if string(raw) == "" || len(tok) < 20 {
		t.Fatal("sessions file not written")
	}
	for _, line := range []string{tok} {
		if contains(string(raw), line) {
			t.Errorf("raw session token leaked to disk")
		}
	}
	if got, ok := st.Lookup(tok, now.Add(time.Minute)); !ok || got.ID != sess.ID {
		t.Fatalf("lookup failed")
	}
	if err := CheckCSRF(sess, sess.CSRF); err != nil {
		t.Errorf("csrf mismatch: %v", err)
	}
	if err := CheckCSRF(sess, "wrong"); err == nil {
		t.Error("wrong csrf accepted")
	}
	if err := CheckCSRF(sess, ""); err == nil {
		t.Error("empty csrf accepted")
	}
	// Reload from disk: session survives a daemon restart.
	st2 := NewStore(path, 30*time.Minute, 12*time.Hour)
	if got, ok := st2.Lookup(tok, now.Add(10*time.Minute)); !ok || got.ID != sess.ID || got.CSRF != sess.CSRF {
		t.Fatalf("persisted session lost")
	}
	// Idle expiry: the lookup at +10m slid the idle deadline to +40m; +45m is
	// idle-expired even though the absolute expiry is 12h away.
	if _, ok := st2.Lookup(tok, now.Add(45*time.Minute)); ok {
		t.Error("idle-expired session accepted")
	}
	// Absolute expiry with a long idle timeout: repeated use keeps the idle
	// deadline alive but cannot pass the absolute one.
	st3 := NewStore("", 24*time.Hour, 2*time.Hour)
	tok3, s3, err := st3.Create("web", "ip", "ua", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st3.Lookup(tok3, now.Add(time.Hour)); !ok {
		t.Fatal("session should be alive after 1h")
	}
	if _, ok := st3.Lookup(tok3, now.Add(2*time.Hour+time.Minute)); ok {
		t.Error("absolute expiry ignored")
	}
	_ = s3
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func TestSessionRevocation(t *testing.T) {
	st := NewStore("", time.Hour, 2*time.Hour)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	t1, s1, _ := st.Create("web", "1.1.1.1", "a", now)
	t2, s2, _ := st.Create("web", "1.1.1.2", "b", now)
	t3, _, _ := st.Create("web", "1.1.1.3", "c", now)
	if st.Count(now) != 3 {
		t.Fatalf("count = %d", st.Count(now))
	}
	st.Revoke(t1)
	if _, ok := st.Lookup(t1, now); ok {
		t.Error("revoked token still valid")
	}
	if n := st.RevokeAll(t2); n != 1 {
		t.Errorf("RevokeAll removed %d, want 1", n)
	}
	if _, ok := st.Lookup(t3, now); ok {
		t.Error("RevokeAll kept other session")
	}
	if _, ok := st.Lookup(t2, now); !ok {
		t.Error("RevokeAll removed kept session")
	}
	if st.RevokeID(s2.ID) != true {
		t.Error("RevokeID failed")
	}
	if st.RevokeID("nope") {
		t.Error("RevokeID accepted unknown id")
	}
	_ = s1
	list := st.List(now)
	if len(list) != 0 {
		t.Errorf("list should be empty: %v", list)
	}
}

func TestSessionExpiryPurges(t *testing.T) {
	st := NewStore("", time.Minute, 2*time.Minute)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, _, _ := st.Create("web", "ip", "ua", now)
	if n := st.Count(now.Add(2 * time.Minute)); n != 0 {
		t.Errorf("expired sessions counted: %d", n)
	}
	if _, ok := st.Lookup(tok, now.Add(2*time.Minute)); ok {
		t.Error("expired session looked up")
	}
}

func TestSessionValidDoesNotSlide(t *testing.T) {
	st := NewStore("", 30*time.Minute, 2*time.Hour)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, _, _ := st.Create("web", "1.1.1.1", "ua", now)
	if !st.Valid(tok, now.Add(29*time.Minute)) {
		t.Error("live session reported invalid")
	}
	if st.Valid(tok, now.Add(31*time.Minute)) {
		t.Error("idle-expired session reported valid")
	}
	// Valid must not have extended the deadline.
	if st.Valid(tok, now.Add(31*time.Minute)) {
		t.Error("Valid slid the idle deadline")
	}
	if st.Valid("unknown", now) || st.Valid("", now) {
		t.Error("unknown/empty token valid")
	}
	st.Revoke(tok)
	if st.Valid(tok, now.Add(time.Minute)) {
		t.Error("revoked session valid")
	}
}
