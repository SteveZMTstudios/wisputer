package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"wisputer/internal/config"
)

func netListenLocal() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }

func configForReuse(c *config.Config) *config.Config {
	cp := *c
	cp.AllowedCIDRs = append([]string(nil), c.AllowedCIDRs...)
	return &cp
}

func decodeWebStatus(t *testing.T, body []byte) WebStatus {
	t.Helper()
	env := decodeEnvelope(t, body)
	if !env.OK {
		t.Fatalf("web API error: %s", body)
	}
	var st WebStatus
	if err := json.Unmarshal(env.Data, &st); err != nil {
		t.Fatalf("decode web status: %v (%s)", err, body)
	}
	return st
}

func localDo(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://wisputer.local"+path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWebPanelSwitchAPIAndPersistence(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env.srv.StartWeb(ctx)
	st := env.srv.WebStatus()
	if !st.Enabled || !st.Running || st.Scheme != "http" {
		t.Fatalf("initial web status = %+v", st)
	}
	addr := st.Listen
	// The real listener serves the login page.
	resp, err := http.Get("http://" + addr + "/login")
	if err != nil {
		t.Fatalf("GET login on web listener: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("web listener /login = %d", resp.StatusCode)
	}

	cookies, csrf := env.login(testPassword)
	en := func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		if r.Method == "POST" {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", csrf)
		}
	}
	// Settings page shows the web service status and switch.
	page := env.do("GET", "/settings", nil, en, cookies...).Body.String()
	for _, want := range []string{"Web panel service", "running", "Turn off web panel", "wisputer web on", "id=\"web-panel\""} {
		if !strings.Contains(page, want) {
			t.Errorf("settings page missing %q", want)
		}
	}
	// GET /api/web, then turn the listener off from the API.
	raw := env.do("GET", "/api/web", nil, en, cookies...).Body.Bytes()
	if got := decodeWebStatus(t, raw); !got.Running || got.Listen != addr {
		t.Errorf("/api/web = %+v", got)
	}
	rec := env.do("POST", "/api/web/toggle", strings.NewReader(`{"enabled":false}`), en, cookies...)
	if rec.Code != 200 {
		t.Fatalf("toggle off = %d body=%s", rec.Code, rec.Body.String())
	}
	envp := decodeEnvelope(t, rec.Body.Bytes())
	if !envp.OK || !strings.Contains(string(envp.Data), "Web panel turned off") {
		t.Errorf("toggle off payload = %s", rec.Body.String())
	}
	st = env.srv.WebStatus()
	if st.Running || st.Enabled {
		t.Errorf("after toggle off status = %+v", st)
	}
	// The saved switch is on disk with private permissions.
	statePath := filepath.Join(env.paths.StateDir, "web.json")
	data, err := os.ReadFile(statePath)
	if err != nil || !strings.Contains(string(data), `"enabled":false`) {
		t.Fatalf("web.json = %q (%v)", data, err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(statePath); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("web.json mode = %v %v, want 0600", fi, err)
		}
	}
	// The old browser listener no longer accepts connections; the local TUI
	// socket still reports the state.
	deadline := time.Now().Add(2 * time.Second)
	for {
		c, err := http.Get("http://" + addr + "/login")
		if err != nil {
			break
		}
		c.Body.Close()
		if time.Now().After(deadline) {
			t.Fatalf("web listener still accepts connections after switch off")
		}
		time.Sleep(20 * time.Millisecond)
	}
	local := env.srv.LocalHandler()
	rec = localDo(local, "GET", "/api/web", "")
	if got := decodeWebStatus(t, rec.Body.Bytes()); got.Running || got.Enabled {
		t.Errorf("local /api/web after off = %+v", got)
	}
	// Toggle back on through the local API (the TUI path).
	rec = localDo(local, "POST", "/api/web/toggle", `{"enabled":true}`)
	if rec.Code != 200 {
		t.Fatalf("local toggle on = %d body=%s", rec.Code, rec.Body.String())
	}
	st = env.srv.WebStatus()
	if !st.Running || !st.Enabled || st.Listen == "" {
		t.Fatalf("after local toggle on status = %+v", st)
	}
	resp, err = http.Get("http://" + st.Listen + "/login")
	if err != nil {
		t.Fatalf("GET login after toggle on: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("login after toggle on = %d", resp.StatusCode)
	}
	// Missing enabled field and malformed JSON are rejected.
	if rec := localDo(local, "POST", "/api/web/toggle", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing enabled = %d", rec.Code)
	}
	if rec := localDo(local, "POST", "/api/web/toggle", `not-json`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad JSON = %d", rec.Code)
	}
	// Restarting the runtime from the persisted state: disable, then create a
	// fresh runtime with the same state path and confirm it stays off.
	if err := env.srv.SetWebEnabled(false); err != nil {
		t.Fatal(err)
	}
	env2 := newTestEnvAt(t, env) // same paths, fresh Server
	env2.srv.StartWeb(ctx)
	if st := env2.srv.WebStatus(); st.Enabled || st.Running {
		t.Errorf("fresh runtime ignored persisted web off: %+v", st)
	}
	if err := env2.srv.SetWebEnabled(true); err != nil {
		t.Fatal(err)
	}
	if st := env2.srv.WebStatus(); !st.Running {
		t.Errorf("re-enable after restart = %+v", st)
	}
}

func TestWebToggleFormAndCSRF(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env.srv.StartWeb(ctx)
	cookies, csrf := env.login(testPassword)

	// Without the CSRF token the switch is refused and the state is unchanged.
	rec := env.do("POST", "/settings/web/toggle", strings.NewReader("enabled=off"), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}, cookies...)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("web toggle without CSRF = %d, want 403", rec.Code)
	}
	if !env.srv.WebStatus().Running {
		t.Fatal("unauthenticated toggle stopped the web panel")
	}
	// With CSRF, the form stops the listener and returns the recovery page.
	rec = env.do("POST", "/settings/web/toggle", strings.NewReader("enabled=off"), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Web panel turned off") || !strings.Contains(rec.Body.String(), "wisputer web on") {
		t.Fatalf("web toggle off form = %d body=%.400s", rec.Code, rec.Body.String())
	}
	if st := env.srv.WebStatus(); st.Running || st.Enabled {
		t.Errorf("web status after form off = %+v", st)
	}
	// Turning it on through the form fails while disabled? The form is only
	// reachable from the browser; the API/local path covers re-enabling.
}

