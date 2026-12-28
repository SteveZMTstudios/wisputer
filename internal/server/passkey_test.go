package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"wisputer/internal/auth"
	"wisputer/internal/config"
)

func b64uTest(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func coseES256Key(pub *ecdsa.PublicKey) []byte {
	x := pub.X.FillBytes(make([]byte, 32))
	y := pub.Y.FillBytes(make([]byte, 32))
	out := []byte{0xA5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}
	out = append(out, x...)
	out = append(out, 0x22, 0x58, 0x20)
	out = append(out, y...)
	return out
}

func TestParseAuthDataES256(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credID := bytes.Repeat([]byte{7}, 16)
	rp := sha256.Sum256([]byte("example.test"))
	var ad []byte
	ad = append(ad, rp[:]...)
	ad = append(ad, 0x41) // UP + attested credential data
	var cnt [4]byte
	binary.BigEndian.PutUint32(cnt[:], 9)
	ad = append(ad, cnt[:]...)
	ad = append(ad, make([]byte, 16)...) // AAGUID
	var cl [2]byte
	binary.BigEndian.PutUint16(cl[:], uint16(len(credID)))
	ad = append(ad, cl[:]...)
	ad = append(ad, credID...)
	ad = append(ad, coseES256Key(&priv.PublicKey)...)

	got, err := parseAuthData(ad)
	if err != nil {
		t.Fatalf("parseAuthData: %v", err)
	}
	if got.count != 9 || !bytes.Equal(got.credID, credID) || !bytes.Equal(got.rpHash, rp[:]) {
		t.Fatalf("parsed = %+v", got)
	}
	if got.pub == nil || got.pub.X.Cmp(priv.PublicKey.X) != 0 || got.pub.Y.Cmp(priv.PublicKey.Y) != 0 {
		t.Fatalf("public key mismatch")
	}
	bad := append([]byte(nil), ad...)
	bad[len(bad)-1] ^= 1
	if _, err := parseAuthData(bad); err == nil {
		t.Fatalf("mutated public key accepted")
	}
}

func TestVerifyAssertion(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientData, _ := json.Marshal(map[string]any{
		"type": "webauthn.get", "challenge": "Y2hhbGxlbmdl", "origin": "https://example.test", "crossOrigin": false,
	})
	rp := sha256.Sum256([]byte("example.test"))
	authData := append(append([]byte(nil), rp[:]...), 0x01)
	var cnt [4]byte
	binary.BigEndian.PutUint32(cnt[:], 3)
	authData = append(authData, cnt[:]...)
	cdHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(append([]byte(nil), authData...), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	cred := auth.PasskeyCredential{
		ID:         b64uTest([]byte("credential-id")),
		PublicKeyX: b64uTest(priv.PublicKey.X.FillBytes(make([]byte, 32))),
		PublicKeyY: b64uTest(priv.PublicKey.Y.FillBytes(make([]byte, 32))),
		SignCount:  2,
	}
	ch := webauthnChallenge{challenge: "Y2hhbGxlbmdl", rpID: "example.test", origin: "https://example.test"}
	count, err := verifyAssertion(clientData, authData, sig, ch, cred)
	if err != nil || count != 3 {
		t.Fatalf("verify = %d %v", count, err)
	}
	for name, mutate := range map[string]func() ([]byte, []byte, webauthnChallenge){
		"wrong challenge": func() ([]byte, []byte, webauthnChallenge) {
			c := ch
			c.challenge = "b3RoZXI"
			return clientData, authData, c
		},
		"wrong origin": func() ([]byte, []byte, webauthnChallenge) {
			c := ch
			c.origin = "https://evil.test"
			return clientData, authData, c
		},
		"wrong rp": func() ([]byte, []byte, webauthnChallenge) {
			c := ch
			c.rpID = "evil.test"
			return clientData, authData, c
		},
		"missing user presence": func() ([]byte, []byte, webauthnChallenge) {
			b := append([]byte(nil), authData...)
			b[32] = 0
			return clientData, b, ch
		},
	} {
		t.Run(name, func(t *testing.T) {
			cd, ad, c := mutate()
			if _, err := verifyAssertion(cd, ad, sig, c, cred); err == nil {
				t.Fatalf("mutation accepted")
			}
		})
	}
	// A non-increasing signature counter must be rejected.
	low := cred
	low.SignCount = 3
	if _, err := verifyAssertion(clientData, authData, sig, ch, low); err == nil {
		t.Fatalf("replayed counter accepted")
	}
}

func TestWebauthnChallengeLifecycle(t *testing.T) {
	m := newWebauthnManager()
	now := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	id, ch, err := m.put(webauthnChallenge{kind: "login", rpID: "example.test", origin: "https://example.test"}, now)
	if err != nil || len(ch) != 32 || id == "" {
		t.Fatalf("put = %q %d %v", id, len(ch), err)
	}
	if _, ok := m.take(id, "register", now); ok {
		t.Fatalf("challenge accepted for wrong kind")
	}
	id, _, _ = m.put(webauthnChallenge{kind: "login"}, now)
	if _, ok := m.take(id, "login", now.Add(6*time.Minute)); ok {
		t.Fatalf("expired challenge accepted")
	}
	id, _, _ = m.put(webauthnChallenge{kind: "login"}, now)
	if _, ok := m.take(id, "login", now); !ok {
		t.Fatalf("valid challenge rejected")
	}
	if _, ok := m.take(id, "login", now); ok {
		t.Fatalf("challenge reused")
	}
}

func TestPasskeyRP(t *testing.T) {
	e := newTestEnv(t)
	r := httptest.NewRequest("GET", "https://example.test/passkeys", nil)
	r.Host = "example.test"
	rp, origin, err := e.srv.passkeyRP(r)
	if err != nil || rp != "example.test" || origin != "https://example.test" {
		t.Fatalf("https RP = %q %q %v", rp, origin, err)
	}
	r = httptest.NewRequest("GET", "http://localhost:8443/passkeys", nil)
	r.Host = "localhost:8443"
	rp, origin, err = e.srv.passkeyRP(r)
	if err != nil || rp != "localhost" || origin != "http://localhost:8443" {
		t.Fatalf("localhost RP = %q %q %v", rp, origin, err)
	}
	r = httptest.NewRequest("GET", "http://example.test/passkeys", nil)
	r.Host = "example.test"
	if _, _, err := e.srv.passkeyRP(r); err == nil {
		t.Fatalf("plain HTTP non-local host accepted")
	}
	// Trusted reverse proxy TLS is recognised only from a trusted peer.
	cfg := config.Default()
	cfg.TrustedProxies = []string{"127.0.0.1/32"}
	if err := e.srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("GET", "http://example.test/passkeys", nil)
	r.Host = "example.test"
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Forwarded-Proto", "https")
	rp, origin, err = e.srv.passkeyRP(r)
	if err != nil || rp != "example.test" || origin != "https://example.test" {
		t.Fatalf("trusted proxy RP = %q %q %v", rp, origin, err)
	}
	r.RemoteAddr = "203.0.113.5:5555"
	if _, _, err := e.srv.passkeyRP(r); err == nil {
		t.Fatalf("untrusted X-Forwarded-Proto accepted")
	}
}

func TestPasskeyStorePersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "passkeys.json")
	s := auth.NewPasskeyStore(path)
	c1 := auth.PasskeyCredential{ID: "a", PublicKeyX: "x", PublicKeyY: "y", UserHandle: "u1", Name: "first"}
	c2 := auth.PasskeyCredential{ID: "b", PublicKeyX: "x", PublicKeyY: "y", UserHandle: "u2", Name: "second"}
	if err := s.Add(c1); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(c2); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(c1); err == nil {
		t.Fatalf("duplicate credential accepted")
	}
	if len(s.List()) != 2 {
		t.Fatalf("list = %+v", s.List())
	}
	if _, ok := s.Find("a"); !ok {
		t.Fatalf("find failed")
	}
	if err := s.UpdateCounter("a", 5, time.Now()); err != nil {
		t.Fatal(err)
	}
	reload := auth.NewPasskeyStore(path)
	got, ok := reload.Find("a")
	if !ok || got.SignCount != 5 || got.Name != "first" {
		t.Fatalf("reloaded = %+v ok=%v", got, ok)
	}
	if removed, err := reload.Remove("a"); err != nil || !removed {
		t.Fatalf("first remove: removed=%v err=%v", removed, err)
	}
	if removed, err := reload.Remove("a"); err != nil || removed {
		t.Fatalf("second remove: removed=%v err=%v", removed, err)
	}
	if st, err := os.Stat(path); err == nil && runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("credential file is group/world accessible: %o", st.Mode().Perm())
	}
}

func TestCBORRejectsOversizedCollections(t *testing.T) {
	cases := map[string][]byte{
		"huge array":  {0x9b, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff},
		"huge map":    {0xbb, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff},
		"huge bytes":  {0x5b, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff},
		"deep tags":   bytes.Repeat([]byte{0xc0}, maxCBORDepth+2),
		"array short": {0x82, 0x01},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := cborDecode(data); err == nil {
				t.Fatalf("malformed CBOR accepted: %x", data)
			}
		})
	}
}

func TestWebauthnChallengeCapacity(t *testing.T) {
	m := newWebauthnManager()
	now := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	for i := 0; i < maxWebauthnItems+25; i++ {
		if _, _, err := m.put(webauthnChallenge{kind: "login", rpID: "example.test", origin: "https://example.test"}, now.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	n := len(m.items)
	m.mu.Unlock()
	if n > maxWebauthnItems {
		t.Fatalf("challenge store grew to %d, limit %d", n, maxWebauthnItems)
	}
}
