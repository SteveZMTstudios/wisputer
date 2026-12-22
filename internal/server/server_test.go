package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

var csrfRe = regexp.MustCompile(`name="csrf-token" content="([^"]+)"`)

type fakeRunner struct {
	mu    sync.Mutex
	calls []runner.Request
}

func (f *fakeRunner) Run(ctx context.Context, req runner.Request) runner.Result {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
	switch filepath.Base(req.Path) {
	case "journalctl":
		return runner.Result{Stdout: []byte("2026-12-22T01:02:03+0000 cardputer wisputer: line one\n")}
	}
	return runner.Result{}
}

type testEnv struct {
	t       *testing.T
	srv     *Server
	paths   gh0st.Paths
	root    string
	run     *fakeRunner
	handler http.Handler
	now     time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home", "user")
	ours := filepath.Join(root, "usr/share/gh0st/applications")
	stock := filepath.Join(root, "usr/share/APPLaunch/applications")
	iconRoot := filepath.Join(root, "usr/share/APPLaunch")
	for _, d := range []string{home, ours, stock, filepath.Join(iconRoot, "share/images"),
		filepath.Join(home, ".config/gh0st"), filepath.Join(home, ".config/cardputerzero"),
		filepath.Join(home, ".local/state/gh0st"), filepath.Join(root, "store"), filepath.Join(root, "update"),
		filepath.Join(root, "dpkg-info"), filepath.Join(root, "cgroup"), filepath.Join(root, "state"), filepath.Join(root, "run")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(stock, "zero-weather.desktop"), "[Desktop Entry]\nType=Application\nName=Zero Weather\nComment=Forecast\nExec=/usr/share/APPLaunch/bin/zero-weather\nIcon=share/images/zero-weather.png\nX-Gh0st-Permissions=network;camera\n")
	write(filepath.Join(stock, "zerodesk.desktop"), "[Desktop Entry]\nType=Application\nName=ZeroDesk\nComment=Remote desktop\nExec=/usr/share/APPLaunch/bin/zerodesk\nIcon=share/images/zerodesk.png\n")
	write(filepath.Join(ours, "settings.desktop"), "[Desktop Entry]\nType=Application\nName=Settings\nExec=/usr/bin/gh0st-settings\nIcon=gh0st:settings\n")
	write(filepath.Join(home, ".config/gh0st/settings.json"), "{\"gh0st\":{\"store\":{\"mirror\":\"china\"}}}\n")
	write(filepath.Join(home, ".config/cardputerzero/config.json"), "{\"keep_me\":[1,2,3]}\n")
	write(filepath.Join(home, ".local/state/gh0st/pinned"), "zerodesk.desktop\n")
	write(filepath.Join(root, "store/catalog"), "gh0st-store 1\ndate 1700000000\nexpires 1800000000\nabout aaaa 0\nicons bbbb 0\n"+
		"app\tacidzero\t1.2.0\t1000\t"+strings.Repeat("a", 64)+"\tGames\tservice,network\tAcid Zero\tA game\tAlice\tMIT\thttps://example.invalid/a.deb\thttps://example.invalid/a.deb\tACID\tacidzero.desktop\n")
	write(filepath.Join(root, "store/state"), "refreshed=1700000100\nended=1700000200\nop=refresh\noutcome=ok\n")
	write(filepath.Join(root, "dpkg-status"), "Package: dpkg\nStatus: install ok installed\nPriority: required\nInstalled-Size: 100\nVersion: 1.22\nArchitecture: arm64\nEssential: yes\nDescription: package manager\n\nPackage: zerodesk\nStatus: install ok installed\nPriority: optional\nInstalled-Size: 250\nVersion: 0.1.0\nArchitecture: arm64\nDescription: remote tool\n")
	write(filepath.Join(root, "update/state"), "checked=1700000000\noutcome=ok\nchannel=stable\ngrow=0\ninstalled=0\ninstalled_count=0\nrestart=\n")
	paths := gh0st.DefaultPaths()
	paths.Home = home
	paths.AppsOurs = ours
	paths.AppsStock = stock
	paths.IconRoot = iconRoot
	paths.Terminal = filepath.Join(root, "usr/bin/gh0st-term")
	paths.TryExecDirs = []string{filepath.Join(root, "usr/bin")}
	paths.Settings = filepath.Join(home, ".config/gh0st/settings.json")
	paths.Config = filepath.Join(home, ".config/cardputerzero/config.json")
	paths.ConfigLock = filepath.Join(home, ".config/cardputerzero/config.json.lock")
	paths.Pins = filepath.Join(home, ".local/state/gh0st/pinned")
	paths.Bridges = filepath.Join(home, ".config/systemd/user/APPLaunch.service.d")
	paths.StoreDir = filepath.Join(root, "store")
	paths.UpdateDir = filepath.Join(root, "update")
	paths.DpkgStatus = filepath.Join(root, "dpkg-status")
	paths.DpkgInfo = filepath.Join(root, "dpkg-info")
	paths.CgroupRoot = filepath.Join(root, "cgroup")
	paths.StateDir = filepath.Join(root, "state")
	paths.RuntimeDir = filepath.Join(root, "run")
	paths.ConfigFile = filepath.Join(home, ".config/wisputer/config.json")
	paths.Journalctl = filepath.Join(root, "usr/bin/journalctl")
	paths.Gh0stBin = filepath.Join(root, "usr/bin/gh0st")
	write(paths.Gh0stBin, "#!/bin/sh\nexit 0\n")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	fr := &fakeRunner{}
	cfg := config.Default()
	cfg.Listen = "127.0.0.1:0"
	cfg.LanOnly = false
	cfg.TLS.Enabled = false
	cfg.Session.IdleMinutes = 30
	cfg.Session.AbsoluteHours = 12
	srv, err := New(Options{Config: cfg, ConfigPath: paths.ConfigFile, Paths: paths, Runner: fr, Version: "test-0.2.0", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	env := &testEnv{t: t, srv: srv, paths: paths, root: root, run: fr, handler: srv.Handler(), now: now}
	t.Cleanup(func() { srv.Close() })
	return env
}

func (e *testEnv) do(method, path, body string, cookies []*http.Cookie, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://cardputer.lan"+path, strings.NewReader(body))
	req.RemoteAddr = "192.168.1.50:5555"
	if mod != nil {
		mod(req)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) session() ([]*http.Cookie, string) {
	e.t.Helper()
	rec := e.do("GET", "/", "", nil, nil)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("GET / = %d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		e.t.Fatal("no auto session cookie")
	}
	m := csrfRe.FindStringSubmatch(rec.Body.String())
	if m == nil {
		e.t.Fatal("no csrf token in page")
	}
	return cookies, m[1]
}

func (e *testEnv) postForm(path string, form url.Values, cookies []*http.Cookie, csrf string, mod func(*http.Request)) *httptest.ResponseRecorder {
	form.Set("_csrf", csrf)
	return e.do("POST", path, form.Encode(), cookies, func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if mod != nil {
			mod(r)
		}
	})
}

func (e *testEnv) postJSON(path, body string, cookies []*http.Cookie, csrf string) *httptest.ResponseRecorder {
	return e.do("POST", path, body, cookies, func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
	})
}

func TestPagesRenderWithoutPassword(t *testing.T) {
	env := newTestEnv(t)
	cookies, _ := env.session()
	for _, path := range []string{"/", "/apps", "/apps/zero-weather", "/store", "/store/acidzero", "/packages", "/logs", "/processes", "/terminal", "/settings"} {
		rec := env.do("GET", path, "", cookies, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d body=%.300s", path, rec.Code, rec.Body.String())
			continue
		}
		body := rec.Body.String()
		if strings.Contains(body, `type="password"`) {
			t.Errorf("GET %s renders a password field", path)
		}
		if strings.Contains(body, "template error") {
			t.Errorf("GET %s template error", path)
		}
	}
	// No login page and no password API.
	if rec := env.do("GET", "/login", "", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("GET /login = %d, want 404", rec.Code)
	}
	if rec := env.do("POST", "/api/admin-password", `{}`, cookies, func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }); rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/admin-password = %d, want 404", rec.Code)
	}
	// Static assets and security headers.
	rec := env.do("GET", "/static/app.js", "", nil, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("static/security = %d", rec.Code)
	}
}

