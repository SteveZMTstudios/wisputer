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
