package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/system"
)

type fakeCall struct {
	Path   string
	Action string
	Body   map[string]any
}

type fakeDaemon struct {
	mu     sync.Mutex
	calls  []fakeCall
	lang   string
	webOff bool
}

func (f *fakeDaemon) record(c fakeCall) {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
}
func (f *fakeDaemon) lastCall() fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return fakeCall{}
	}
	return f.calls[len(f.calls)-1]
}

func writeData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
}

func writeErr(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": map[string]any{"code": code, "message": message}})
}

func (f *fakeDaemon) fixtureSystem() apiSystem {
	f.mu.Lock()
	off := f.webOff
	f.mu.Unlock()
	web := apiWebStatus{Enabled: !off, Running: !off, Listen: "0.0.0.0:443", Scheme: "https", TLS: true}
	return apiSystem{
		Hostname: "cardputer", Version: "0.2.0-test", Gh0stOS: true, Web: web,
		TLSTailscale: true,
		TLSCert:      &apiCertStatus{Fingerprint: strings.Repeat("ab", 32), NotAfter: time.Date(2027, 3, 21, 17, 8, 32, 0, time.UTC).Unix()},
		Overview: system.Overview{
			System: system.SystemInfo{Hostname: "cardputer", OS: "Debian 13", Kernel: "6.18.0", Arch: "arm64", UptimeSec: 7300},
			CPU:    system.CPUInfo{Cores: 2, UsagePercent: 12.5, Load1: 0.1, Load5: 0.2, Load15: 0.3},
			Memory: system.MemInfo{TotalKB: 400000, UsedKB: 100000, UsedPercent: 25},
			Disks:  []system.DiskUsage{{Mount: "/", Total: 8 << 30, Used: 2 << 30, Avail: 5 << 30, UsedPercent: 25}},
			Network: system.NetworkInfo{DefaultDev: "wlan0", Gateway: "192.168.1.1",
				Ifaces: []system.NetIface{{Name: "wlan0", Up: true, Addrs: []string{"192.168.1.148/24"}}}},
		},
		Update: gh0st.UpdateState{Outcome: "ok", Channel: "stable"}, UpdateText: "1 update",
		Listen: "0.0.0.0:443", TLS: true, Lang: "en",
	}
}

func (f *fakeDaemon) fixtureApps() apiApps {
	apps := []gh0st.App{
		{Stem: "settings", File: "settings.desktop", Ours: true, Name: "Settings", Exec: "/usr/bin/gh0st-settings", IconKind: "symbol", Permissions: []string{}},
		{Stem: "zero-weather", File: "zero-weather.desktop", Name: "Zero Weather", Exec: "/usr/share/APPLaunch/bin/zero-weather", Comment: "Forecast", BackgroundDeclared: true, IconKind: "png", Permissions: []string{"network", "camera"}},
		{Stem: "zerodesk", File: "zerodesk.desktop", Name: "ZeroDesk", Exec: "/usr/share/APPLaunch/bin/zerodesk", Comment: "Remote desktop", Permissions: []string{"network"}},
	}
	return apiApps{
		Gh0stOS: true,
		Snapshot: gh0st.Snapshot{
			Apps: apps,
			States: map[string]gh0st.AppState{
				"settings":     {PinIndex: -1, Running: "running", Grants: gh0st.Grants{}},
				"zero-weather": {PinIndex: 0, Pinned: true, Running: "running", MemoryBytes: 2048, Background: true, Grants: gh0st.Grants{Network: true, Camera: true, Mic: false}},
				"zerodesk":     {PinIndex: -1, Running: "paused", Grants: gh0st.Grants{Network: true, Camera: true, Mic: true}},
			},
			Pins: []string{"zero-weather.desktop"}, Gh0stOS: true, InputMethods: false,
		},
	}
}

func (f *fakeDaemon) fixtureStore() apiStore {
	return apiStore{
		Gh0stOS: true, Mirror: "china", OutcomeText: "ok",
		View: gh0st.StoreView{
			Catalog: &gh0st.Catalog{Date: 1700000100, Expires: 1800000000, Apps: []gh0st.StoreApp{
				{Package: "acidzero", Version: "1.2.0", Category: "Games", Title: "Acid Zero", Summary: "A game", Author: "Alice", Licence: "MIT"},
				{Package: "zerodesk", Version: "0.10.0", Category: "Tools", Title: "ZeroDesk", Summary: "Remote thing", Author: "Bob", Licence: "MIT"},
			}},
			About:     map[string]gh0st.AboutApp{"acidzero": {Description: "Line one\nLine two"}},
			State:     gh0st.StoreState{Refreshed: 1700000100, Outcome: "ok"},
			Installed: map[string]string{"zerodesk": "0.1.0"},
			Updates:   []string{"zerodesk"},
		},
		Snapshot: f.fixtureApps().Snapshot,
	}
}

