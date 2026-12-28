package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"wisputer/internal/config"
	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

// fakeRunner records external commands and answers them via fn.
type fakeRunner struct {
	mu    sync.Mutex
	calls []runner.Request
	fn    func(req runner.Request) runner.Result
}

func (f *fakeRunner) Run(ctx context.Context, req runner.Request) runner.Result {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	fn := f.fn
	f.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return runner.Result{}
}

func (f *fakeRunner) count(substr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Contains(c.Path+" "+strings.Join(c.Args, " "), substr) {
			n++
		}
	}
	return n
}

func (f *fakeRunner) last() runner.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return runner.Request{}
	}
	return f.calls[len(f.calls)-1]
}

type testEnv struct {
	t       *testing.T
	srv     *Server
	run     *fakeRunner
	root    string
	home    string
	paths   gh0st.Paths
	handler http.Handler
	now     time.Time
}

const testPassword = "test-device-pass"

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home", "steve")
	ours := filepath.Join(root, "usr/share/gh0st/applications")
	stock := filepath.Join(root, "usr/share/APPLaunch/applications")
	iconRoot := filepath.Join(root, "usr/share/APPLaunch")
	for _, d := range []string{home, ours, stock, filepath.Join(iconRoot, "share/images"), filepath.Join(root, "var/lib/gh0st/store"), filepath.Join(root, "var/lib/gh0st/update"), filepath.Join(root, "run/gh0st-store"), filepath.Join(home, ".config/gh0st"), filepath.Join(home, ".config/cardputerzero"), filepath.Join(home, ".local/state/gh0st"), filepath.Join(root, "var/lib/dpkg/info"), filepath.Join(root, "sys/fs/cgroup/gh0st.service")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A small PNG icon.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	_ = os.WriteFile(filepath.Join(iconRoot, "share/images/zero-weather.png"), pngBytes, 0o644)
	_ = os.WriteFile(filepath.Join(iconRoot, "share/images/zerodesk.png"), pngBytes, 0o644)
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(stock, "zero-weather.desktop"), "[Desktop Entry]\nType=Application\nName=Weather\nComment=Forecast\nExec=/usr/share/APPLaunch/bin/zero-weather\nIcon=share/images/zero-weather.png\nTerminal=false\n")
	write(filepath.Join(stock, "zerodesk.desktop"), "[Desktop Entry]\nType=Application\nName=ZeroDesk\nComment=Remote\nExec=/usr/share/APPLaunch/bin/zerodesk\nIcon=share/images/zerodesk.png\nX-Gh0st-Background=true\nX-Gh0st-Permissions=nettools;network\n")
	write(filepath.Join(ours, "store.desktop"), "[Desktop Entry]\nType=Application\nName=Store\nComment=Apps\nExec=/usr/bin/gh0st-store\nIcon=gh0st:shopping-bag\nX-Gh0st-Sandbox=false\nX-Gh0st-Screen=any\n")
	write(filepath.Join(ours, "terminal.desktop"), "[Desktop Entry]\nType=Application\nName=Terminal\nExec=/usr/bin/gh0st-term\nIcon=gh0st:terminal\nTerminal=false\n")
	write(filepath.Join(ours, "hidden.desktop"), "[Desktop Entry]\nType=Application\nName=Hidden\nExec=/bin/true\nHidden=true\n")
	write(filepath.Join(ours, "tryexec.desktop"), "[Desktop Entry]\nType=Application\nName=Missing\nExec=/bin/missing\nTryExec=/no/such/binary\n")
	write(filepath.Join(home, ".config/gh0st/settings.json"), "{\n  \"gh0st\": {\n    \"store\": {\"mirror\": \"china\"},\n    \"app\": {\"zero_weather_desktop\": {\"camera\": false}}\n  }\n}\n")
	write(filepath.Join(home, ".config/cardputerzero/config.json"), "{\n  \"brightness\": 70,\n  \"gh0st\": {\"app\": {\"zerodesk_desktop\": {\"folder\": \"Dev\"}}},\n  \"keep_me\": [1, 2, 3]\n}\n")
	write(filepath.Join(home, ".local/state/gh0st/pinned"), "store.desktop\n")
	// Store files: one app installed with an update available.
	write(filepath.Join(root, "var/lib/gh0st/store/catalog"), "gh0st-store 1\ndate 1700000000\nexpires 1800000000\nabout aaaa 2\nicons bbbb 2\n"+
		"app\tacidzero\t1.2.0\t1000\t"+strings.Repeat("a", 64)+"\tGames\tservice,network\tAcidZero\tA game\tAlice\tMIT\thttps://example.invalid/a.deb\thttps://cn.invalid/a.deb\tACID\tacidzero.desktop\n"+
		"app\tzerodesk\t0.10.0\t2000\t"+strings.Repeat("b", 64)+"\tTools\t-network\tZeroDesk\tRemote thing\tBob\tMIT\thttps://example.invalid/z.deb\thttps://cn.invalid/z.deb\tZDSK\tzerodesk.desktop\n")
	write(filepath.Join(root, "var/lib/gh0st/store/about"), "acidzero\tA game\\nSecond line\t- https://example.invalid/shot.png\n")
	write(filepath.Join(root, "var/lib/gh0st/store/state"), "refreshed=1700000100\nended=1700000200\nop=refresh\noutcome=ok\npackages=\nfailed=\ndetail=\n")
	write(filepath.Join(root, "var/lib/dpkg/status"), "Package: dpkg\nStatus: install ok installed\nPriority: required\nSection: admin\nInstalled-Size: 100\nVersion: 1.22\nArchitecture: arm64\nEssential: yes\nDescription: package manager\n long description\n\nPackage: zerodesk\nStatus: install ok installed\nPriority: optional\nSection: net\nInstalled-Size: 250\nVersion: 0.1.0\nArchitecture: arm64\nDescription: remote tool\n")
	pngs := append([]byte("gh0st-icons 1\nacidzero 0 12\n\n"), pngBytes...)
	_ = os.WriteFile(filepath.Join(root, "var/lib/gh0st/store/icons"), pngs, 0o644)

	paths := gh0st.DefaultPaths()
	paths.Home = home
	paths.AppsOurs = ours
	paths.AppsStock = stock
	paths.StockLauncher = filepath.Join(root, "usr/share/APPLaunch/bin/M5CardputerZero-APPLaunch")
	paths.IconRoot = iconRoot
	paths.Terminal = filepath.Join(root, "usr/bin/gh0st-term")
	paths.TryExecDirs = []string{filepath.Join(root, "usr/bin")}
	paths.Settings = filepath.Join(home, ".config/gh0st/settings.json")
	paths.Config = filepath.Join(home, ".config/cardputerzero/config.json")
	paths.ConfigLock = filepath.Join(home, ".config/cardputerzero/config.json.lock")
	paths.Pins = filepath.Join(home, ".local/state/gh0st/pinned")
	paths.Unsandboxed = filepath.Join(root, "etc/gh0st/unsandboxed")
	paths.Nettools = filepath.Join(root, "etc/gh0st/nettools")
	paths.RootBlocked = filepath.Join(root, "etc/gh0st/root-blocked")
	paths.RootAlways = filepath.Join(root, "etc/gh0st/root-always")
	paths.StoreDir = filepath.Join(root, "var/lib/gh0st/store")
	paths.StoreRunDir = filepath.Join(root, "run/gh0st-store")
	paths.UpdateDir = filepath.Join(root, "var/lib/gh0st/update")
	paths.UpdateRun = filepath.Join(root, "run/gh0st-update")
	paths.DpkgStatus = filepath.Join(root, "var/lib/dpkg/status")
	paths.DpkgInfo = filepath.Join(root, "var/lib/dpkg/info")
	paths.CgroupRoot = filepath.Join(root, "sys/fs/cgroup/gh0st.service")
	paths.RuntimeDir = filepath.Join(root, "run/wisputer")
	paths.StateDir = filepath.Join(root, "var/lib/wisputer")
	paths.ConfigFile = filepath.Join(root, "etc/wisputer/config.json")
	paths.Helper = filepath.Join(root, "usr/libexec/gh0st-helper")
	paths.Pkexec = filepath.Join(root, "usr/bin/pkexec")
	paths.Sudo = filepath.Join(root, "usr/bin/sudo")
	paths.Chkpwd = filepath.Join(root, "usr/sbin/unix_chkpwd")
	paths.Gh0stBin = filepath.Join(root, "usr/bin/gh0st")
	paths.DpkgDeb = filepath.Join(root, "usr/bin/dpkg-deb")
	paths.AptGet = filepath.Join(root, "usr/bin/apt-get")
	paths.Journalctl = filepath.Join(root, "usr/bin/journalctl")
	paths.Systemctl = filepath.Join(root, "usr/bin/systemctl")

	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	fr := &fakeRunner{}
	fr.fn = func(req runner.Request) runner.Result {
		base := filepath.Base(req.Path)
		joined := strings.Join(req.Args, " ")
		switch {
		case base == "unix_chkpwd":
			if len(req.Stdin) >= len(testPassword)+1 && string(req.Stdin[:len(testPassword)]) == testPassword && req.Stdin[len(testPassword)] == 0 {
				return runner.Result{ExitCode: 0}
			}
			return runner.Result{ExitCode: 1}
		case base == "pkexec" || base == "gh0st-helper":
			if len(req.Args) >= 1 && req.Args[0] == paths.Helper {
				// pkexec helper ...
			}
			pw := strings.TrimRight(string(req.Stdin), "\n")
			verb := strings.Join(req.Args, " ")
			if strings.Contains(verb, "store-refresh") || strings.Contains(verb, "update-check") || strings.Contains(verb, "update-stop") {
				return runner.Result{ExitCode: 0, Stdout: []byte("ok")}
			}
			if strings.Contains(verb, "isolation") || strings.Contains(verb, "nettools") || strings.Contains(verb, "store-") || strings.Contains(verb, "update-install") || strings.Contains(verb, " root ") || strings.HasSuffix(verb, "root") {
				if pw == "" {
					return runner.Result{ExitCode: 10, Stderr: []byte("gh0st-helper: password required\n")}
				}
				if pw != testPassword {
					return runner.Result{ExitCode: 11, Stderr: []byte("gh0st-helper: wrong password\n")}
				}
				return runner.Result{ExitCode: 0}
			}
			return runner.Result{ExitCode: 1, Stderr: []byte("unexpected helper call")}
		case base == "sudo":
			if len(req.Args) > 0 && req.Args[0] == "-k" {
				if strings.TrimRight(string(req.Stdin), "\n") == testPassword {
					return runner.Result{ExitCode: 0}
				}
				return runner.Result{ExitCode: 1, Stderr: []byte("sudo: incorrect password")}
			}
			return runner.Result{ExitCode: 0}
		case base == "systemctl":
			if strings.Contains(joined, "list-units") {
				if strings.Contains(joined, "--user") {
					return runner.Result{Stdout: []byte("gh0st.service loaded active running Gh0st OS shell\n")}
				}
				return runner.Result{Stdout: []byte("bad.service loaded failed failed Broken unit\nssh.service loaded active running OpenSSH server\n")}
			}
			if strings.Contains(joined, "list-unit-files") {
				if strings.Contains(joined, "--user") {
					return runner.Result{Stdout: []byte("gh0st.service enabled enabled\n")}
				}
				return runner.Result{Stdout: []byte("bad.service static enabled\nssh.service enabled enabled\ntailscaled.service disabled enabled\n")}
			}
			if strings.Contains(joined, "MainPID") {
				return runner.Result{Stdout: []byte("999999\n")}
			}
			return runner.Result{Stdout: []byte("ActiveState=active\nSubState=running\nMainPID=1\nMemoryCurrent=1024\n")}
		case base == "gh0st":
			return runner.Result{Stdout: []byte("gh0st 0.7.1\n"), ExitCode: 0}
		default:
			return runner.Result{ExitCode: 0}
		}
	}
	cfg := config.Default()
	cfg.LanOnly = false
	cfg.Listen = "127.0.0.1:0"
	// The browser listener is started only by tests that exercise the web
	// switch; keep it plain HTTP on an ephemeral loopback port.
	cfg.TLS.Enabled = false
	cfg.Limits.LoginFailures = 3
	cfg.Limits.LoginBackoffSeconds = 5
	cfg.Limits.LoginBackoffMax = 300
	srv, err := New(Options{Config: cfg, ConfigPath: paths.ConfigFile, Paths: paths, Runner: fr, Version: "test-1.0", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	env := &testEnv{t: t, srv: srv, run: fr, root: root, home: home, paths: paths, now: now}
	t.Cleanup(func() { srv.Close() })
	env.handler = srv.Handler()
	return env
}

// do performs a request against the main handler. remote defaults to 127.0.0.1.
func (e *testEnv) do(method, path string, body io.Reader, mod func(*http.Request), cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://cardputer.lan"+path, body)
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

func (e *testEnv) login(_ string) ([]*http.Cookie, string) {
	e.t.Helper()
	code, _, err := e.srv.Pairs.Issue(e.srv.nowTime(), 10*time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	form := url.Values{"code": {code}}
	rec := e.do("POST", "/login", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusSeeOther {
		e.t.Fatalf("login status = %d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	// Fetch a page to obtain the session CSRF token from the meta tag.
	page := e.do("GET", "/", nil, nil, cookies...)
	if page.Code != http.StatusOK {
		e.t.Fatalf("dashboard status = %d", page.Code)
	}
	tok := extractCSRF(page.Body.String())
	if tok == "" {
		e.t.Fatalf("no csrf token in dashboard page")
	}
	return cookies, tok
}

func extractCSRF(html string) string {
	const marker = `name="csrf-token" content="`
	i := strings.Index(html, marker)
	if i < 0 {
		return ""
	}
	rest := html[i+len(marker):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func withCSRF(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("X-CSRF-Token", tok) }
}

func multipartDeb(t *testing.T, field, filename string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

type testEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *apiError       `json:"error"`
}

// simulateStock makes the fixture look like the stock Cardputer Zero system:
// no /usr/share/gh0st/applications directory and no gh0st-helper binary, but
// the stock APPLaunch launcher binary is present.
func (e *testEnv) simulateStock() {
	e.t.Helper()
	if err := os.RemoveAll(e.paths.AppsOurs); err != nil {
		e.t.Fatal(err)
	}
	_ = os.Remove(e.paths.Helper)
	if err := os.MkdirAll(filepath.Dir(e.paths.StockLauncher), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.paths.StockLauncher, []byte("stock-launcher"), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// simulateLinux keeps the package's APPLaunch application directory (as the
// deb installs it everywhere) while removing both Gh0st OS and stock firmware
// markers.
func (e *testEnv) simulateLinux() {
	e.t.Helper()
	if err := os.RemoveAll(e.paths.AppsOurs); err != nil {
		e.t.Fatal(err)
	}
	_ = os.Remove(e.paths.Helper)
	_ = os.Remove(e.paths.StockLauncher)
}

func decodeEnvelope(t *testing.T, body []byte) testEnvelope {
	t.Helper()
	var env testEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode envelope: %v; body=%s", err, body)
	}
	return env
}
