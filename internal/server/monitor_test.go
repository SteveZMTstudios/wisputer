package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func jsonRequest(t *testing.T, env *testEnv, method, path, body string, cookies []*http.Cookie, csrf string, mod func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	return env.do(method, path, strings.NewReader(body), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if mod != nil {
			mod(r)
		}
	}, cookies...)
}

func TestPrefsPersistenceAndLanguage(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)

	// Unauthenticated JSON access is refused.
	rec := env.do("GET", "/api/prefs", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth prefs = %d", rec.Code)
	}
	// The local Unix-socket API can read and set the preference without cookies.
	local := env.srv.LocalHandler()
	rec = httptest.NewRecorder()
	local.ServeHTTP(rec, httptest.NewRequest("GET", "http://local/api/prefs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("local GET prefs = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	lreq := httptest.NewRequest("POST", "http://local/api/prefs", strings.NewReader(`{"lang":"zh"}`))
	lreq.Header.Set("Content-Type", "application/json")
	local.ServeHTTP(rec, lreq)
	if rec.Code != http.StatusOK || !decodeEnvelope(t, rec.Body.Bytes()).OK {
		t.Fatalf("local POST prefs = %d body=%s", rec.Code, rec.Body.String())
	}
	// Saved preference is on disk 0600 and returned by the API.
	info, err := os.Stat(filepath.Join(env.paths.StateDir, "ui.json"))
	if err != nil {
		t.Fatalf("ui.json: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Errorf("ui.json mode = %o, want 0600", info.Mode().Perm())
	}
	rec = env.do("GET", "/api/prefs", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lang":"zh"`) {
		t.Fatalf("prefs = %d body=%s", rec.Code, rec.Body.String())
	}
	// A browser with no language cookie now sees the persisted choice even if
	// Accept-Language asks for English.
	rec = env.do("GET", "/login", nil, func(r *http.Request) { r.Header.Set("Accept-Language", "en-US") })
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "登录") {
		t.Fatalf("persisted language not applied to login page: %d", rec.Code)
	}
	// The web language switch updates the persisted preference too.
	rec = env.do("GET", "/lang/en?next=/login", nil, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("lang switch = %d", rec.Code)
	}
	rec = env.do("GET", "/login", nil, func(r *http.Request) { r.Header.Set("Accept-Language", "zh-CN") })
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Pair this browser") {
		t.Fatalf("web language switch not persisted: %d", rec.Code)
	}
	// Invalid language is rejected through the JSON API.
	rec = jsonRequest(t, env, "POST", "/api/prefs", `{"lang":"fr"}`, cookies, csrf, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid lang = %d body=%s", rec.Code, rec.Body.String())
	}
	// JSON API requires CSRF on the web handler.
	rec = jsonRequest(t, env, "POST", "/api/prefs", `{"lang":"zh"}`, cookies, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("web POST prefs without CSRF = %d, want 403", rec.Code)
	}
}