func TestCSRFAndSameOrigin(t *testing.T) {
	env := newTestEnv(t)
	cookies, csrf := env.session()
	// Missing CSRF is refused.
	rec := env.postForm("/apps/zero-weather/action", url.Values{"action": {"background"}, "value": {"on"}, "back": {"/apps/zero-weather"}}, cookies, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST without CSRF = %d, want 403", rec.Code)
	}
	// Cross-site Origin is refused even with a valid token.
	rec = env.postForm("/apps/zero-weather/action", url.Values{"action": {"background"}, "value": {"on"}}, cookies, csrf, func(r *http.Request) {
		r.Header.Set("Origin", "http://evil.example")
	})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d, want 403", rec.Code)
	}
	// Valid same-origin form post succeeds and writes only the user config file.
	rec = env.postForm("/apps/zero-weather/action", url.Values{"action": {"background"}, "value": {"on"}, "back": {"/apps/zero-weather"}}, cookies, csrf, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("valid app action = %d body=%s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(env.paths.Config)
	if err != nil || !strings.Contains(string(data), "background") {
		t.Errorf("config after action = %s err=%v", data, err)
	}
}

func TestPrivilegedActionsRefusedWithoutPassword(t *testing.T) {
	env := newTestEnv(t)
	cookies, csrf := env.session()
	for _, tc := range []struct{ stem, action, value string }{
		{"zero-weather", "isolation", "off"},
		{"zero-weather", "nettools", "on"},
		{"zero-weather", "root", "always"},
		{"zero-weather", "open", ""},
		{"zero-weather", "stop", ""},
	} {
		body := `{"action":"` + tc.action + `","value":"` + tc.value + `"}`
		rec := env.postJSON("/api/apps/"+tc.stem+"/action", body, cookies, csrf)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "system_auth_required") {
			t.Errorf("%s %s = %d body=%s, want 403 system_auth_required", tc.stem, tc.action, rec.Code, rec.Body.String())
		}
	}
	// Store, packages and service actions are read-only and have no action APIs.
	for _, path := range []string{"/api/store/action", "/api/packages/remove", "/api/system/update/action", "/api/services/action"} {
		rec := env.postJSON(path, `{}`, cookies, csrf)
		if rec.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rec.Code)
		}
	}
	// No privileged executables were called.
	env.run.mu.Lock()
	defer env.run.mu.Unlock()
	for _, c := range env.run.calls {
		base := filepath.Base(c.Path)
		if base != "journalctl" {
			t.Errorf("unexpected external command: %s %v", c.Path, c.Args)
		}
	}
}

