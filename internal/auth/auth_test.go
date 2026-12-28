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
	st := NewStore(path)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, sess, err := st.Create("pair", "192.168.1.9", "UA", now, 12*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if tok == "" || sess.ID == "" || sess.CSRF == "" || sess.Kind != "pair" {
		t.Fatalf("session = %+v", sess)
	}
	// File must not contain the raw token; CSRF is stored by design.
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
	// LastSeen refreshes in memory without extending the absolute deadline.
	if got, ok := st.Lookup(tok, now.Add(2*time.Minute)); !ok || !got.LastSeen.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("last seen not refreshed: %+v ok=%v", got, ok)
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
	st2 := NewStore(path)
	if got, ok := st2.Lookup(tok, now.Add(10*time.Minute)); !ok || got.ID != sess.ID || got.CSRF != sess.CSRF {
		t.Fatalf("persisted session lost")
	}
	// The absolute deadline is not slid by use.
	if _, ok := st2.Lookup(tok, now.Add(12*time.Hour)); ok {
		t.Error("session accepted past its absolute deadline")
	}
	if _, _, err := st.Create("pair", "ip", "ua", now, 0, false); err == nil {
		t.Error("zero session lifetime accepted")
	}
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
	st := NewStore("")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	t1, s1, _ := st.Create("pair", "1.1.1.1", "a", now, 2*time.Hour, false)
	t2, s2, _ := st.Create("pair", "1.1.1.2", "b", now, 2*time.Hour, false)
	t3, _, _ := st.Create("pair", "1.1.1.3", "c", now, 2*time.Hour, false)
	if st.Count(now) != 3 {
		t.Fatalf("count = %d", st.Count(now))
	}
	st.Revoke(t1)
	if _, ok := st.Lookup(t1, now); ok {
		t.Error("revoked token still valid")
	}
	if n, err := st.RevokeAll(t2); err != nil || n != 1 {
		t.Errorf("RevokeAll removed %d, want 1 (err=%v)", n, err)
	}
	if _, ok := st.Lookup(t3, now); ok {
		t.Error("RevokeAll kept other session")
	}
	if _, ok := st.Lookup(t2, now); !ok {
		t.Error("RevokeAll removed kept session")
	}
	if ok, err := st.RevokeID(s2.ID); err != nil || !ok {
		t.Errorf("RevokeID failed: ok=%v err=%v", ok, err)
	}
	if ok, err := st.RevokeID("nope"); err != nil || ok {
		t.Errorf("RevokeID unknown id: ok=%v err=%v", ok, err)
	}
	_ = s1
	list := st.List(now)
	if len(list) != 0 {
		t.Errorf("list should be empty: %v", list)
	}
}

func TestSessionExpiryPurges(t *testing.T) {
	st := NewStore("")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, _, _ := st.Create("pair", "ip", "ua", now, 2*time.Minute, false)
	if n := st.Count(now.Add(2 * time.Minute)); n != 0 {
		t.Errorf("expired sessions counted: %d", n)
	}
	if _, ok := st.Lookup(tok, now.Add(2*time.Minute)); ok {
		t.Error("expired session looked up")
	}
}

func TestLimiterBackoff(t *testing.T) {
	l := NewLimiter(3, 5*time.Second, 300*time.Second)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	key := "login:ip"
	for i := 0; i < 3; i++ {
		if _, ok := l.Check(key, now); !ok {
			t.Fatalf("attempt %d blocked too early", i+1)
		}
		l.Fail(key, now)
	}
	if wait, ok := l.Check(key, now); ok || wait != 5*time.Second {
		t.Errorf("after 3 fails: wait=%v ok=%v, want 5s blocked", wait, ok)
	}
	if _, ok := l.Check(key, now.Add(5*time.Second)); !ok {
		t.Error("should be allowed after base wait")
	}
	l.Fail(key, now.Add(5*time.Second))
	if wait, ok := l.Check(key, now.Add(5*time.Second)); ok || wait != 10*time.Second {
		t.Errorf("4th fail: wait=%v ok=%v, want 10s", wait, ok)
	}
	// Exponential growth caps at max.
	var last time.Time
	for i := 0; i < 20; i++ {
		last = now.Add(time.Hour + time.Duration(i)*time.Hour)
		l.Fail(key, last)
	}
	if wait, ok := l.Check(key, last.Add(time.Second)); ok || wait <= 0 || wait > 300*time.Second {
		t.Errorf("cap not respected: wait=%v ok=%v", wait, ok)
	}
	// Success clears the key.
	l.Success(key)
	if _, ok := l.Check(key, now.Add(30*time.Hour)); !ok {
		t.Error("success did not clear key")
	}
	// Keys are independent.
	l.Fail("a", now)
	if _, ok := l.Check("b", now); !ok {
		t.Error("unrelated key blocked")
	}
}