func (f *fakeDaemon) fixturePackages() apiPackages {
	return apiPackages{
		Gh0stOS: true, TotalInstalled: 2, UpdateText: "1 update",
		Update: gh0st.UpdateState{Outcome: "ok", Channel: "stable", Packages: []gh0st.UpdatePackage{{Name: "libc6", From: "2.40", To: "2.41"}}},
		Packages: []apiPackage{
			{Name: "dpkg", Version: "1.22", Summary: "package manager", Protected: true, Reason: "system"},
			{Name: "zerodesk", Version: "0.1.0", Summary: "remote tool", Removable: true},
		},
	}
}

func (f *fakeDaemon) fixtureProcs() system.ProcessSnapshot {
	return system.ProcessSnapshot{
		Total: 2, Running: 1, Sleeping: 1, Threads: 4, Load1: 0.12, Load5: 0.10, Load15: 0.05,
		MemTotalKB: 400000, MemUsedKB: 100000, MemPercent: 25,
		Processes: []system.ProcessInfo{
			{PID: 4242, PPID: 1, UID: 1000, User: "steve", State: "R", Threads: 2, CPUPercent: 12.5, MemPercent: 3.0, RSSKB: 12288, Name: "demo", Command: "/usr/bin/demo --flag"},
			{PID: 777, PPID: 1, UID: 0, User: "root", State: "S", Threads: 1, CPUPercent: 1.2, MemPercent: 1.0, RSSKB: 4096, Name: "systemd", Command: "/lib/systemd/systemd --system"},
		},
	}
}

func (f *fakeDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case r.Method == "GET" && path == "/api/system":
		writeData(w, f.fixtureSystem())
	case r.Method == "GET" && path == "/api/prefs":
		f.mu.Lock()
		lang := f.lang
		f.mu.Unlock()
		writeData(w, map[string]any{"lang": lang})
	case r.Method == "GET" && path == "/api/apps":
		writeData(w, f.fixtureApps())
	case r.Method == "GET" && path == "/api/store":
		writeData(w, f.fixtureStore())
	case r.Method == "GET" && path == "/api/packages":
		writeData(w, f.fixturePackages())
	case r.Method == "GET" && path == "/api/procs":
		writeData(w, f.fixtureProcs())
	case r.Method == "GET" && path == "/api/logs":
		src := r.URL.Query().Get("source")
		lines := []string{"gh0st user line", "HEADSTART-" + strings.Repeat("x", 70) + "-TAILMARK"}
		if src == "system" {
			lines = []string{"system line"}
		}
		writeData(w, gh0st.LogBatch{Source: src, Lines: lines})
	case r.Method == "POST":
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
		}
		action, _ := body["action"].(string)
		if path == "/api/prefs" {
			lang, _ := body["lang"].(string)
			f.mu.Lock()
			f.lang = lang
			f.mu.Unlock()
		}
		if path == "/api/web/toggle" {
			enabled, _ := body["enabled"].(bool)
			f.mu.Lock()
			f.webOff = !enabled
			f.mu.Unlock()
		}
		f.record(fakeCall{Path: path, Action: action, Body: body})
		if path != "/api/prefs" && path != "/api/web/toggle" && path != "/api/apps/reload" && path != "/api/cert/refresh" &&
			!strings.HasPrefix(path, "/api/apps/") && !strings.HasPrefix(path, "/api/procs/") {
			writeErr(w, http.StatusNotFound, "not_found", "unknown API")
			return
		}
		writeData(w, map[string]any{"message": "Done"})
	default:
		writeErr(w, http.StatusNotFound, "not_found", "unknown API")
	}
}

type rewriteRT struct{ base *url.URL }

func (rt rewriteRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme = rt.base.Scheme
	r2.URL.Host = rt.base.Host
	return http.DefaultTransport.RoundTrip(r2)
}

func testClient(t *testing.T, f *fakeDaemon) *Client {
	t.Helper()
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	base, _ := url.Parse(ts.URL)
	return &Client{hc: &http.Client{Transport: rewriteRT{base}, Timeout: 5 * time.Second}}
}

func newTestModel(t *testing.T, lang i18n.Lang, compact bool, f *fakeDaemon) *Model {
	t.Helper()
	m := NewModel(testClient(t, f), lang, compact)
	m.Update(tea.WindowSizeMsg{Width: 53, Height: 14})
	return m
}

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
}

func execCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(400 * time.Millisecond):
		return nil
	}
}

func drain(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	drainDepth(t, m, cmd, 0)
}