func TestPrefsLanguageAndProcessAPI(t *testing.T) {
	env := newTestEnv(t)
	cookies, csrf := env.session()
	// Language preference saves via JSON API and applies to pages without a cookie.
	rec := env.postJSON("/api/prefs", `{"lang":"en"}`, cookies, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST prefs = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do("GET", "/settings", "", cookies, nil)
	if !strings.Contains(rec.Body.String(), "Web panel service") {
		t.Errorf("English preference not rendered")
	}
	// The language switch persists and is 0600.
	rec = env.do("GET", "/lang/zh?next=/settings", "", nil, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("lang switch = %d", rec.Code)
	}
	info, err := os.Stat(filepath.Join(env.paths.StateDir, "ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Errorf("ui.json mode = %o", info.Mode().Perm())
	}
	// Local API works without browser cookies.
	rec = httptest.NewRecorder()
	env.srv.LocalHandler().ServeHTTP(rec, httptest.NewRequest("GET", "http://local/api/prefs", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lang":"zh"`) {
		t.Errorf("local prefs = %d body=%s", rec.Code, rec.Body.String())
	}
	// Process list from the host /proc or an empty Windows snapshot.
	rec = env.do("GET", "/api/procs", "", cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/procs = %d body=%s", rec.Code, rec.Body.String())
	}
	var envl struct {
		OK   bool `json:"ok"`
		Data struct {
			Processes []struct {
				PID int `json:"pid"`
			} `json:"processes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envl); err != nil || !envl.OK {
		t.Errorf("procs payload = %s err=%v", rec.Body.String(), err)
	}
	// PID 1 is refused without doing anything.
	rec = env.postJSON("/api/procs/1/signal", `{"signal":"term"}`, cookies, csrf)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("signal pid 1 = %d body=%s", rec.Code, rec.Body.String())
	}
	// Unknown process is 404.
	rec = env.postJSON("/api/procs/9999999/signal", `{"signal":"term"}`, cookies, csrf)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("signal unknown pid = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWebPanelTogglePersists(t *testing.T) {
	env := newTestEnv(t)
	cookies, csrf := env.session()
	rec := env.postJSON("/api/web/toggle", `{"enabled":false}`, cookies, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("web off = %d body=%s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(env.paths.StateDir, "web.json"))
	if err != nil || !strings.Contains(string(data), "false") {
		t.Errorf("web.json = %s err=%v", data, err)
	}
	// Form toggle while off returns the recovery page; TUI/local API remains.
	rec = env.postForm("/settings/web/toggle", url.Values{"enabled": {"on"}}, cookies, csrf, nil)
	if rec.Code != http.StatusSeeOther {
		t.Errorf("web on = %d body=%.200s", rec.Code, rec.Body.String())
	}
}

func TestLogsUsesJournalctlReadOnly(t *testing.T) {
	env := newTestEnv(t)
	cookies, _ := env.session()
	rec := env.do("GET", "/logs?source=user", "", cookies, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "line one") {
		t.Fatalf("GET /logs = %d body=%.300s", rec.Code, rec.Body.String())
	}
	env.run.mu.Lock()
	defer env.run.mu.Unlock()
	for _, c := range env.run.calls {
		if filepath.Base(c.Path) != "journalctl" {
			t.Errorf("unexpected command for logs: %s %v", c.Path, c.Args)
		}
	}
}