func TestWebStatusInSystemAPIAndBadCfg(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	// Starting with an occupied port records the error instead of killing the daemon.
	// Occupy a port, point the config at it and start the web runtime.
	busy, err := netListenLocal()
	if err != nil {
		t.Skipf("cannot allocate busy port: %v", err)
	}
	defer busy.Close()
	cfg := *env.srv.Config()
	cfg.Listen = busy.Addr().String()
	if err := env.srv.SetConfig(&cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env.srv.StartWeb(ctx)
	st := env.srv.WebStatus()
	if st.Running || st.Error == "" {
		t.Errorf("expected failed web start on busy port, status=%+v", st)
	}
	// The local TUI API still answers and can retry the start.
	local := env.srv.LocalHandler()
	rec := localDo(local, "POST", "/api/web/toggle", `{"enabled":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"web_start_failed"`) {
		t.Errorf("retry on busy port = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = localDo(local, "GET", "/api/system", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"web":{"enabled":true,"running":false`) {
		t.Errorf("system API after failed web start = %d body=%s", rec.Code, rec.Body.String())
	}
}

// newTestEnvAt builds a second Server on the same paths/state as env, as a
// daemon restart would.
func newTestEnvAt(t *testing.T, env *testEnv) *testEnv {
	t.Helper()
	cfg := configForReuse(env.srv.Config())
	srv, err := New(Options{Config: cfg, ConfigPath: env.paths.ConfigFile, Paths: env.paths, Runner: env.run, Version: "test-1.0", Now: func() time.Time { return env.now }})
	if err != nil {
		t.Fatal(err)
	}
	srv.Ctl = env.srv.Ctl
	out := &testEnv{t: t, srv: srv, run: env.run, root: env.root, home: env.home, paths: env.paths, now: env.now}
	t.Cleanup(func() { srv.Close() })
	out.handler = srv.Handler()
	return out
}
