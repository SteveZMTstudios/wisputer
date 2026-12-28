package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWebcamStreamTokenAuthAndRotation(t *testing.T) {
	env := newTestEnv(t)
	tok, err := env.srv.webcamStreamToken()
	if err != nil {
		t.Fatalf("webcamStreamToken: %v", err)
	}
	if len(tok) != 48 || strings.Trim(tok, "0123456789abcdef") != "" {
		t.Fatalf("unexpected token format: %q", tok)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(env.paths.StateDir, "webcam.json"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("webcam.json mode = %v err=%v, want 0600", fi, err)
		}
	}

	// Without a session, missing/wrong tokens are rejected.
	if rec := env.do("GET", "/webcam/stream", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no auth stream = %d, want 401", rec.Code)
	}
	if rec := env.do("GET", "/webcam/stream?token=wrong", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("bad token stream = %d, want 401", rec.Code)
	}
	// A valid token passes auth and reaches the camera handler (no camera in
	// the test host, so it answers with a service error instead of 401).
	rec := env.do("GET", "/webcam/stream?token="+url.QueryEscape(tok), nil, nil)
	if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
		t.Errorf("valid token stream = %d, want authorized", rec.Code)
	}

	cookies, csrf := env.login(testPassword)
	rec = env.do("POST", "/webcam/token/rotate", strings.NewReader(url.Values{"_csrf": {csrf}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("rotate token = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := env.do("GET", "/webcam/stream?token="+url.QueryEscape(tok), nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("old token after rotate = %d, want 401", rec.Code)
	}
	newTok, err := env.srv.webcamStreamToken()
	if err != nil || newTok == tok || len(newTok) != 48 {
		t.Errorf("rotated token = %q err=%v", newTok, err)
	}
	if rec := env.do("GET", "/webcam/stream?token="+url.QueryEscape(newTok), nil, nil); rec.Code == http.StatusUnauthorized {
		t.Errorf("new token rejected after rotate: %d", rec.Code)
	}
}