func drainDepth(t *testing.T, m *Model, cmd tea.Cmd, depth int) {
	t.Helper()
	if cmd == nil || depth > 6 {
		return
	}
	msg := execCmd(cmd)
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			drainDepth(t, m, c, depth+1)
		}
		return
	}
	switch msg.(type) {
	case tea.QuitMsg, clearFlashMsg:
		return
	}
	_, next := m.Update(msg)
	drainDepth(t, m, next, depth+1)
}

func press(t *testing.T, m *Model, k string) {
	t.Helper()
	_, cmd := m.Update(keyMsg(k))
	drain(t, m, cmd)
}

func typeText(t *testing.T, m *Model, text string) {
	t.Helper()
	for _, r := range text {
		press(t, m, string(r))
	}
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func plain(view string) string { return ansiRe.ReplaceAllString(view, "") }

func checkShape(t *testing.T, m *Model) {
	t.Helper()
	lines := strings.Split(m.View(), "\n")
	if len(lines) != m.layoutH {
		t.Errorf("view has %d lines, want %d", len(lines), m.layoutH)
	}
	for i, l := range lines {
		if w := textWidth(plain(l)); w > m.layoutW {
			t.Errorf("line %d width %d > %d: %q", i, w, m.layoutW, plain(l))
		}
	}
}

func TestRootNavigationLanguageAndNoPassword(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	checkShape(t, m)
	root := plain(m.View())
	for _, want := range []string{"Dashboard", "Processes", "Apps", "M5 Store", "Packages", "Logs", "About"} {
		if !strings.Contains(root, want) {
			t.Errorf("root missing %q:\n%s", want, root)
		}
	}
	if strings.Contains(root, "Services") {
		t.Errorf("root still lists removed Services:\n%s", root)
	}
	// Language toggle uses lowercase l and saves the preference.
	press(t, m, "l")
	if m.lang != i18n.ZH {
		t.Fatalf("lang after l = %q", m.lang)
	}
	f.mu.Lock()
	saved := f.lang
	f.mu.Unlock()
	if saved != "zh" {
		t.Errorf("saved lang = %q, want zh", saved)
	}
	press(t, m, "l")
	// A fresh model loads the saved preference from the daemon on Init.
	f.mu.Lock()
	f.lang = "zh"
	f.mu.Unlock()
	m2 := NewModel(testClient(t, f), i18n.EN, true)
	m2.Update(tea.WindowSizeMsg{Width: 53, Height: 14})
	drain(t, m2, m2.Init())
	if m2.lang != i18n.ZH {
		t.Errorf("restored lang = %q, want zh", m2.lang)
	}
	// About is the last root item (index 6).
	for i := 0; i < 6; i++ {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("top = %T, want aboutView", m.top())
	}
	text := plain(m.View())
	if !strings.Contains(text, "Web panel") || !strings.Contains(text, "valid until") || strings.Contains(text, "admin") {
		t.Errorf("about view wrong:\n%s", text)
	}
	// 7 toggles the web panel with confirmation; no password prompt exists.
	press(t, m, "7")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("web toggle did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("after web toggle top = %T", m.top())
	}
	if call := f.lastCall(); call.Path != "/api/web/toggle" {
		t.Errorf("web toggle call = %+v", call)
	}
}

func TestLogsHorizontalPanKeys(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	for i := 0; i < 5; i++ { // Logs is root item 6 (index 5)
		press(t, m, "down")
	}
	press(t, m, "enter")
	lv, ok := m.top().(*logsView)
	if !ok {
		t.Fatalf("top = %T, want logsView", m.top())
	}
	text := plain(m.View())
	if !strings.Contains(text, "HEADSTART") || strings.Contains(text, "TAILMARK") {
		t.Fatalf("initial logs wrong:\n%s", text)
	}
	for i := 0; i < 4; i++ {
		press(t, m, "7")
	}
	if lv.hscroll != 37 {
		t.Fatalf("hscroll = %d, want 37", lv.hscroll)
	}
	if text = plain(m.View()); !strings.Contains(text, "TAILMARK") {
		t.Errorf("tail not visible after pan:\n%s", text)
	}
	press(t, m, "z")
	if lv.hscroll != 33 {
		t.Errorf("z hscroll = %d, want 33", lv.hscroll)
	}
	if _, ok := m.top().(*logsView); !ok {
		t.Fatalf("z left logs while panned")
	}
	press(t, m, "c")
	if lv.hscroll != 37 {
		t.Errorf("c hscroll = %d, want 37", lv.hscroll)
	}
	press(t, m, "b")
	if lv.hscroll != 0 {
		t.Errorf("b hscroll = %d, want 0", lv.hscroll)
	}
	press(t, m, "z") // at column zero z backs out
	if _, ok := m.top().(*logsView); ok {
		t.Fatalf("z at column zero should leave logs")
	}
}

func TestProcessesAndOwnSignalNoPassword(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "down") // Processes index 1
	press(t, m, "enter")
	pv, ok := m.top().(*processesView)
	if !ok {
		t.Fatalf("top = %T", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"4242", "steve", "demo", "12.5", "777", "root", "tasks 2"} {
		if !strings.Contains(text, want) {
			t.Errorf("process view missing %q:\n%s", want, text)
		}
	}
	press(t, m, "s")
	if pv.sortDef().key != "mem" {
		t.Fatalf("sort = %q", pv.sortDef().key)
	}
	press(t, m, "/")
	typeText(t, m, "demo")
	press(t, m, "enter")
	text = plain(m.View())
	if !strings.Contains(text, "4242") || strings.Contains(text, "777") {
		t.Errorf("filter wrong:\n%s", text)
	}
	press(t, m, "4")
	press(t, m, "enter")
	if _, ok := m.top().(*procDetailView); !ok {
		t.Fatalf("enter detail = %T", m.top())
	}
	if text = plain(m.View()); !strings.Contains(text, "/usr/bin/demo --flag") {
		t.Errorf("detail missing command:\n%s", text)
	}
	press(t, m, "4")
	press(t, m, "k") // signal menu
	press(t, m, "k") // KILL
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("signal did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*processesView); !ok {
		t.Fatalf("after signal top = %T", m.top())
	}
	call := f.lastCall()
	if call.Path != "/api/procs/4242/signal" {
		t.Errorf("signal call = %+v", call)
	}
	if _, has := call.Body["password"]; has {
		t.Errorf("signal body carried a password: %+v", call.Body)
	}
}

func TestAppsAndReadOnlyViews(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "down")
	press(t, m, "down") // Apps index 2
	press(t, m, "enter")
	if _, ok := m.top().(*appsView); !ok {
		t.Fatalf("top = %T", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"Zero Weather", "ZeroDesk", "Settings"} {
		if !strings.Contains(text, want) {
			t.Errorf("apps missing %q:\n%s", want, text)
		}
	}
	// Move to Zero Weather (second row sorted by name: Settings then Zero Weather).
	press(t, m, "down")
	press(t, m, "enter")
	detail, ok := m.top().(*appDetailView)
	if !ok || detail.stem != "zero-weather" {
		t.Fatalf("detail = %T stem=%v", m.top(), detail)
	}
	text = plain(m.View())
	for _, want := range []string{"Isolation", "Root", "Zero Weather"} {
		if want != "Zero Weather" && strings.Contains(text, want) {
			t.Errorf("detail still shows privileged %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "Zero Weather") || !strings.Contains(text, "Background") {
		t.Errorf("detail missing user info:\n%s", text)
	}
	// p pins/unpins via the user config API without a password.
	press(t, m, "p")
	call := f.lastCall()
	if call.Path != "/api/apps/zero-weather/action" || call.Action != "unpin" {
		t.Errorf("pin call = %+v", call)
	}
	if _, has := call.Body["password"]; has {
		t.Errorf("app action carried password: %+v", call.Body)
	}
	// Menu includes user settings only.
	press(t, m, "8")
	if _, ok := m.top().(*menuView); !ok {
		t.Fatalf("settings menu = %T", m.top())
	}
	menuText := plain(m.View())
	for _, want := range []string{"Run in background", "Network", "Camera"} {
		if !strings.Contains(menuText, want) {
			t.Errorf("app menu missing %q:\n%s", want, menuText)
		}
	}
	if strings.Contains(menuText, "isolation") || strings.Contains(menuText, "Root access") || strings.Contains(menuText, "Network tools") {
		t.Errorf("app menu shows privileged settings:\n%s", menuText)
	}
	press(t, m, "esc")
	press(t, m, "4")
	press(t, m, "4")
	// Store is read-only.
	press(t, m, "down")
	press(t, m, "enter")
	if _, ok := m.top().(*storeView); !ok {
		t.Fatalf("store top = %T", m.top())
	}
	st := plain(m.View())
	if !strings.Contains(strings.ToLower(st), "read-only") || !strings.Contains(st, "Acid Zero") {
		t.Errorf("store view wrong:\n%s", st)
	}
	press(t, m, "4")
	// Packages is read-only.
	press(t, m, "down")
	press(t, m, "enter")
	if _, ok := m.top().(*packagesView); !ok {
		t.Fatalf("packages top = %T", m.top())
	}
	pk := plain(m.View())
	if !strings.Contains(strings.ToLower(pk), "read-only") || !strings.Contains(pk, "dpkg") {
		t.Errorf("packages view wrong:\n%s", pk)
	}
}