func writeProcFixture(t *testing.T, root string, pid int, uid int, name, cmd string) {
	t.Helper()
	proc := filepath.Join(root, "proc")
	etc := filepath.Join(root, "etc")
	dir := filepath.Join(proc, "12345")
	for _, d := range []string{dir, etc} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(proc, "uptime"), "500.0 400.0\n")
	mustWrite(filepath.Join(proc, "loadavg"), "0.10 0.20 0.30 1/10 99\n")
	mustWrite(filepath.Join(proc, "meminfo"), "MemTotal: 400000 kB\nMemAvailable: 100000 kB\n")
	mustWrite(filepath.Join(etc, "passwd"), "root:x:0:0:root:/root:/bin/sh\nsteve:x:1000:1000::/home/steve:/bin/sh\n")
	stat := "12345 (" + name + ") S 1 1 1 0 -1 0 0 0 0 0 10 10 0 0 20 0 1 0 100 0 10\n"
	mustWrite(filepath.Join(dir, "stat"), stat)
	mustWrite(filepath.Join(dir, "status"), "Uid:\t"+itoaTest(uid)+"\t"+itoaTest(uid)+"\t"+itoaTest(uid)+"\t"+itoaTest(uid)+"\nVmRSS:\t 2048 kB\nThreads:\t1\n")
	mustWrite(filepath.Join(dir, "cmdline"), strings.ReplaceAll(cmd, " ", "\x00")+"\x00")
	_ = pid
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestProcessAPIAndSignalPaths(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	// Replace the collector roots with a synthetic procfs entry whose owner is
	// root (so signalling needs the device password even on the test host).
	root := t.TempDir()
	writeProcFixture(t, root, 12345, 0, "fake-root", "/usr/bin/fake --flag")
	env.srv.Sys.Proc = filepath.Join(root, "proc")
	env.srv.Sys.Etc = filepath.Join(root, "etc")

	rec := env.do("GET", "/api/procs", nil, nil, cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("procs = %d body=%s", rec.Code, rec.Body.String())
	}
	var procsEnv struct {
		OK   bool `json:"ok"`
		Data struct {
			Total     int `json:"total"`
			Processes []struct {
				PID     int    `json:"pid"`
				User    string `json:"user"`
				Command string `json:"command"`
			} `json:"processes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &procsEnv); err != nil {
		t.Fatal(err)
	}
	if len(procsEnv.Data.Processes) != 1 || procsEnv.Data.Processes[0].PID != 12345 ||
		procsEnv.Data.Processes[0].User != "root" || procsEnv.Data.Processes[0].Command != "/usr/bin/fake --flag" {
		t.Fatalf("procs payload = %s", rec.Body.String())
	}

	// Invalid/forbidden targets and signals are rejected without invoking sudo.
	for _, tc := range []struct{ path, body string }{
		{"/api/procs/1/signal", `{"signal":"term"}`},
		{"/api/procs/12345/signal", `{"signal":"bogus"}`},
		{"/api/procs/0/signal", `{"signal":"term"}`},
	} {
		rec = jsonRequest(t, env, "POST", tc.path, tc.body, cookies, csrf, nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST %s %s = %d body=%s, want 400", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
	// No password: the API returns reauth_required so the TUI/Web can prompt.
	rec = jsonRequest(t, env, "POST", "/api/procs/12345/signal", `{"signal":"term"}`, cookies, csrf, nil)
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec.Body.Bytes()).Error.Code != "reauth_required" {
		t.Fatalf("no-password signal = %d body=%s", rec.Code, rec.Body.String())
	}
	if env.run.count("kill -s TERM 12345") != 0 {
		t.Fatalf("kill ran without a password")
	}
	// Wrong password is refused and does not run kill.
	rec = jsonRequest(t, env, "POST", "/api/procs/12345/signal", `{"signal":"term","password":"wrong"}`, cookies, csrf, nil)
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec.Body.Bytes()).Error.Code != "wrong_password" {
		t.Fatalf("wrong-password signal = %d body=%s", rec.Code, rec.Body.String())
	}
	// Correct password verifies with sudo, runs sudo -n kill, then clears sudo.
	rec = jsonRequest(t, env, "POST", "/api/procs/12345/signal", `{"signal":"kill","password":"`+testPassword+`"}`, cookies, csrf, nil)
	if rec.Code != http.StatusOK || !decodeEnvelope(t, rec.Body.Bytes()).OK {
		t.Fatalf("signal = %d body=%s", rec.Code, rec.Body.String())
	}
	if env.run.count("kill -s KILL 12345") != 1 {
		t.Errorf("kill command not run via sudo; calls: %+v", env.run.calls)
	}
	if env.run.count("-K") == 0 {
		t.Errorf("sudo timestamp was not cleared")
	}
	// The page renders live rows through the same collector.
	rec = env.do("GET", "/processes", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "12345") || !strings.Contains(rec.Body.String(), "/usr/bin/fake --flag") {
		t.Fatalf("processes page = %d body=%s", rec.Code, rec.Body.String())
	}
	// Form endpoint requires CSRF and renders a reauth modal on missing password.
	rec = env.do("POST", "/processes/signal", strings.NewReader("pid=12345&signal=term&back=%2Fprocesses"), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("HX-Request", "true")
	}, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "reauth-password") || !strings.Contains(rec.Body.String(), "12345") {
		t.Fatalf("process reauth modal = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestServicesAPIFlowAndPage(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)

	rec := env.do("GET", "/api/services", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ssh.service"`) ||
		!strings.Contains(rec.Body.String(), `"gh0st.service"`) {
		t.Fatalf("services API = %d body=%s", rec.Code, rec.Body.String())
	}
	// System unit without password: reauth_required, no systemctl call.
	rec = jsonRequest(t, env, "POST", "/api/services/action", `{"scope":"system","unit":"ssh.service","action":"stop"}`, cookies, csrf, nil)
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec.Body.Bytes()).Error.Code != "reauth_required" {
		t.Fatalf("no-password system service = %d body=%s", rec.Code, rec.Body.String())
	}
	if env.run.count("stop ssh.service") != 0 {
		t.Fatalf("systemctl ran without a password")
	}
	// Wrong password.
	rec = jsonRequest(t, env, "POST", "/api/services/action", `{"scope":"system","unit":"ssh.service","action":"stop","password":"wrong"}`, cookies, csrf, nil)
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec.Body.Bytes()).Error.Code != "wrong_password" {
		t.Fatalf("wrong-password service = %d body=%s", rec.Code, rec.Body.String())
	}
	// Correct password runs sudo -n systemctl and clears sudo afterwards.
	rec = jsonRequest(t, env, "POST", "/api/services/action", `{"scope":"system","unit":"ssh.service","action":"restart","password":"`+testPassword+`"}`, cookies, csrf, nil)
	if rec.Code != http.StatusOK || !decodeEnvelope(t, rec.Body.Bytes()).OK {
		t.Fatalf("service restart = %d body=%s", rec.Code, rec.Body.String())
	}
	if env.run.count("--no-pager --no-ask-password restart ssh.service") != 1 {
		t.Errorf("systemctl restart not called via sudo; calls: %+v", env.run.calls)
	}
	if env.run.count("-K") == 0 {
		t.Errorf("sudo timestamp not cleared")
	}
	// User unit runs directly as the device user without a password.
	rec = jsonRequest(t, env, "POST", "/api/services/action", `{"scope":"user","unit":"gh0st.service","action":"start"}`, cookies, csrf, nil)
	if rec.Code != http.StatusOK || !decodeEnvelope(t, rec.Body.Bytes()).OK {
		t.Fatalf("user service start = %d body=%s", rec.Code, rec.Body.String())
	}
	if env.run.count("--no-pager --no-ask-password --user start gh0st.service") != 1 {
		t.Errorf("user systemctl start not called; calls: %+v", env.run.calls)
	}
	// Invalid inputs are refused before any command.
	for _, body := range []string{
		`{"scope":"nope","unit":"ssh.service","action":"stop"}`,
		`{"scope":"system","unit":"../evil.service","action":"stop"}`,
		`{"scope":"system","unit":"ssh.service","action":"mask"}`,
		`{"scope":"system","unit":"ssh.target","action":"start"}`,
	} {
		rec = jsonRequest(t, env, "POST", "/api/services/action", body, cookies, csrf, nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("invalid service action %s = %d body=%s, want 400", body, rec.Code, rec.Body.String())
		}
	}
	// Services page and fragment render.
	rec = env.do("GET", "/services", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ssh.service") || !strings.Contains(rec.Body.String(), "OpenSSH server") {
		t.Fatalf("services page = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do("GET", "/services/fragment?scope=system&q=ssh", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ssh.service") || strings.Contains(rec.Body.String(), "gh0st.service") {
		t.Fatalf("services fragment = %d body=%s", rec.Code, rec.Body.String())
	}
	// Form action without password renders the shared reauth modal on HTMX.
	rec = env.do("POST", "/services/action", strings.NewReader("scope=system&unit=ssh.service&action=restart&back=%2Fservices"), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("HX-Request", "true")
	}, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "reauth-password") || !strings.Contains(rec.Body.String(), "ssh.service") {
		t.Fatalf("service reauth modal = %d body=%s", rec.Code, rec.Body.String())
	}
}