func TestWindowLimiter(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	l := NewWindowLimiter(2, 10*time.Minute)
	if wait, ok := l.Allow("ip", now); !ok || wait != 0 {
		t.Fatalf("first allow = %v %v", wait, ok)
	}
	if wait, ok := l.Allow("ip", now.Add(time.Minute)); !ok || wait != 0 {
		t.Fatalf("second allow = %v %v", wait, ok)
	}
	if wait, ok := l.Allow("ip", now.Add(2*time.Minute)); ok || wait < 7*time.Minute {
		t.Fatalf("third allow = %v %v, want blocked ~8m", wait, ok)
	}
	l.Refund("ip")
	if _, ok := l.Allow("ip", now.Add(2*time.Minute)); !ok {
		t.Error("refund did not release quota")
	}
	if _, ok := l.Allow("ip", now.Add(11*time.Minute)); !ok {
		t.Error("window did not slide")
	}
}

func TestPersistentAndTemporarySessions(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "sessions.json")

	// Persistent sessions last until their absolute deadline and survive a
	// store reload (daemon restart).
	st := NewStore(path)
	tok, sess, err := st.Create("pair", "ip", "ua", now, 48*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Persistent {
		t.Fatal("persistent session not marked persistent")
	}
	if _, ok := st.Lookup(tok, now.Add(24*time.Hour)); !ok {
		t.Error("persistent session expired before its deadline")
	}
	reloaded := NewStore(path)
	got, ok := reloaded.Lookup(tok, now.Add(24*time.Hour))
	if !ok || !got.Persistent {
		t.Errorf("persistent session lost on reload: %+v ok=%v", got, ok)
	}
	if !reloaded.Valid(tok, now.Add(24*time.Hour)) {
		t.Error("persistent session reported invalid")
	}
	if _, ok := reloaded.Lookup(tok, now.Add(48*time.Hour)); ok {
		t.Error("persistent session accepted past absolute expiry")
	}

	// Temporary sessions expire after their lifetime (3 hours by default in
	// the server) and are not marked persistent.
	st2 := NewStore("")
	tok2, sess2, err := st2.Create("pair", "ip", "ua", now, 3*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if sess2.Persistent {
		t.Error("temporary session marked persistent")
	}
	if _, ok := st2.Lookup(tok2, now.Add(2*time.Hour+59*time.Minute)); !ok {
		t.Error("temporary session expired before 3 hours")
	}
	if _, ok := st2.Lookup(tok2, now.Add(3*time.Hour)); ok {
		t.Error("temporary session accepted past 3 hours")
	}
}

func TestSessionValidDoesNotSlide(t *testing.T) {
	st := NewStore("")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, _, _ := st.Create("pair", "1.1.1.1", "ua", now, 2*time.Hour, false)
	if !st.Valid(tok, now.Add(time.Hour)) {
		t.Error("live session reported invalid")
	}
	if st.Valid(tok, now.Add(2*time.Hour)) {
		t.Error("expired session reported valid")
	}
	if st.Valid("unknown", now) || st.Valid("", now) {
		t.Error("unknown/empty token valid")
	}
	st.Revoke(tok)
	if st.Valid(tok, now.Add(time.Minute)) {
		t.Error("revoked session valid")
	}
}

func TestStorePersistenceFailureKeepsState(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := NewStore(filepath.Join(blocker, "sessions.json"))
	if _, _, err := st.Create("pair", "1.1.1.1", "ua", now, time.Hour, true); err == nil {
		t.Fatal("Create succeeded with an unwritable path")
	}
	if st.Count(now) != 0 {
		t.Fatal("failed Create mutated the in-memory store")
	}

	goodDir := t.TempDir()
	st = NewStore(filepath.Join(goodDir, "sessions.json"))
	tok, _, err := st.Create("pair", "1.1.1.1", "ua", now, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(goodDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goodDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Revoke(tok); err == nil {
		t.Fatal("Revoke succeeded with an unwritable path")
	}
	if !st.Valid(tok, now.Add(time.Minute)) {
		t.Fatal("failed Revoke dropped the live session from memory")
	}
}

func TestPasskeyStorePersistenceFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "passkeys.json")
	st := NewPasskeyStore(path)
	c := PasskeyCredential{ID: "a", PublicKeyX: "x", PublicKeyY: "y"}
	if err := st.Add(c); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := st.Remove("a"); err == nil || removed {
		t.Fatalf("Remove succeeded on unwritable path: removed=%v err=%v", removed, err)
	}
	if _, ok := st.Find("a"); !ok {
		t.Fatal("failed Remove dropped credential from memory")
	}
	if err := st.UpdateCounter("a", 9, time.Now()); err == nil {
		t.Fatal("UpdateCounter succeeded on unwritable path")
	}
	if got, _ := st.Find("a"); got.SignCount != 0 {
		t.Fatalf("failed UpdateCounter mutated memory: %+v", got)
	}
}
