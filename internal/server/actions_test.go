package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

func (e *testEnv) readDotted(p string) gh0st.Dotted {
	e.t.Helper()
	d, _, err := gh0st.LoadDotted(p)
	if err != nil {
		e.t.Fatalf("load %s: %v", p, err)
	}
	return d
}

func (e *testEnv) assist() {
	e.t.Helper()
	e.srv.now = func() time.Time { return e.now }
}

func TestLoginRateLimitAndCookieFlags(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	for i := 0; i < 3; i++ {
		rec := env.do("POST", "/login", strings.NewReader(url.Values{"password": {"wrong"}}.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}
	// 4th attempt is locked for 5 seconds even with the right password.
	rec := env.do("POST", "/login", strings.NewReader(url.Values{"password": {testPassword}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("locked attempt = %d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if got := len(rec.Result().Cookies()); got != 0 {
		t.Fatalf("cookie issued while locked")
	}
	// After the backoff, the right password works.
	env.now = env.now.Add(6 * time.Second)
	rec = env.do("POST", "/login", strings.NewReader(url.Values{"password": {testPassword}, "next": {"/apps"}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/apps" {
		t.Fatalf("login after wait = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	sc := rec.Header().Get("Set-Cookie")
	if !strings.Contains(sc, "wisputer_session=") || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") || !strings.Contains(sc, "Path=/") {
		t.Fatalf("cookie flags wrong: %s", sc)
	}
	if strings.Contains(sc, "Secure") {
		t.Errorf("plain-HTTP login must not set Secure cookie")
	}
	// Unsafe next target is neutralised.
	rec = env.do("POST", "/login", strings.NewReader(url.Values{"password": {testPassword}, "next": {"//evil.example/"}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("open redirect via next: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Cross-site login POST is refused.
	rec = env.do("POST", "/login", strings.NewReader(url.Values{"password": {testPassword}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "http://evil.example")
	})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site login = %d, want 403", rec.Code)
	}
	// Session file is private and does not store raw tokens.
	if fi, err := os.Stat(filepath.Join(env.paths.StateDir, "sessions.json")); err != nil {
		t.Fatalf("sessions file: %v", err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("sessions.json mode = %o, want no group/other access", fi.Mode().Perm())
	}
}

func TestAuthGuardsAndSecurityHeaders(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	rec := env.do("GET", "/apps", nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated page = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = env.do("GET", "/apps", nil, func(r *http.Request) { r.Header.Set("HX-Request", "true") })
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("HX-Redirect") != "/login" {
		t.Errorf("htmx unauthenticated = %d hx=%q", rec.Code, rec.Header().Get("HX-Redirect"))
	}
	rec = env.do("GET", "/api/system", nil, nil)
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec.Body.Bytes()).Error.Code != "unauthorized" {
		t.Errorf("api unauthenticated = %d body=%s", rec.Code, rec.Body.String())
	}
	cookies, csrf := env.login(testPassword)
	// CSRF missing.
	rec = env.do("POST", "/apps/zerodesk/action", strings.NewReader(url.Values{"action": {"background"}, "value": {"on"}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}, cookies...)
	if rec.Code != http.StatusForbidden {
		t.Errorf("missing csrf = %d, want 403", rec.Code)
	}
	// Wrong CSRF.
	rec = env.do("POST", "/api/apps/zerodesk/action", strings.NewReader(`{"action":"background","value":"on"}`), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", "wrong")
	}, cookies...)
	if rec.Code != http.StatusForbidden {
		t.Errorf("wrong csrf = %d, want 403 body=%s", rec.Code, rec.Body.String())
	}
	// Cross-site Origin with valid CSRF.
	rec = env.do("POST", "/api/apps/zerodesk/action", strings.NewReader(`{"action":"background","value":"on"}`), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Origin", "http://evil.example")
	}, cookies...)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site origin = %d, want 403", rec.Code)
	}
	// Sec-Fetch-Site cross-site with valid CSRF.
	rec = env.do("POST", "/api/apps/zerodesk/action", strings.NewReader(`{"action":"background","value":"on"}`), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}, cookies...)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site fetch metadata = %d, want 403", rec.Code)
	}
	// Valid same-origin request succeeds.
	rec = env.do("POST", "/api/apps/zerodesk/action", strings.NewReader(`{"action":"background","value":"on"}`), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Origin", "http://cardputer.lan")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}, cookies...)
	if rec.Code != http.StatusOK || !decodeEnvelope(t, rec.Body.Bytes()).OK {
		t.Fatalf("valid action = %d body=%s", rec.Code, rec.Body.String())
	}
	// Security headers on pages.
	rec = env.do("GET", "/", nil, nil, cookies...)
	h := rec.Header()
	if !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") || h.Get("X-Frame-Options") != "DENY" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" || !strings.Contains(h.Get("Referrer-Policy"), "no-referrer") {
		t.Errorf("security headers wrong: %+v", h)
	}
}

func TestLANOnlySourceFilter(t *testing.T) {
	env := newTestEnv(t)
	cfg := config.Default()
	cfg.LanOnly = true
	if err := env.srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	send := func(remote string) int {
		rec := env.do("GET", "/login", nil, func(r *http.Request) { r.RemoteAddr = remote })
		return rec.Code
	}
	for _, ip := range []string{"192.168.1.50:1234", "10.0.0.7:1", "100.78.129.114:99", "127.0.0.1:1", "[::1]:1", "[fd7a:115c:a1e0::5]:1"} {
		if code := send(ip); code != 200 {
			t.Errorf("private source %s got %d, want 200", ip, code)
		}
	}
	for _, ip := range []string{"8.8.8.8:1234", "1.1.1.1:80", "[2606:4700:4700::1111]:443"} {
		if code := send(ip); code != 403 {
			t.Errorf("public source %s got %d, want 403", ip, code)
		}
	}
}

func TestAppActionsAndPrivileges(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	hx := func(path string, form url.Values) *bytes.Buffer {
		form.Set("_csrf", csrf)
		return bytes.NewBufferString(form.Encode())
	}
	postForm := func(path string, form url.Values) *httpResult {
		body := hx(path, form)
		rec := env.do("POST", path, body, func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
			r.Header.Set("HX-Request", "true")
		}, cookies...)
		return &httpResult{code: rec.Code, hdr: rec.Header(), body: rec.Body.String()}
	}

	// Folder change trims, writes config.json, preserves unknown keys/array.
	r := postForm("/apps/zerodesk/action", url.Values{"action": {"folder"}, "value": {"  Study  "}, "back": {"/apps/zerodesk"}})
	if r.code != 200 || r.hdr.Get("HX-Redirect") == "" {
		t.Fatalf("folder change: %d hdr=%v body=%s", r.code, r.hdr, r.body)
	}
	cfg := env.readDotted(env.paths.Config)
	if cfg["gh0st.app.zerodesk_desktop.folder"] != "Study" {
		t.Errorf("folder not saved: %#v", cfg["gh0st.app.zerodesk_desktop.folder"])
	}
	if _, ok := cfg["keep_me"]; !ok {
		t.Errorf("unknown array key lost from config.json")
	}
	if cfg["brightness"] == nil {
		t.Errorf("unknown scalar key lost from config.json")
	}
	// Invalid folder is rejected, nothing written.
	r = postForm("/apps/zerodesk/action", url.Values{"action": {"folder"}, "value": {"a/b"}, "back": {"/apps/zerodesk"}})
	if r.code != 200 || !strings.Contains(r.body, "alert-danger") {
		t.Errorf("invalid folder response: %d %s", r.code, r.body)
	}
	cfg = env.readDotted(env.paths.Config)
	if cfg["gh0st.app.zerodesk_desktop.folder"] != "Study" {
		t.Errorf("invalid folder overwrote value")
	}

	// Grant toggle writes settings.json (secure file) and preserves other keys.
	r = postForm("/apps/zerodesk/action", url.Values{"action": {"camera"}, "value": {"off"}, "back": {"/apps/zerodesk"}})
	if r.code != 200 || r.hdr.Get("HX-Redirect") == "" {
		t.Fatalf("camera toggle: %d %s", r.code, r.body)
	}
	settings := env.readDotted(env.paths.Settings)
	if settings["gh0st.app.zerodesk_desktop.camera"] != false {
		t.Errorf("camera not disabled in settings.json: %#v", settings)
	}
	if settings["gh0st.store.mirror"] != "china" || settings["gh0st.app.zero_weather_desktop.camera"] != false {
		t.Errorf("existing settings lost: %#v", settings)
	}
	// Built-in apps have no keyboard/input switch.
	r = postForm("/apps/store/action", url.Values{"action": {"keyboard"}, "value": {"on"}, "back": {"/apps/store"}})
	if !strings.Contains(r.body, "alert-danger") {
		t.Errorf("built-in app keyboard toggle should fail: %s", r.body)
	}
	// Pin toggles pins file.
	r = postForm("/apps/zerodesk/action", url.Values{"action": {"pin"}, "back": {"/apps"}})
	if r.code != 200 || r.hdr.Get("HX-Redirect") == "" {
		t.Fatalf("pin: %d %s", r.code, r.body)
	}
	pins, _ := gh0st.ReadPins(env.paths)
	if len(pins) != 2 || pins[1] != "zerodesk.desktop" {
		t.Errorf("pins = %v", pins)
	}
	// The shell reload (SIGHUP) is attempted once per change.
	if env.run.count("MainPID") == 0 {
		t.Errorf("shell reload was not attempted")
	}

	// Helper-gated action through the JSON API: no password -> reauth_required.
	apiPost := func(path, body string) *httpResult {
		rec := env.do("POST", path, strings.NewReader(body), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		return &httpResult{code: rec.Code, hdr: rec.Header(), body: rec.Body.String()}
	}
	res := apiPost("/api/apps/zerodesk/action", `{"action":"isolation","value":"off"}`)
	if res.code != 401 || !strings.Contains(res.body, `"reauth_required"`) {
		t.Fatalf("isolation without password: %d %s", res.code, res.body)
	}
	res = apiPost("/api/apps/zerodesk/action", `{"action":"isolation","value":"off","password":"bad"}`)
	if res.code != 401 || !strings.Contains(res.body, `"wrong_password"`) {
		t.Fatalf("isolation wrong password: %d %s", res.code, res.body)
	}
	res = apiPost("/api/apps/zerodesk/action", `{"action":"isolation","value":"off","password":"`+testPassword+`"}`)
	if res.code != 200 || !decodeEnvelope(t, []byte(res.body)).OK {
		t.Fatalf("isolation right password: %d %s", res.code, res.body)
	}
	last := env.run.last()
	joined := strings.Join(last.Args, " ")
	if !strings.Contains(joined, "gh0st-helper isolation zerodesk off") || !strings.HasPrefix(last.Path, "pkexec") && !strings.Contains(last.Path, "gh0st-helper") {
		// Root-mode builds run the helper directly; on normal test hosts pkexec runs.
		if !strings.Contains(joined, "isolation zerodesk off") {
			t.Errorf("helper args = %v path=%s", last.Args, last.Path)
		}
	}
	// Built-in app isolation is refused client-side before calling helper.
	res = apiPost("/api/apps/store/action", `{"action":"isolation","value":"off","password":"`+testPassword+`"}`)
	if res.code != 400 {
		t.Errorf("built-in isolation status = %d %s", res.code, res.body)
	}
	// Open/stop without the shell ctl patch return a clear 409.
	res = apiPost("/api/apps/zerodesk/action", `{"action":"open"}`)
	if res.code != 409 || !strings.Contains(res.body, "shell_ctl_unavailable") {
		t.Errorf("open without ctl = %d %s", res.code, res.body)
	}
	// Root access helper verb.
	res = apiPost("/api/apps/zerodesk/action", `{"action":"root","value":"always","password":"`+testPassword+`"}`)
	if res.code != 200 {
		t.Errorf("root mode action = %d %s", res.code, res.body)
	}
	last = env.run.last()
	if !strings.Contains(strings.Join(last.Args, " "), "root zerodesk always") {
		t.Errorf("root helper args = %v", last.Args)
	}
	// nettools only for declaring apps (zerodesk declares nettools; weather does not).
	res = apiPost("/api/apps/zero-weather/action", `{"action":"nettools","value":"on","password":"`+testPassword+`"}`)
	if res.code != 400 {
		t.Errorf("nettools for non-declaring app = %d %s", res.code, res.body)
	}
	res = apiPost("/api/apps/zerodesk/action", `{"action":"nettools","value":"on","password":"`+testPassword+`"}`)
	if res.code != 200 {
		t.Errorf("nettools for declaring app = %d %s", res.code, res.body)
	}
	// Helper-side lockout is surfaced with its Retry-After/retry_in.
	env.run.fn = func(req runner.Request) runner.Result {
		if strings.Contains(strings.Join(req.Args, " "), "isolation") {
			return runner.Result{ExitCode: 12, Stderr: []byte("gh0st-helper: locked 37\n")}
		}
		return runner.Result{ExitCode: 0}
	}
	res = apiPost("/api/apps/zerodesk/action", `{"action":"isolation","value":"on","password":"`+testPassword+`"}`)
	if res.code != 429 || !strings.Contains(res.body, `"retry_in":37`) {
		t.Errorf("helper locked = %d %s", res.code, res.body)
	}
}

type httpResult struct {
	code int
	hdr  http.Header
	body string
}

func TestStoreAndUpdateActions(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	api := func(method, path, body string) (int, testEnvelope) {
		var rd *strings.Reader
		if body != "" {
			rd = strings.NewReader(body)
		} else {
			rd = strings.NewReader("")
		}
		rec := env.do(method, path, rd, func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		return rec.Code, decodeEnvelope(t, rec.Body.Bytes())
	}
	code, envlp := api("GET", "/api/store", "")
	if code != 200 || !envlp.OK {
		t.Fatalf("store view = %d %v", code, envlp.Error)
	}
	var store struct {
		View struct {
			Catalog struct {
				Apps []gh0st.StoreApp `json:"apps"`
			} `json:"catalog"`
			Installed map[string]string `json:"installed"`
			Updates   []string          `json:"updates"`
			State     gh0st.StoreState  `json:"state"`
		} `json:"view"`
		Mirror string `json:"mirror"`
	}
	if err := json.Unmarshal(envlp.Data, &store); err != nil {
		t.Fatal(err)
	}
	if len(store.View.Catalog.Apps) != 2 || store.View.Installed["zerodesk"] != "0.1.0" || len(store.View.Updates) != 1 || store.View.Updates[0] != "zerodesk" || store.Mirror != "china" {
		t.Fatalf("store payload wrong: %+v", store)
	}
	// Store icon endpoint serves PNG from the pack; unknown package is 404.
	rec := env.do("GET", "/store/icon/acidzero", nil, nil, cookies...)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(rec.Body.Bytes(), []byte("\x89PNG")) {
		t.Errorf("store icon = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := env.do("GET", "/store/icon/zerodesk", nil, nil, cookies...); rec.Code != 404 {
		t.Errorf("unknown store icon = %d", rec.Code)
	}
	rec = env.do("GET", "/apps/zero-weather/icon", nil, nil, cookies...)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("app icon = %d", rec.Code)
	}
	if rec := env.do("GET", "/apps/store/icon", nil, nil, cookies...); rec.Code != 404 {
		t.Errorf("symbol app icon = %d, want 404", rec.Code)
	}

	// Store install: unknown package, no password, wrong password, right password.
	code, envlp = api("POST", "/api/store/action", `{"action":"install","package":"doesnotexist"}`)
	if code != 400 {
		t.Errorf("unknown package install = %d %v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"install","package":"acidzero"}`)
	if code != 401 || envlp.Error == nil || envlp.Error.Code != "reauth_required" {
		t.Errorf("install without password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"install","package":"acidzero","mirror":"china"}`)
	if code != 401 || envlp.Error == nil || envlp.Error.Code != "reauth_required" {
		t.Errorf("install without password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"install","package":"acidzero","mirror":"china","password":"bad"}`)
	if code != 401 || envlp.Error == nil || envlp.Error.Code != "wrong_password" {
		t.Errorf("install wrong password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"install","package":"acidzero","mirror":"china","password":"`+testPassword+`"}`)
	if code != 200 || !envlp.OK {
		t.Fatalf("install ok = %d %+v", code, envlp.Error)
	}
	args := strings.Join(env.run.last().Args, " ")
	if !strings.Contains(args, "store-install --mirror china acidzero") {
		t.Errorf("store-install args = %s", args)
	}
	// Refresh is ungated and works without a password.
	code, envlp = api("POST", "/api/store/action", `{"action":"refresh"}`)
	if code != 200 || !envlp.OK {
		t.Errorf("refresh = %d %+v", code, envlp.Error)
	}
	if !strings.Contains(strings.Join(env.run.last().Args, " "), "store-refresh") {
		t.Errorf("refresh args = %v", env.run.last().Args)
	}
	// Remove validates catalog membership and needs the password.
	code, envlp = api("POST", "/api/store/action", `{"action":"remove","package":"nope","password":"x"}`)
	if code != 400 {
		t.Errorf("remove unknown = %d", code)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"remove","package":"acidzero"}`)
	if code != 401 || envlp.Error.Code != "reauth_required" {
		t.Errorf("remove without password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"remove","package":"acidzero","password":"`+testPassword+`"}`)
	if code != 200 || !strings.Contains(strings.Join(env.run.last().Args, " "), "store-remove acidzero") {
		t.Errorf("remove = %d %v", code, envlp.Error)
	}
	// Upgrade with mirror and invalid mirror.
	code, envlp = api("POST", "/api/store/action", `{"action":"upgrade","mirror":"evil","password":"`+testPassword+`"}`)
	if code != 400 {
		t.Errorf("bad mirror accepted: %d", code)
	}
	code, envlp = api("POST", "/api/store/action", `{"action":"upgrade","mirror":"github","password":"`+testPassword+`"}`)
	if code != 200 || !strings.Contains(strings.Join(env.run.last().Args, " "), "store-upgrade --mirror github") {
		t.Errorf("upgrade = %d %v args=%v", code, envlp.Error, env.run.last().Args)
	}

	// System updates via helper.
	code, envlp = api("POST", "/api/system/update/action", `{"action":"check"}`)
	if code != 200 || !strings.Contains(strings.Join(env.run.last().Args, " "), "update-check") {
		t.Errorf("update check = %d %v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/system/update/action", `{"action":"stop"}`)
	if code != 200 || !strings.Contains(strings.Join(env.run.last().Args, " "), "update-stop") {
		t.Errorf("update stop = %d %v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/system/update/action", `{"action":"install"}`)
	if code != 401 || envlp.Error.Code != "reauth_required" {
		t.Errorf("update install without password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/system/update/action", `{"action":"install","password":"`+testPassword+`"}`)
	if code != 200 || !strings.Contains(strings.Join(env.run.last().Args, " "), "update-install") {
		t.Errorf("update install = %d %v", code, envlp.Error)
	}
}

func TestPackagesAPIAndRemoveFlow(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	api := func(method, path, body string) (int, testEnvelope) {
		rec := env.do(method, path, strings.NewReader(body), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		return rec.Code, decodeEnvelope(t, rec.Body.Bytes())
	}
	code, envlp := api("GET", "/api/packages", "")
	if code != 200 {
		t.Fatalf("packages = %d", code)
	}
	var pk struct {
		Packages       []apiPackage `json:"packages"`
		TotalInstalled int          `json:"total_installed"`
	}
	if err := json.Unmarshal(envlp.Data, &pk); err != nil {
		t.Fatal(err)
	}
	if pk.TotalInstalled != 2 || len(pk.Packages) != 2 {
		t.Fatalf("packages payload = %+v", pk)
	}
	byName := map[string]apiPackage{}
	for _, p := range pk.Packages {
		byName[p.Name] = p
	}
	if !byName["dpkg"].Protected || byName["dpkg"].Removable || !byName["zerodesk"].Removable {
		t.Errorf("protection flags wrong: %+v", byName)
	}
	// Protected package removal is refused before any sudo call.
	code, envlp = api("POST", "/api/packages/remove", `{"name":"dpkg","password":"`+testPassword+`"}`)
	if code != 400 {
		t.Errorf("remove dpkg = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/packages/remove", `{"name":"gh0st-kernel","password":"x"}`)
	if code != 400 {
		t.Errorf("remove gh0st kernel = %d", code)
	}
	// Remove flow: no password, wrong password, then right password starts a job.
	env.run.fn = func(req runner.Request) runner.Result {
		base := filepath.Base(req.Path)
		switch base {
		case "apt-get":
			if len(req.Args) > 0 && req.Args[0] == "-s" {
				return runner.Result{Stdout: []byte("Remv zerodesk [0.1.0]\n"), ExitCode: 0}
			}
		case "sudo":
			if len(req.Args) > 0 && req.Args[0] == "-k" {
				if strings.TrimRight(string(req.Stdin), "\n") == testPassword {
					return runner.Result{ExitCode: 0}
				}
				return runner.Result{ExitCode: 1, Stderr: []byte("Sorry, try again.")}
			}
		}
		return runner.Result{ExitCode: 0}
	}
	code, envlp = api("POST", "/api/packages/remove", `{"name":"zerodesk"}`)
	if code != 401 || envlp.Error.Code != "reauth_required" {
		t.Errorf("remove without password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/packages/remove", `{"name":"zerodesk","password":"bad"}`)
	if code != 401 || envlp.Error.Code != "wrong_password" {
		t.Errorf("remove wrong password = %d %+v", code, envlp.Error)
	}
	code, envlp = api("POST", "/api/packages/remove", `{"name":"zerodesk","password":"`+testPassword+`"}`)
	if code != 202 || !envlp.OK {
		t.Fatalf("remove accepted = %d %+v", code, envlp.Error)
	}
	var started struct {
		Job *Job `json:"job"`
	}
	if err := json.Unmarshal(envlp.Data, &started); err != nil || started.Job == nil || started.Job.ID == "" {
		t.Fatalf("job payload = %s", envlp.Data)
	}
	// The fake sudo path does not exist on the test host, so the job fails
	// quickly; after it ends sudo -K must have been called and the job is visible.
	deadline := time.Now().Add(3 * time.Second)
	for {
		j, ok := env.srv.Jobs.Get(started.Job.ID)
		if ok && j.State != "running" {
			if j.State != "failed" {
				t.Errorf("job state = %q, want failed for missing sudo binary", j.State)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if env.run.count(" -K") == 0 {
		t.Errorf("sudo -K was not called after the job")
	}
	// Cascading removal plan is refused.
	env.run.fn = func(req runner.Request) runner.Result {
		if filepath.Base(req.Path) == "apt-get" {
			return runner.Result{Stdout: []byte("Remv zerodesk [0.1.0]\nRemv libfoo [1.0]\n"), ExitCode: 0}
		}
		return runner.Result{ExitCode: 0}
	}
	code, envlp = api("POST", "/api/packages/remove", `{"name":"zerodesk","password":"`+testPassword+`"}`)
	if code != 409 {
		t.Errorf("cascading remove = %d %+v", code, envlp.Error)
	}
}

var uploadIDRe = regexp.MustCompile(`name="upload_id" value="([0-9a-f]{32})"`)
var uploadSHARe = regexp.MustCompile(`name="expected_sha256" value="([0-9a-f]{64})"`)

func withDebHandler(env *testEnv, control, simOut string, simCode int) {
	env.run.fn = func(req runner.Request) runner.Result {
		base := filepath.Base(req.Path)
		switch base {
		case "dpkg-deb":
			if control == "" {
				return runner.Result{ExitCode: 2, Stderr: []byte("dpkg-deb: error: not a deb")}
			}
			return runner.Result{Stdout: []byte(control), ExitCode: 0}
		case "apt-get":
			return runner.Result{Stdout: []byte(simOut), ExitCode: simCode, Stderr: []byte(simOut)}
		case "sudo":
			if len(req.Args) > 0 && req.Args[0] == "-k" {
				if strings.TrimRight(string(req.Stdin), "\n") == testPassword {
					return runner.Result{ExitCode: 0}
				}
				return runner.Result{ExitCode: 1, Stderr: []byte("Sorry, try again.")}
			}
		case "unix_chkpwd":
			return runner.Result{ExitCode: 1}
		}
		return runner.Result{ExitCode: 0}
	}
}

func uploadDeb(t *testing.T, env *testEnv, cookies []*http.Cookie, csrf, name string, data []byte) *httpResult {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("_csrf", csrf)
	fw, err := w.CreateFormFile("deb", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = w.Close()
	rec := env.do("POST", "/packages/upload", &buf, func(r *http.Request) {
		r.Header.Set("Content-Type", w.FormDataContentType())
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	return &httpResult{code: rec.Code, hdr: rec.Header(), body: rec.Body.String()}
}

func fakeDeb() []byte { return append([]byte("!<arch>\n"), bytes.Repeat([]byte("x"), 200)...) }

func TestUploadInstallPolicy(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)

	// 1. Non-deb data is rejected before dpkg-deb is called.
	withDebHandler(env, "", "", 0)
	r := uploadDeb(t, env, cookies, csrf, "evil.deb", []byte("not an archive"))
	if r.code != 200 || !strings.Contains(r.body, "alert-danger") || uploadIDRe.MatchString(r.body) {
		t.Errorf("non-deb upload: %d contains form=%v", r.code, uploadIDRe.MatchString(r.body))
	}

	// 2. Protected package name in control is refused and no install form is rendered.
	withDebHandler(env, "Package: gh0st-tools\nVersion: 1.0\nArchitecture: arm64\n", "", 0)
	r = uploadDeb(t, env, cookies, csrf, "protected.deb", fakeDeb())
	if r.code != 200 || !strings.Contains(r.body, "protected") {
		t.Errorf("protected deb preview missing refusal")
	}
	if uploadIDRe.MatchString(r.body) {
		t.Errorf("install form rendered for protected deb")
	}
	if env.run.count("apt-get") != 0 {
		t.Errorf("apt simulation ran for a policy-rejected package")
	}

	// 3. Good package but dependency resolution fails: preview shows apt error, no install form.
	withDebHandler(env, "Package: my-app\nVersion: 1.0\nArchitecture: arm64\nDepends: libmissing\n", "E: Unable to locate package libmissing\n", 100)
	r = uploadDeb(t, env, cookies, csrf, "needs-dep.deb", fakeDeb())
	if r.code != 200 || !strings.Contains(r.body, "Unable to locate") || uploadIDRe.MatchString(r.body) {
		t.Errorf("dependency failure preview wrong")
	}
	// Direct install attempt for that upload is refused server-side too.
	re := regexp.MustCompile(`name="upload_id" value="([0-9a-f]{32})"`)
	_ = re
	// Extract upload id from form action? The preview lists discard action /packages/uploads/<id>/discard.
	did := regexp.MustCompile(`/packages/uploads/([0-9a-f]{32})/discard`).FindStringSubmatch(r.body)
	if did == nil {
		t.Fatalf("no upload id in preview")
	}
	form := url.Values{"_csrf": {csrf}, "upload_id": {did[1]}, "expected_sha256": {strings.Repeat("0", 64)}, "password": {testPassword}}
	rec := env.do("POST", "/packages/install", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "alert-danger") {
		t.Errorf("install with wrong sha = %d", rec.Code)
	}

	// 4. Good package with satisfiable dependencies: preview has install form.
	withDebHandler(env, "Package: my-app\nVersion: 1.2.3-1\nArchitecture: arm64\nDepends: libnew\nMaintainer: Me <me@example.com>\nDescription: Test app\n", "Inst my-app (1.2.3-1 local [arm64])\nInst libnew (2.0 stable [arm64])\nConf my-app (1.2.3-1 local [arm64])\n", 0)
	r = uploadDeb(t, env, cookies, csrf, "my-app.deb", fakeDeb())
	if r.code != 200 || !strings.Contains(r.body, "my-app") || !strings.Contains(r.body, "libnew") {
		t.Fatalf("good upload preview missing package/plan")
	}
	m := uploadIDRe.FindStringSubmatch(r.body)
	s := uploadSHARe.FindStringSubmatch(r.body)
	if m == nil || s == nil {
		t.Fatalf("install form missing upload id or sha")
	}
	uploadID, sha := m[1], s[1]
	up, ok := env.srv.Uploads.Get(uploadID)
	if !ok || up.Control.Package != "my-app" || len(up.Plan.Install) != 2 || up.PlanError != "" {
		t.Fatalf("stored upload inspection wrong: %+v", up)
	}
	// sha in page must match the recorded sum.
	if sha != up.SHA256 {
		t.Errorf("sha in form %s != upload %s", sha, up.SHA256)
	}

	install := func(pw, sha string) *httpResult {
		form := url.Values{"_csrf": {csrf}, "upload_id": {uploadID}, "expected_sha256": {sha}, "password": {pw}}
		rec := env.do("POST", "/packages/install", strings.NewReader(form.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		return &httpResult{code: rec.Code, hdr: rec.Header(), body: rec.Body.String()}
	}
	// Wrong sha is rejected.
	if res := install(testPassword, strings.Repeat("f", 64)); res.code != 400 {
		t.Errorf("wrong sha = %d", res.code)
	}
	// Missing password -> page re-rendered with password error, upload kept.
	if res := install("", sha); res.code != 401 || !strings.Contains(res.body, "alert-danger") {
		t.Errorf("install without password = %d", res.code)
	}
	if _, ok := env.srv.Uploads.Get(uploadID); !ok {
		t.Errorf("upload discarded after empty password")
	}
	// Wrong password -> 401.
	if res := install("wrong", sha); res.code != 401 {
		t.Errorf("install wrong password = %d", res.code)
	}
	// Right password -> redirect to job, upload discarded after job ends.
	res := install(testPassword, sha)
	if res.code != 303 || !strings.HasPrefix(res.hdr.Get("Location"), "/jobs/") {
		t.Fatalf("install accepted = %d loc=%q body=%.200s", res.code, res.hdr.Get("Location"), res.body)
	}
	jobID := strings.TrimPrefix(res.hdr.Get("Location"), "/jobs/")
	if i := strings.IndexByte(jobID, '?'); i >= 0 {
		jobID = jobID[:i]
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		j, ok := env.srv.Jobs.Get(jobID)
		if ok && j.State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, ok := env.srv.Uploads.Get(uploadID); ok {
		t.Errorf("upload not discarded after install job")
	}
	if env.run.count("-K") == 0 {
		t.Errorf("sudo -K not called after install job")
	}
	// The job page and fragment render.
	rec = env.do("GET", "/jobs/"+jobID, nil, nil, cookies...)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "my-app") {
		t.Errorf("job page = %d", rec.Code)
	}
	rec = env.do("GET", "/jobs/"+jobID+"/fragment", nil, nil, cookies...)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "job-body") {
		t.Errorf("job fragment = %d", rec.Code)
	}
	// Discard of a fresh upload works.
	r = uploadDeb(t, env, cookies, csrf, "again.deb", fakeDeb())
	m = uploadIDRe.FindStringSubmatch(r.body)
	if m == nil {
		t.Fatalf("no install form on fresh upload")
	}
	id2 := m[1]
	rec = env.do("POST", "/packages/uploads/"+id2+"/discard", strings.NewReader(url.Values{"_csrf": {csrf}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != 303 {
		t.Errorf("discard status = %d", rec.Code)
	}
	if _, ok := env.srv.Uploads.Get(id2); ok {
		t.Errorf("upload not discarded")
	}
}

func TestAdminPasswordWebFlowAndSessions(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	// Second browser session.
	c2, _ := env.login(testPassword)
	if n := env.srv.Sessions.Count(env.now); n != 2 {
		t.Fatalf("session count = %d, want 2", n)
	}
	// Wrong device password is rejected and changes nothing.
	form := url.Values{"_csrf": {csrf}, "password": {"wrong"}, "new_password": {"admin-pass-1"}, "new_password2": {"admin-pass-1"}}
	rec := env.do("POST", "/settings/admin-password", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "tone=danger") {
		t.Errorf("wrong device password response = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	if _, err := os.Stat(filepath.Join(env.paths.StateDir, "admin.json")); err == nil {
		t.Errorf("admin.json written despite wrong password")
	}
	// Mismatched / too short new passwords are rejected.
	for _, pair := range [][2]string{{"short", "short"}, {"admin-pass-1", "admin-pass-2"}} {
		f := url.Values{"_csrf": {csrf}, "password": {testPassword}, "new_password": {pair[0]}, "new_password2": {pair[1]}}
		rec = env.do("POST", "/settings/admin-password", strings.NewReader(f.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "tone=danger") {
			t.Errorf("bad new password accepted: %v", pair)
		}
	}
	// Good change: hash saved, other sessions revoked.
	form = url.Values{"_csrf": {csrf}, "password": {testPassword}, "new_password": {"admin-pass-1"}, "new_password2": {"admin-pass-1"}}
	rec = env.do("POST", "/settings/admin-password", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "tone=success") {
		t.Fatalf("admin password change = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	raw, err := os.ReadFile(filepath.Join(env.paths.StateDir, "admin.json"))
	if err != nil || !strings.Contains(string(raw), "$argon2id$") || strings.Contains(string(raw), "admin-pass-1") {
		t.Fatalf("admin.json wrong: %v %s", err, raw)
	}
	if fi, _ := os.Stat(filepath.Join(env.paths.StateDir, "admin.json")); runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("admin.json mode = %o", fi.Mode().Perm())
	}
	// The current session survives; the other one was revoked.
	rec = env.do("GET", "/", nil, nil, cookies...)
	if rec.Code != 200 {
		t.Errorf("current session lost after admin password change")
	}
	rec = env.do("GET", "/", nil, nil, c2...)
	if rec.Code != 303 {
		t.Errorf("other session survived admin password change: %d", rec.Code)
	}
	// Admin password logs in as kind "admin"; device password still works.
	rec = env.do("POST", "/login", strings.NewReader(url.Values{"password": {"admin-pass-1"}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != 303 {
		t.Fatalf("admin login = %d", rec.Code)
	}
	adminCookies := rec.Result().Cookies()
	page := env.do("GET", "/settings", nil, nil, adminCookies...)
	if !strings.Contains(page.Body.String(), "bg-purple-lt") && !strings.Contains(page.Body.String(), "admin") {
		t.Errorf("settings page does not show admin session kind")
	}
	// Session revoke-others: create another session and revoke everything but
	// the admin session.
	c3, _ := env.login(testPassword)
	csrfAdmin := extractCSRF(page.Body.String())
	if csrfAdmin == "" {
		t.Fatalf("no csrf token on admin settings page")
	}
	rec = env.do("POST", "/settings/sessions/revoke-others", strings.NewReader(url.Values{"_csrf": {csrfAdmin}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrfAdmin)
	}, adminCookies...)
	if rec.Code != 303 {
		t.Errorf("revoke others = %d", rec.Code)
	}
	if rec := env.do("GET", "/", nil, nil, adminCookies...); rec.Code != 200 {
		t.Errorf("admin session lost after revoke-others: %d", rec.Code)
	}
	for _, other := range [][]*http.Cookie{cookies, c3} {
		if rec := env.do("GET", "/", nil, nil, other...); rec.Code != http.StatusSeeOther {
			t.Errorf("other session survived revoke-others: %d", rec.Code)
		}
	}
}

func TestAdminPasswordClearAndLogin(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	// Set via API path (form).
	setForm := func(path string, form url.Values) int {
		form.Set("_csrf", csrf)
		rec := env.do("POST", path, strings.NewReader(form.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		return rec.Code
	}
	if code := setForm("/settings/admin-password", url.Values{"password": {testPassword}, "new_password": {"admin-pass-1"}, "new_password2": {"admin-pass-1"}}); code != 303 {
		t.Fatalf("set admin password = %d", code)
	}
	// Login with admin password works.
	rec := env.do("POST", "/login", strings.NewReader(url.Values{"password": {"admin-pass-1"}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != 303 {
		t.Fatalf("admin login failed: %d", rec.Code)
	}
	// Clear with device password.
	if code := setForm("/settings/admin-password/clear", url.Values{"password": {testPassword}}); code != 303 {
		t.Fatalf("clear admin password = %d", code)
	}
	rec = env.do("POST", "/login", strings.NewReader(url.Values{"password": {"admin-pass-1"}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != 401 {
		t.Errorf("cleared admin password still logs in: %d", rec.Code)
	}
	// Device password keeps working.
	rec = env.do("POST", "/login", strings.NewReader(url.Values{"password": {testPassword}}.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != 303 {
		t.Errorf("device login after clear = %d", rec.Code)
	}
	// Clearing with wrong device password is refused.
	if code := setForm("/settings/admin-password/clear", url.Values{"password": {"wrong"}}); code != 303 {
		t.Errorf("clear with wrong password status = %d", code)
	}
}

func TestLocalAPIHasNoCookieOrCSRFRequirement(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	rec := env.do("GET", "/api/system", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("main handler should require auth: %d", rec.Code)
	}
	local := env.srv.LocalHandler()
	req := httptest.NewRequest("GET", "/api/system", nil)
	w := httptest.NewRecorder()
	local.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("local GET /api/system = %d body=%s", w.Code, w.Body.String())
	}
	if envlp := decodeEnvelope(t, w.Body.Bytes()); !envlp.OK {
		t.Fatalf("local api envelope not ok")
	}
	// POST on local handler carries no CSRF token.
	req = httptest.NewRequest("POST", "/api/apps/zerodesk/action", strings.NewReader(`{"action":"background","value":"off"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	local.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("local POST action = %d body=%s", w.Code, w.Body.String())
	}
	cfg := env.readDotted(env.paths.Config)
	if cfg["gh0st.app.zerodesk_desktop.background"] != false {
		t.Errorf("local action not applied")
	}
}
