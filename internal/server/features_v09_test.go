package server

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wisputer/internal/config"
)

func TestClientIPTrustedProxies(t *testing.T) {
	e := newTestEnv(t)

	// Without trusted_proxies, X-Forwarded-For must be ignored.
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "203.0.113.5:12345"
	req.Header.Set("X-Forwarded-For", "192.168.1.10")
	if got := e.srv.clientIP(req).String(); got != "203.0.113.5" {
		t.Fatalf("untrusted proxy accepted XFF: got %s, want 203.0.113.5", got)
	}

	// Enable loopback reverse proxy.
	cfg2 := config.Default()
	cfg2.TrustedProxies = []string{"127.0.0.1/32"}
	if err := e.srv.SetConfig(cfg2); err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest("GET", "/", nil)
	req2.RemoteAddr = "127.0.0.1:5555"
	req2.Header.Set("X-Forwarded-For", "198.51.100.7, 127.0.0.1")
	if got := e.srv.clientIP(req2).String(); got != "198.51.100.7" {
		t.Fatalf("trusted proxy XFF: got %s, want 198.51.100.7", got)
	}

	// Direct connection from non-proxy must still ignore spoofed XFF.
	req3 := httptest.NewRequest("GET", "/", nil)
	req3.RemoteAddr = "198.51.100.99:4444"
	req3.Header.Set("X-Forwarded-For", "10.0.0.1")
	if got := e.srv.clientIP(req3).String(); got != "198.51.100.99" {
		t.Fatalf("non-proxy spoofed XFF: got %s, want 198.51.100.99", got)
	}
}

func TestFileArchiveAndPreview(t *testing.T) {
	e := newTestEnv(t)
	dir := filepath.Join(e.srv.P.Home, "album")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icon.svg"), []byte("<svg></svg>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cookies, _ := e.login("")

	// Streaming ZIP archive.
	rec := e.do("GET", "/files/archive?path="+url.QueryEscape(dir), nil, nil, cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("archive Content-Type = %q, want application/zip", ct)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	found := false
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "note.txt") {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			if string(b) == "hello archive" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("note.txt missing from zip archive")
	}

	// SVG preview must carry CSP sandbox.
	svgPath := filepath.Join(dir, "icon.svg")
	prec := e.do("GET", "/files/preview?path="+url.QueryEscape(svgPath), nil, nil, cookies...)
	if prec.Code != http.StatusOK {
		t.Fatalf("preview status = %d", prec.Code)
	}
	if csp := prec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("preview missing CSP sandbox header: %q", csp)
	}
}

func TestTrustedProxyHTTPS(t *testing.T) {
	e := newTestEnv(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	req := httptest.NewRequest("GET", "http://example.test/", nil)
	req.RemoteAddr = "203.0.113.5:1234"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	e.srv.securityHeaders(next).ServeHTTP(rec, req)
	if rec.Header().Get("Strict-Transport-Security") != "" {
		t.Error("untrusted X-Forwarded-Proto enabled HSTS")
	}
	rec = httptest.NewRecorder()
	e.srv.setSessionCookie(rec, req, "tok", 60)
	if strings.Contains(rec.Header().Get("Set-Cookie"), "Secure") {
		t.Error("untrusted X-Forwarded-Proto set Secure cookie")
	}

	cfg := config.Default()
	cfg.TrustedProxies = []string{"127.0.0.1/32"}
	if err := e.srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "127.0.0.1:5555"
	rec = httptest.NewRecorder()
	e.srv.securityHeaders(next).ServeHTTP(rec, req)
	if rec.Header().Get("Strict-Transport-Security") == "" {
		t.Error("trusted proxy HTTPS did not enable HSTS")
	}
	rec = httptest.NewRecorder()
	e.srv.setSessionCookie(rec, req, "tok", 60)
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "Secure") {
		t.Error("trusted proxy HTTPS did not set Secure cookie")
	}
	if !e.srv.requestIsHTTPS(req) {
		t.Error("trusted proxy HTTPS not detected")
	}
}

func TestMaxBodyKBConfig(t *testing.T) {
	e := newTestEnv(t)
	cfg := config.Default()
	cfg.Limits.MaxBodyKB = 1
	if err := e.srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := e.srv.maxBodyBytes(); got != 1024 {
		t.Fatalf("maxBodyBytes = %d, want 1024", got)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/prefs", strings.NewReader(`{"lang":"`+strings.Repeat("x", 2048)+`"}`))
	req.Header.Set("Content-Type", "application/json")
	var dst map[string]string
	if e.srv.decodeJSONBody(rec, req, &dst) {
		t.Fatal("oversized JSON body accepted")
	}
}

func TestFileLinksEscapeQueryValues(t *testing.T) {
	e := newTestEnv(t)
	name := "a+b#c&d.txt"
	full := filepath.Join(e.home, name)
	if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cookies, _ := e.login("")
	rec := e.do("GET", "/files?path="+url.QueryEscape(e.home), nil, nil, cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("files page = %d", rec.Code)
	}
	body := rec.Body.String()
	want := "/files/download?path=" + url.QueryEscape(full)
	if !strings.Contains(body, want) {
		t.Fatalf("download link not query-escaped; want %q in page", want)
	}
	if strings.Contains(body, "/files/download?path="+full) {
		t.Fatal("raw file path leaked into href query")
	}
}

func TestLargeFileSaveRoundTrip(t *testing.T) {
	e := newTestEnv(t)
	path := filepath.Join(e.home, "large.txt")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	cookies, csrf := e.login(testPassword)
	content := strings.Repeat("line with some UTF-8 text\n", 12000) // > 256 KB encoded body
	form := url.Values{"_csrf": {csrf}, "path": {path}, "content": {content}}
	rec := e.do("POST", "/files/save", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}, cookies...)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("large file save status = %d body=%s", rec.Code, rec.Body.String()[:min(rec.Body.Len(), 300)])
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Fatalf("saved content mismatch: got %d bytes want %d", len(got), len(content))
	}
}

func TestPasskeyOptionsRateLimit(t *testing.T) {
	e := newTestEnv(t)
	for i := 0; i < 21; i++ {
		rec := e.do("POST", "/passkeys/login/options", strings.NewReader("{}"), func(r *http.Request) {
			r.Host = "localhost"
			r.Header.Set("Content-Type", "application/json")
		})
		if i < 20 && rec.Code != http.StatusOK {
			t.Fatalf("options request %d = %d", i, rec.Code)
		}
		if i == 20 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("21st options request = %d, want 429", rec.Code)
		}
	}
}
