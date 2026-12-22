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
	"github.com/mattn/go-runewidth"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/system"
)

// --- fake daemon -------------------------------------------------------------

type fakeCall struct {
	Path     string
	Action   string
	Password string
}

type fakeDaemon struct {
	mu           sync.Mutex
	calls        []fakeCall
	password     string
	stock        bool
	webDisabled  bool
	adminEnabled bool
	lang         string
	sessions     []apiSession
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

func (f *fakeDaemon) authOrReject(w http.ResponseWriter, pw string) bool {
	if pw == "" {
		writeErr(w, http.StatusUnauthorized, "reauth_required", "device password required")
		return false
	}
	if pw != f.password {
		writeErr(w, http.StatusUnauthorized, "wrong_password", "wrong password")
		return false
	}
	return true
}

func (f *fakeDaemon) fixtureSystem() apiSystem {
	f.mu.Lock()
	webOff := f.webDisabled
	adminOn := f.adminEnabled
	nSessions := len(f.sessions)
	f.mu.Unlock()
	web := apiWebStatus{Enabled: !webOff, Running: !webOff, Listen: "0.0.0.0:443", Scheme: "https", TLS: true}
	adminSource := "none"
	if adminOn {
		adminSource = "web"
	}
	return apiSystem{
		Hostname:     "cardputer",
		Version:      "0.1.0-test",
		RootMode:     false,
		Gh0stOS:      !f.stock,
		Web:          web,
		AdminEnabled: adminOn,
		AdminSource:  adminSource,
		Sessions:     nSessions,
		TLSTailscale: true,
		TLS:          true,
		TLSCert:      &apiCertStatus{Fingerprint: strings.Repeat("ab", 32), NotAfter: time.Date(2027, 3, 21, 17, 8, 32, 0, time.UTC).Unix()},
		Overview: system.Overview{
			System: system.SystemInfo{Hostname: "cardputer", OS: "Debian 13", Kernel: "6.18.0", Arch: "arm64", Gh0stVersion: "0.7.1", UptimeSec: 7300},
			CPU:    system.CPUInfo{Cores: 2, UsagePercent: 12.5, Load1: 0.1, Load5: 0.2, Load15: 0.3},
			Memory: system.MemInfo{TotalKB: 400000, UsedKB: 100000, UsedPercent: 25},
			Disks:  []system.DiskUsage{{Mount: "/", Total: 8 << 30, Used: 2 << 30, Avail: 5 << 30, UsedPercent: 25}},
			Network: system.NetworkInfo{DefaultDev: "wlan0", Gateway: "192.168.1.1",
				Ifaces: []system.NetIface{{Name: "wlan0", Up: true, Addrs: []string{"192.168.1.148/24"}}}},
			Services: []system.ServiceStatus{{Name: "gh0st.service", Active: "active"}},
		},
		Update:     gh0st.UpdateState{Outcome: "ok", Channel: "stable", Packages: []gh0st.UpdatePackage{{Name: "libc6", From: "2.40", To: "2.41"}}},
		UpdateText: "2 updates", CtlAvailable: false, CtlPath: "/run/user/1000/gh0st-shell-ctl.sock",
		Listen: "0.0.0.0:8080", Lang: "en",
	}
}

func (f *fakeDaemon) fixtureProcs() system.ProcessSnapshot {
	return system.ProcessSnapshot{
		Total: 2, Running: 1, Sleeping: 1, Threads: 4,
		Load1: 0.12, Load5: 0.10, Load15: 0.05,
		MemTotalKB: 400000, MemUsedKB: 100000, MemPercent: 25,
		Processes: []system.ProcessInfo{
			{PID: 4242, PPID: 1, UID: 0, User: "root", State: "R", Threads: 2, CPUPercent: 12.5, MemPercent: 3.0, RSSKB: 12288, Name: "systemd", Command: "/lib/systemd/systemd --system"},
			{PID: 777, PPID: 1, UID: 1000, User: "steve", State: "S", Threads: 1, CPUPercent: 1.2, MemPercent: 1.0, RSSKB: 4096, Name: "sshd", Command: "sshd: steve@pts/0"},
		},
	}
}

func (f *fakeDaemon) fixtureServices() system.UnitSnapshot {
	units := []system.UnitInfo{
		{Name: "bad.service", Scope: "system", Description: "broken service", Load: "loaded", Active: "failed", Sub: "failed", UnitFileState: "static"},
		{Name: "ssh.service", Scope: "system", Description: "OpenSSH server", Load: "loaded", Active: "active", Sub: "running", UnitFileState: "enabled"},
		{Name: "tailscaled.service", Scope: "system", Description: "Tailscale", Load: "loaded", Active: "inactive", Sub: "dead", UnitFileState: "disabled"},
		{Name: "wisputer.service", Scope: "system", Description: "wisputer daemon", Load: "loaded", Active: "active", Sub: "running", UnitFileState: "enabled"},
		{Name: "gh0st.service", Scope: "user", Description: "Gh0st OS shell", Load: "loaded", Active: "active", Sub: "running", UnitFileState: "enabled"},
	}
	return system.UnitSnapshot{
		Units: units, Total: len(units), SystemCount: 4, UserCount: 1,
		Running: 3, Failed: 1, Enabled: 3,
		SystemAvailable: true, UserAvailable: true,
	}
}

func (f *fakeDaemon) fixtureApps() apiApps {
	return apiApps{
		CtlAvailable: true,
		Gh0stOS:      !f.stock,
		CtlPath:      "/run/user/1000/gh0st-shell-ctl.sock",
		Snapshot: gh0st.Snapshot{
			Apps: []gh0st.App{
				{Stem: "store", File: "store.desktop", Ours: true, Name: "Store", Exec: "/usr/bin/gh0st-store", IconKind: "symbol", Permissions: []string{"nettools"}},
				{Stem: "zero-weather", File: "zero-weather.desktop", Name: "Zero Weather", Exec: "/usr/share/APPLaunch/bin/zero-weather", Comment: "Forecast", BackgroundDeclared: true, IconKind: "png"},
				{Stem: "zerodesk", File: "zerodesk.desktop", Name: "ZeroDesk", Exec: "/usr/share/APPLaunch/bin/zerodesk", Comment: "Remote desktop", Permissions: []string{"nettools", "network"}},
				{Stem: "hidden-one", File: "hidden-one.desktop", Name: "Hidden", Exec: "/bin/true", NoDisplay: true},
			},
			States: map[string]gh0st.AppState{
				"store":        {Isolation: "built_in", RootAccess: "ask", PinIndex: -1, Running: "stopped"},
				"zero-weather": {Isolation: "sandboxed", Grants: gh0st.Grants{Network: true, Camera: true, Mic: true}, RootAccess: "ask", PinIndex: 0, Pinned: true, Running: "running", MemoryBytes: 2048, Background: true},
				"zerodesk":     {Isolation: "sandboxed", Grants: gh0st.Grants{Network: true, Camera: true, Mic: true, Nettools: false}, RootAccess: "ask", PinIndex: -1, Folder: "Dev", Running: "paused", Background: false, PIDs: 3},
				"hidden-one":   {Isolation: "sandboxed", RootAccess: "ask", PinIndex: -1, Running: "stopped"},
			},
			Pins:         []string{"zero-weather.desktop"},
			InputMethods: false,
		},
	}
}

func (f *fakeDaemon) fixtureStore() apiStore {
	return apiStore{
		View: gh0st.StoreView{
			Catalog: &gh0st.Catalog{Date: 1700000000, Expires: 1800000000, Apps: []gh0st.StoreApp{
				{Package: "acidzero", Version: "1.2.0", Size: 1 << 20, Category: "Games", Flags: "service,network", Title: "Acid Zero", Summary: "A game", Author: "Alice", Licence: "MIT", Desktop: "acidzero.desktop"},
				{Package: "zerodesk", Version: "0.10.0", Size: 2 << 20, Category: "Tools", Title: "ZeroDesk", Summary: "Remote thing", Author: "Bob", Licence: "MIT", Desktop: "zerodesk.desktop"},
			}},
			About: map[string]gh0st.AboutApp{
				"acidzero": {Description: "Line one\nLine two"},
			},
			State:     gh0st.StoreState{Refreshed: 1700000100, Outcome: "ok"},
			Installed: map[string]string{"acidzero": "1.2.0", "zerodesk": "0.1.0"},
			Updates:   []string{"zerodesk"},
		},
		Mirror:      "china",
		OutcomeText: "ok",
		Gh0stOS:     !f.stock,
		Snapshot:    f.fixtureApps().Snapshot,
	}
}

func (f *fakeDaemon) fixturePackages() apiPackages {
	return apiPackages{
		Gh0stOS:        !f.stock,
		TotalInstalled: 3,
		Packages: []apiPackage{
			{Name: "dpkg", Version: "1.22", Summary: "package manager", Protected: true, Reason: "system package", Removable: false},
			{Name: "zerodesk", Version: "0.1.0", Summary: "remote tool", Removable: true},
			{Name: "acidzero", Version: "1.2.0", Summary: "a game", Removable: true},
		},
		Update:     gh0st.UpdateState{Outcome: "ok", Channel: "stable", Grow: 4096, Packages: []gh0st.UpdatePackage{{Name: "libc6", From: "2.40", To: "2.41", Group: "system", Restart: "shell", Summary: "GNU C Library"}}},
		UpdateText: "checked ok",
	}
}

func (f *fakeDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case r.Method == "GET" && path == "/api/system":
		writeData(w, f.fixtureSystem())
	case r.Method == "GET" && path == "/api/sessions":
		f.mu.Lock()
		list := append([]apiSession(nil), f.sessions...)
		f.mu.Unlock()
		writeData(w, map[string]any{"sessions": list, "count": len(list)})
	case r.Method == "GET" && path == "/api/prefs":
		f.mu.Lock()
		lang := f.lang
		f.mu.Unlock()
		writeData(w, map[string]any{"lang": lang})
	case r.Method == "GET" && path == "/api/procs":
		writeData(w, f.fixtureProcs())
	case r.Method == "GET" && path == "/api/services":
		writeData(w, f.fixtureServices())
	case r.Method == "GET" && path == "/api/apps":
		writeData(w, f.fixtureApps())
	case r.Method == "GET" && path == "/api/store":
		writeData(w, f.fixtureStore())
	case r.Method == "GET" && path == "/api/packages":
		writeData(w, f.fixturePackages())
	case r.Method == "GET" && path == "/api/logs":
		src := r.URL.Query().Get("source")
		lines := []string{"gh0st user line 1", "gh0st user line 2", "HEADSTART-" + strings.Repeat("x", 70) + "-TAILMARK"}
		if src == "system" {
			lines = []string{"system line 1"}
		}
		writeData(w, gh0st.LogBatch{Source: src, Lines: lines})
	case r.Method == "POST":
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
		}
		action, _ := body["action"].(string)
		pw, _ := body["password"].(string)
		f.record(fakeCall{Path: path, Action: action, Password: pw})
		switch {
		case path == "/api/prefs":
			lang, _ := body["lang"].(string)
			f.mu.Lock()
			f.lang = lang
			f.mu.Unlock()
			writeData(w, map[string]any{"message": "Language preference saved"})
		case strings.HasPrefix(path, "/api/procs/") && strings.HasSuffix(path, "/signal"):
			if !f.authOrReject(w, pw) {
				return
			}
			writeData(w, map[string]any{"message": "Signal sent"})
		case path == "/api/services/action":
			if action == "" {
				action, _ = body["action"].(string)
			}
			scope, _ := body["scope"].(string)
			if scope == "system" && !f.authOrReject(w, pw) {
				return
			}
			writeData(w, map[string]any{"message": "Service action done"})
		case path == "/api/admin-password":
			pw, _ := body["password"].(string)
			if pw != f.password {
				writeErr(w, http.StatusUnauthorized, "wrong_password", "wrong password")
				return
			}
			f.mu.Lock()
			if clr, _ := body["clear"].(bool); clr {
				f.adminEnabled = false
			} else {
				np, _ := body["new_password"].(string)
				if len(np) < 8 {
					f.mu.Unlock()
					writeErr(w, http.StatusBadRequest, "bad_request", "The admin password needs at least 8 characters")
					return
				}
				f.adminEnabled = true
			}
			f.mu.Unlock()
			writeData(w, map[string]any{"message": "Admin password updated."})
		case path == "/api/cert/refresh":
			writeData(w, map[string]any{"message": "TLS certificate renewed."})
		case strings.HasPrefix(path, "/api/sessions/") && strings.HasSuffix(path, "/revoke") && r.Method == "POST":
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/sessions/"), "/revoke")
			f.mu.Lock()
			found := false
			out := f.sessions[:0]
			for _, s := range f.sessions {
				if s.ID == id {
					found = true
					continue
				}
				out = append(out, s)
			}
			f.sessions = out
			f.mu.Unlock()
			if !found {
				writeErr(w, http.StatusNotFound, "not_found", "Session not found or already expired.")
				return
			}
			writeData(w, map[string]any{"message": "Session revoked."})
		case path == "/api/web/toggle":
			enabled, _ := body["enabled"].(bool)
			f.mu.Lock()
			f.webDisabled = !enabled
			f.mu.Unlock()
			msg := "Web panel turned on"
			if !enabled {
				msg = "Web panel turned off"
			}
			writeData(w, map[string]any{"message": msg})
		case path == "/api/apps/reload":
			writeData(w, map[string]any{"message": "shell reloaded"})
		case strings.HasPrefix(path, "/api/apps/") && strings.HasSuffix(path, "/action"):
			if action == "isolation" || action == "nettools" || action == "root" {
				if !f.authOrReject(w, pw) {
					return
				}
			}
			writeData(w, map[string]any{"message": ""})
		case path == "/api/store/action":
			if action == "install" || action == "remove" || action == "upgrade" {
				if !f.authOrReject(w, pw) {
					return
				}
			}
			writeData(w, map[string]any{"message": ""})
		case path == "/api/system/update/action":
			if action == "install" {
				if !f.authOrReject(w, pw) {
					return
				}
			}
			writeData(w, map[string]any{"message": ""})
		case path == "/api/packages/remove":
			if !f.authOrReject(w, pw) {
				return
			}
			writeData(w, map[string]any{"message": ""})
		default:
			writeErr(w, http.StatusNotFound, "not_found", "unknown API")
		}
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
	base, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &Client{hc: &http.Client{Transport: rewriteRT{base}, Timeout: 5 * time.Second}}
}

func newTestModel(t *testing.T, lang i18n.Lang, compact bool, f *fakeDaemon) *Model {
	t.Helper()
	f.password = "pass4"
	m := NewModel(testClient(t, f), lang, compact)
	m.Update(tea.WindowSizeMsg{Width: 53, Height: 14})
	return m
}

// --- driving helpers ---------------------------------------------------------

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
	case "pgup":
		return tea.KeyMsg{Type: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyMsg{Type: tea.KeyPgDown}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
}

// execCmd runs cmd and returns the message, without waiting for timed commands
// (ticks are only used for flash expiry).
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

// drain runs cmd and feeds every resulting message back into the model,
// including messages of tea.BatchMsg. Depth is bounded.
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

// press sends a key and drains the returned command.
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

func viewLines(t *testing.T, m *Model) []string {
	t.Helper()
	v := m.View()
	if v == "" {
		t.Fatal("empty view")
	}
	return strings.Split(v, "\n")
}

func checkViewShape(t *testing.T, m *Model) {
	t.Helper()
	lines := viewLines(t, m)
	if len(lines) != m.layoutH {
		t.Errorf("view has %d lines, layoutH = %d", len(lines), m.layoutH)
	}
	for i, l := range lines {
		pl := plain(l)
		if w := runewidth.StringWidth(pl); w > m.layoutW {
			t.Errorf("line %d width %d > layoutW %d: %q", i, w, m.layoutW, pl)
		}
	}
}

// --- layout & primitives -----------------------------------------------------

func TestComputeLayoutCompactAndWide(t *testing.T) {
	m := NewModel(nil, i18n.EN, true)
	m.Update(tea.WindowSizeMsg{Width: 53, Height: 14})
	if m.layoutW != 53 || m.layoutH != 14 {
		t.Errorf("53x14 compact = %dx%d", m.layoutW, m.layoutH)
	}
	m.Update(tea.WindowSizeMsg{Width: 45, Height: 10})
	if m.layoutW != 45 || m.layoutH != 10 {
		t.Errorf("45x10 compact = %dx%d", m.layoutW, m.layoutH)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.layoutW != 53 || m.layoutH != 12 {
		t.Errorf("80x24 compact should fit the 320x144 panel at 6x12 cells, got %dx%d", m.layoutW, m.layoutH)
	}
	m.Update(tea.WindowSizeMsg{Width: 210, Height: 50})
	if m.layoutW > 53 || m.layoutH > 14 {
		t.Errorf("large compact = %dx%d, want capped at 53x14", m.layoutW, m.layoutH)
	}
	m.Update(tea.WindowSizeMsg{Width: 10, Height: 2})
	if m.layoutW != 20 || m.layoutH != 6 {
		t.Errorf("tiny compact = %dx%d, want 20x6 minimum", m.layoutW, m.layoutH)
	}
	wide := NewModel(nil, i18n.EN, false)
	wide.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if wide.layoutW != 100 || wide.layoutH != 30 {
		t.Errorf("wide 100x30 = %dx%d", wide.layoutW, wide.layoutH)
	}
	wide.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	if wide.layoutW != 120 {
		t.Errorf("wide 200 columns should cap at 120, got %d", wide.layoutW)
	}
	wide.Update(tea.WindowSizeMsg{Width: 5, Height: 1})
	if wide.layoutW != 20 || wide.layoutH != 6 {
		t.Errorf("tiny wide = %dx%d, want 20x6 minimum", wide.layoutW, wide.layoutH)
	}
}

func TestTextHelpers(t *testing.T) {
	if got := clip("hello world", 8); got != "hello w~" {
		t.Errorf("clip = %q", got)
	}
	if got := clip("short", 8); got != "short" {
		t.Errorf("clip passthrough = %q", got)
	}
	if got := pad("ab", 4, true); got != "  ab" {
		t.Errorf("right pad = %q", got)
	}
	if got := pad("abcdef", 4, false); got != "abc~" {
		t.Errorf("pad clips = %q", got)
	}
	// East Asian wide runes count as two cells.
	if w := textWidth("中文"); w != 4 {
		t.Errorf("textWidth(中文) = %d", w)
	}
	if got := clip("中文中文", 5); got != "中文~" {
		t.Errorf("clip wide = %q", got)
	}
	lines := wrapText("one two three four", 8)
	for _, l := range lines {
		if textWidth(l) > 8 {
			t.Errorf("wrap line too wide: %q", l)
		}
	}
	if strings.Join(lines, " ") != "one two three four" {
		t.Errorf("wrap changed words: %q", lines)
	}
	if got := humanBytes(int64(1536)); got != "1.5 KB" {
		t.Errorf("humanBytes(1536) = %q", got)
	}
	if got := humanBytes(uint64(5 << 30)); got != "5.0 GB" {
		t.Errorf("humanBytes(5GiB) = %q", got)
	}
	if got := humanBytes(2 << 20); got != "2.0 MB" {
		t.Errorf("humanBytes(int 2MiB) = %q", got)
	}
	if sgr(style{fg: cGrey, bg: bgSel}) != "\x1b[0;37;44m" {
		t.Errorf("grey on selection should use white (37): %q", sgr(style{fg: cGrey, bg: bgSel}))
	}
	if sgr(style{fg: cGreen, bg: cNone, bold: true}) != "\x1b[0;1;92m" {
		t.Errorf("green bold SGR = %q", sgr(style{fg: cGreen, bg: cNone, bold: true}))
	}
}

func TestChipBarPickAlternativesAndPositions(t *testing.T) {
	row := chipBar(53, []chip{
		{slot: 0, label: "← Back|Back|←", style: "main"},
		{slot: 1, label: "VeryLongLabel|Short|S", style: "danger"},
		{slot: 2, label: "OffChip", style: "off"},
	})
	pl := plain(row.render(53))
	if !strings.Contains(pl, "Back") || !strings.Contains(pl, "Short") || !strings.Contains(pl, "OffChip") {
		t.Errorf("chip bar did not choose fitting forms: %q", pl)
	}
	if strings.Contains(pl, "VeryLongLabel") {
		t.Errorf("chip bar used a label that does not fit: %q", pl)
	}
	// Never writes the last column.
	if len([]rune(pl)) > 52 {
		t.Errorf("chip bar wrote last column: %q", pl)
	}
	// Narrow width shrinks and falls back to later alternatives.
	narrow := plain(chipBar(20, []chip{{slot: 0, label: "← Back|Back|←", style: "main"}}).render(20))
	if !strings.Contains(narrow, "←") || strings.Contains(narrow, "Back") {
		t.Errorf("narrow chip bar should fall back to the shortest form: %q", narrow)
	}
}

// --- navigation & key flow ---------------------------------------------------

func TestRootNavigationAndLanguageToggle(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	checkViewShape(t, m)
	rootViewText := plain(m.View())
	for _, want := range []string{"wisputer", "Dashboard", "Apps", "M5 Store", "Packages", "Logs", "About", "Open"} {
		if !strings.Contains(rootViewText, want) {
			t.Errorf("root view missing %q:\n%s", want, rootViewText)
		}
	}
	// 5 = Open from the root action bar; fetches the dashboard.
	press(t, m, "5")
	if len(m.stack) != 2 {
		t.Fatalf("stack depth after open = %d", len(m.stack))
	}
	if _, ok := m.top().(*overviewView); !ok {
		t.Fatalf("top = %T, want overviewView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"cardputer", "Debian 13", "12.5%", "192.168.1.148/24", "Back"} {
		if !strings.Contains(text, want) {
			t.Errorf("overview missing %q:\n%s", want, text)
		}
	}
	checkViewShape(t, m)
	// 4 = Back to the root.
	press(t, m, "4")
	if len(m.stack) != 1 {
		t.Fatalf("stack depth after back = %d", len(m.stack))
	}
	// Language toggle L switches to Chinese immediately.
	press(t, m, "L")
	zh := plain(m.View())
	if !strings.Contains(zh, "仪表盘") || !strings.Contains(zh, "主菜单") {
		t.Errorf("L did not switch to Chinese:\n%s", zh)
	}
	if m.lang != i18n.ZH {
		t.Errorf("lang = %q", m.lang)
	}
	press(t, m, "L")
	if m.lang != i18n.EN {
		t.Errorf("lang after second L = %q", m.lang)
	}
	// 8 opens the root menu; Esc closes it.
	press(t, m, "8")
	if _, ok := m.top().(*menuView); !ok {
		t.Fatalf("expected menuView, top=%T", m.top())
	}
	if text := plain(m.View()); !strings.Contains(text, "Switch language") || !strings.Contains(text, "Quit") {
		t.Errorf("root menu missing entries:\n%s", text)
	}
	press(t, m, "esc")
	if len(m.stack) != 1 {
		t.Fatalf("esc did not close menu: depth=%d", len(m.stack))
	}
	// Help opens with ? and closes with 4.
	press(t, m, "?")
	if _, ok := m.top().(*helpView); !ok {
		t.Fatalf("? did not open help, top=%T", m.top())
	}
	press(t, m, "4")
	if len(m.stack) != 1 {
		t.Fatalf("4 did not close help: depth=%d", len(m.stack))
	}
	// q on the root quits.
	_, cmd := m.Update(keyMsg("q"))
	if msg := execCmd(cmd); msg != (tea.QuitMsg{}) && cmd == nil {
		t.Errorf("q on root did not return quit command: %v", msg)
	}
	if !m.quitting {
		t.Error("q on root did not set quitting")
	}
}

func TestAppsListFilterAndDetailFlow(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "5") // open dashboard? first select Apps via root navigation.
	press(t, m, "4")
	// Root order: Dashboard, Processes, Services, Apps, ... select Apps.
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	if _, ok := m.top().(*appsView); !ok {
		t.Fatalf("top = %T, want appsView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"ZeroDesk", "Zero Weather", "Store", "paused", "running", "pinned", "built-in"} {
		if !strings.Contains(text, want) {
			t.Errorf("apps list missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Hidden") {
		t.Errorf("NoDisplay app should be hidden from the list")
	}
	// F/X move like arrows: first item selected, X moves to the second.
	press(t, m, "X")
	if v := m.top().(*appsView); v.sel != 1 {
		t.Errorf("X did not move selection: sel=%d", v.sel)
	}
	press(t, m, "F")
	if v := m.top().(*appsView); v.sel != 0 {
		t.Errorf("F did not move selection: sel=%d", v.sel)
	}
	// "/" filter: typing digits and letters, Enter finishes and keeps filter.
	press(t, m, "/")
	if !m.top().Typing() {
		t.Fatal("filter did not enter typing state")
	}
	typeText(t, m, "wea")
	text = plain(m.View())
	if !strings.Contains(text, "Zero Weather") || strings.Contains(text, "ZeroDesk") {
		t.Errorf("filter did not narrow the list:\n%s", text)
	}
	if strings.Contains(text, "Back") || strings.Contains(text, "Open") {
		t.Errorf("chip bar should be hidden while typing:\n%s", text)
	}
	// While typing, digits are characters not soft keys.
	typeText(t, m, "4")
	if got := m.top().(*appsView).filter.text; got != "wea4" {
		t.Errorf("digit while typing = %q, want wea4", got)
	}
	press(t, m, "backspace")
	press(t, m, "enter")
	if m.top().Typing() {
		t.Error("Enter did not finish filter editing")
	}
	if got := m.top().(*appsView).filter.text; got != "wea" {
		t.Errorf("filter text after Enter = %q", got)
	}
	// Back clears filter first (stays on Apps), then goes to root.
	press(t, m, "4")
	if len(m.stack) != 2 || m.top().(*appsView).filter.text != "" {
		t.Errorf("4 should clear filter and stay on Apps")
	}
	press(t, m, "4")
	if len(m.stack) != 1 {
		t.Errorf("second 4 should return to root")
	}
	// Reopen Apps (the root selection stays on Apps) and go to Zero Weather
	// details (second visible app).
	press(t, m, "enter")
	press(t, m, "down")
	if v := m.top().(*appsView); v.sel != 1 {
		t.Fatalf("sel = %d", v.sel)
	}
	press(t, m, "enter")
	detail, ok := m.top().(*appDetailView)
	if !ok || detail.stem != "zero-weather" {
		t.Fatalf("detail top = %T stem=%v", m.top(), detail)
	}
	text = plain(m.View())
	for _, want := range []string{"zero-weather.desktop", "Zero Weather", "sandboxed", "Network", "Camera", "Microphone", "Pinned", "running"} {
		if !strings.Contains(text, want) {
			t.Errorf("detail missing %q:\n%s", want, text)
		}
	}
	// The folder field accepts input through the input overlay (d, because
	// f/x are the list up/down keys).
	press(t, m, "d")
	if _, ok := m.top().(*inputView); !ok {
		t.Fatalf("d did not open folder input, top=%T", m.top())
	}
	typeText(t, m, "Tools")
	press(t, m, "enter")
	if _, ok := m.top().(*appDetailView); !ok {
		t.Fatalf("folder submit did not return to detail, top=%T", m.top())
	}
	if call := f.lastCall(); call.Action != "folder" || call.Path != "/api/apps/zero-weather/action" {
		t.Errorf("folder call = %+v", call)
	}
}

func TestIsolationPasswordFlow(t *testing.T) {
	f := &fakeDaemon{password: "pass4"}
	f.password = "pass4"
	m := newTestModel(t, i18n.EN, true, f)
	// Go to Apps (fourth root item), open ZeroDesk (third visible app) details.
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	detail, ok := m.top().(*appDetailView)
	if !ok || detail.stem != "zerodesk" {
		t.Fatalf("top=%T, want zerodesk detail", m.top())
	}
	// "i" toggles isolation; for a sandboxed app this asks for confirmation.
	press(t, m, "i")
	confirm, ok := m.top().(*confirmView)
	if !ok {
		t.Fatalf("expected confirmView, top=%T", m.top())
	}
	text := plain(m.View())
	if !strings.Contains(text, "Turn isolation off?") || !strings.Contains(text, "No") || !strings.Contains(text, "Yes") {
		t.Errorf("confirm view missing text/actions:\n%s", text)
	}
	// 5 = No cancels without calling the daemon.
	press(t, m, "5")
	if len(f.calls) != 0 {
		t.Fatalf("cancel called the daemon: %+v", f.calls)
	}
	if _, ok := m.top().(*appDetailView); !ok {
		t.Fatalf("No did not return to detail: %T", m.top())
	}
	_ = confirm
	// Again, this time 7 = Yes.
	press(t, m, "i")
	press(t, m, "7")
	pv, ok := m.top().(*passwordView)
	if !ok {
		t.Fatalf("expected passwordView after reauth, top=%T", m.top())
	}
	if len(pv.value) != 0 {
		t.Errorf("password buffer not empty at start")
	}
	// Wrong password first.
	typeText(t, m, "wrong")
	view := plain(m.View())
	if strings.Contains(view, "wrong") || strings.Contains(view, "wrong*") {
		t.Errorf("password echoed in clear:\n%s", view)
	}
	if !strings.Contains(view, "*****") {
		t.Errorf("password should be masked:\n%s", view)
	}
	if strings.Contains(view, "Back") || strings.Contains(view, "Open") {
		t.Errorf("chip bar visible while typing password:\n%s", view)
	}
	press(t, m, "enter")
	pv2, ok := m.top().(*passwordView)
	if !ok {
		t.Fatalf("expected passwordView after wrong password, top=%T", m.top())
	}
	if pv2.errMsg == "" || !strings.Contains(plain(m.View()), "Wrong device password") {
		t.Errorf("wrong password error not shown:\n%s", plain(m.View()))
	}
	if len(pv2.value) != 0 {
		t.Errorf("password buffer retained after failure")
	}
	// Correct password: digits typed while in the password field must be
	// treated as characters.
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*appDetailView); !ok {
		t.Fatalf("after success top = %T, want detail", m.top())
	}
	last := f.lastCall()
	if last.Action != "isolation" || last.Password != "pass4" || !strings.Contains(last.Path, "/api/apps/zerodesk/action") {
		t.Errorf("helper call = %+v", last)
	}
	// Successful action shows a flash on the title row and refreshes.
	if !strings.Contains(plain(m.View()), "Done") {
		t.Errorf("no completion flash after action:\n%s", plain(m.View()))
	}
	checkViewShape(t, m)
}

func TestConfirmKeysAndMenuDirectShortcut(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter") // apps
	press(t, m, "8")     // menu
	menu, ok := m.top().(*menuView)
	if !ok {
		t.Fatalf("top = %T, want menu", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"Details", "Open / focus", "Pin / unpin", "Reload shell config", "Back"} {
		if !strings.Contains(text, want) {
			t.Errorf("apps menu missing %q:\n%s", want, text)
		}
	}
	_ = menu
	// Esc closes the menu without running anything.
	press(t, m, "esc")
	if _, ok := m.top().(*appsView); !ok {
		t.Fatalf("top = %T, want appsView", m.top())
	}
	// y confirms a synthetic confirm view, n cancels.
	ran := false
	confirm := newConfirmView("Q?", "Proceed?", func(m *Model) tea.Cmd { ran = true; return nil })
	m.push(confirm)
	press(t, m, "n")
	if ran || len(m.stack) != 2 {
		t.Errorf("n should cancel: ran=%v depth=%d", ran, len(m.stack))
	}
	m.push(newConfirmView("Q?", "Proceed?", func(m *Model) tea.Cmd { ran = true; return nil }))
	press(t, m, "y")
	if !ran || len(m.stack) != 2 {
		t.Errorf("y should confirm: ran=%v depth=%d", ran, len(m.stack))
	}
}

func TestStoreDetailAndRemoveConfirm(t *testing.T) {
	f := &fakeDaemon{password: "pass4"}
	m := newTestModel(t, i18n.EN, true, f)
	// Root: Store is the fifth item.
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	if _, ok := m.top().(*storeView); !ok {
		t.Fatalf("top = %T, want storeView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"Acid Zero", "ZeroDesk", "update", "installed", "1.2.0", "0.10.0", "china"} {
		if !strings.Contains(text, want) {
			t.Errorf("store view missing %q:\n%s", want, text)
		}
	}
	// Move to zerodesk (has an update) and open details.
	press(t, m, "down")
	press(t, m, "enter")
	detail, ok := m.top().(*storeDetailView)
	if !ok || detail.pkg != "zerodesk" {
		t.Fatalf("top = %T, want store detail for zerodesk", m.top())
	}
	text = plain(m.View())
	for _, want := range []string{"zerodesk", "0.10.0", "Tools", "Bob", "installed 0.1.0", "update available"} {
		if !strings.Contains(text, want) {
			t.Errorf("store detail missing %q:\n%s", want, text)
		}
	}
	// 6 = Remove opens the confirmation; 5 = No aborts with no daemon call.
	press(t, m, "6")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("remove did not open confirm: %T", m.top())
	}
	press(t, m, "5")
	if len(f.calls) != 0 {
		t.Errorf("cancelled remove called daemon: %+v", f.calls)
	}
	// Filter on the store list.
	press(t, m, "4")
	if _, ok := m.top().(*storeView); !ok {
		t.Fatalf("back from store detail: %T", m.top())
	}
	press(t, m, "/")
	typeText(t, m, "acid")
	text = plain(m.View())
	if !strings.Contains(text, "Acid Zero") || strings.Contains(text, "ZeroDesk") {
		t.Errorf("store filter wrong:\n%s", text)
	}
	if !strings.Contains(text, "match") {
		t.Errorf("store filter bar missing match count:\n%s", text)
	}
	press(t, m, "enter")
	press(t, m, "4") // clears filter
}

func TestPackagesLogsAndSystemUpdateFlow(t *testing.T) {
	f := &fakeDaemon{password: "pass4"}
	m := newTestModel(t, i18n.EN, true, f)
	// Root: Packages is the sixth item.
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	pk, ok := m.top().(*packagesView)
	if !ok {
		t.Fatalf("top = %T, want packagesView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"dpkg", "protected", "zerodesk", "acidzero", "1.22", "System updates"} {
		if !strings.Contains(text, want) {
			t.Errorf("packages view missing %q:\n%s", want, text)
		}
	}
	// First row is dpkg (protected): 5 is disabled and does nothing.
	press(t, m, "5")
	if len(m.stack) != 2 {
		t.Errorf("protected remove should not open a confirm: depth=%d", len(m.stack))
	}
	// Select zerodesk and press 5: confirmation, then 7 = Yes, then password.
	press(t, m, "down")
	press(t, m, "5")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("remove did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("remove did not ask for password: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*packagesView); !ok {
		// The model pops the password view before the action result; a failed
		// action would leave a notice view on top.
		t.Fatalf("remove flow top = %T, want packagesView", m.top())
	}
	call := f.lastCall()
	if call.Path != "/api/packages/remove" || call.Action != "" || call.Password != "pass4" {
		t.Errorf("remove call = %+v", call)
	}
	_ = pk
	// "u" switches to the update list view.
	press(t, m, "u")
	text = plain(m.View())
	if !strings.Contains(text, "libc6") || !strings.Contains(text, "2.40") || !strings.Contains(text, "2.41") {
		t.Errorf("update list missing packages:\n%s", text)
	}
	// 7 = Install in the update view asks for the password via confirm.
	press(t, m, "7")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("install updates did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("install updates did not ask for password: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if call := f.lastCall(); call.Path != "/api/system/update/action" || call.Action != "install" || call.Password != "pass4" {
		t.Errorf("update install call = %+v", call)
	}
	// TestViewShapeAcrossSizes and this test rely on back semantics: 4 leaves
	// the update sub-view, then leaves the packages page (root selection is
	// still Packages).
	press(t, m, "4")
	if v, ok := m.top().(*packagesView); !ok || v.showUpdates {
		t.Errorf("4 should leave update sub-view, top=%T", m.top())
	}
	press(t, m, "4")
	if len(m.stack) != 1 {
		t.Errorf("expected root, depth=%d", len(m.stack))
	}
	// Logs is the fifth root item (Packages is currently selected).
	press(t, m, "down")
	press(t, m, "enter")
	if _, ok := m.top().(*logsView); !ok {
		t.Fatalf("top = %T, want logsView", m.top())
	}
	text = plain(m.View())
	if !strings.Contains(text, "gh0st user line 1") {
		t.Errorf("logs view missing lines:\n%s", text)
	}
	// 6 switches to the system journal.
	press(t, m, "6")
	if text = plain(m.View()); !strings.Contains(text, "system line 1") {
		t.Errorf("system logs not loaded:\n%s", text)
	}
	if v := m.top().(*logsView); v.source != "system" {
		t.Errorf("source = %q", v.source)
	}
}

func TestAboutAndEnglishHasNoUntranslatedChinese(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	// About is the last root item.
	for i := 0; i < 7; i++ {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("top = %T, want aboutView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"About wisputer", "0.1.0-test", "cardputer", "0.0.0.0:8080", "Admin", "configured", "Language", "English"} {
		if !strings.Contains(text, want) {
			t.Errorf("about missing %q:\n%s", want, text)
		}
	}
	// Check every main page in English for accidental untranslated Chinese.
	views := func() []view {
		pv := system.ProcessInfo{PID: 42, PPID: 1, UID: 0, User: "root", State: "S", Threads: 1, CPUPercent: 1.5, MemPercent: 2.0, RSSKB: 2048, Name: "init", Command: "/sbin/init"}
		su := system.UnitInfo{Name: "ssh.service", Scope: "system", Description: "OpenSSH server", Load: "loaded", Active: "active", Sub: "running", UnitFileState: "enabled"}
		return []view{newOverviewView(), newProcessesView(), newServicesView(), newProcDetailView(pv), newServiceDetailView(su), newAppsView(), newAppDetailView("zerodesk"), newStoreView(), newStoreDetailView("zerodesk", "china"), newPackagesView(), newLogsView(), newAboutView(), newHelpView()}
	}
	for _, v := range views() {
		mm := newTestModel(t, i18n.EN, true, f)
		mm.stack = []view{v}
		drain(t, mm, v.Init(mm))
		rendered := plain(mm.View())
		// The language menu entry legitimately names both languages.
		rendered = strings.ReplaceAll(rendered, "中文/English", "")
		for _, r := range rendered {
			if r >= 0x4e00 && r <= 0x9fff {
				t.Errorf("%T English view contains Chinese text:\n%s", v, plain(mm.View()))
				break
			}
		}
		checkViewShape(t, mm)
	}
	// Every page renders in Chinese too.
	zh := newTestModel(t, i18n.ZH, true, f)
	zh.stack = []view{newAppsView()}
	drain(t, zh, zh.top().Init(zh))
	zt := plain(zh.View())
	for _, want := range []string{"打开", "停止", "置顶", "应用"} {
		if !strings.Contains(zt, want) {
			t.Errorf("Chinese apps view missing %q:\n%s", want, zt)
		}
	}
}

func TestViewShapeAcrossSizes(t *testing.T) {
	f := &fakeDaemon{}
	for _, compact := range []bool{true, false} {
		for _, sz := range [][2]int{{53, 14}, {45, 10}, {80, 24}, {20, 6}} {
			m := NewModel(testClient(t, f), i18n.EN, compact)
			m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			checkViewShape(t, m)
			// Open apps and a detail page under each size.
			press(t, m, "down")
			press(t, m, "down")
			press(t, m, "down")
			press(t, m, "enter")
			checkViewShape(t, m)
			press(t, m, "enter")
			checkViewShape(t, m)
		}
	}
}

func TestStoreSettingsMenuControlsGh0stApp(t *testing.T) {
	f := &fakeDaemon{password: "pass4"}
	m := newTestModel(t, i18n.EN, true, f)
	// Root: Store is the fifth item; open the installed zerodesk app (second).
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	press(t, m, "down")
	press(t, m, "enter")
	if v, ok := m.top().(*storeDetailView); !ok || v.pkg != "zerodesk" {
		t.Fatalf("top = %T, want store detail for zerodesk", m.top())
	}
	text := plain(m.View())
	if !strings.Contains(text, "zerodesk") || !strings.Contains(text, "0.10.0") || !strings.Contains(text, "installed 0.1.0") {
		t.Errorf("store detail base rows wrong:\n%s", text)
	}
	// Scroll through the Gh0st OS settings summary appended to the rows.
	seen := plain(m.View())
	for i := 0; i < 18; i++ {
		press(t, m, "down")
		seen += plain(m.View())
	}
	for _, want := range []string{"Isolation", "Background", "Root access", "Permissions", "Settings"} {
		if !strings.Contains(seen, want) {
			t.Errorf("store detail missing settings summary %q:\n%s", want, seen)
		}
	}
	// Menu lists the Gh0st OS app settings.
	press(t, m, "8")
	menu, ok := m.top().(*menuView)
	if !ok {
		t.Fatalf("top = %T, want menu", m.top())
	}
	var labels []string
	for _, it := range menu.items {
		labels = append(labels, it.Label)
	}
	joined := strings.Join(labels, "\n")
	for _, want := range []string{"Turn isolation off", "Network", "Camera", "Microphone", "Direct keyboard", "Run in background", "Root access", "Pin / unpin", "Set folder"} {
		if !strings.Contains(joined, want) {
			t.Errorf("store settings menu missing %q:\n%s", want, joined)
		}
	}
	// Items: install, remove, isolation off, network, camera, mic, direct
	// keyboard, background, root, pin, folder, ... Select isolation off.
	isoIdx := -1
	for i, it := range menu.items {
		if strings.HasPrefix(it.Label, "Turn isolation off") {
			isoIdx = i
		}
	}
	if isoIdx < 0 {
		t.Fatal("no isolation item in menu")
	}
	// Move selection until isolation is selected, then activate.
	for i := 0; i < isoIdx; i++ {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("isolation off did not ask for confirmation: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("isolation off did not require password: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*storeDetailView); !ok {
		t.Fatalf("after isolation action top = %T, want store detail", m.top())
	}
	call := f.lastCall()
	if call.Path != "/api/apps/zerodesk/action" || call.Action != "isolation" || call.Password != "pass4" {
		t.Errorf("store settings isolation call = %+v", call)
	}
	// A non-password setting (background) is sent directly from the menu.
	press(t, m, "8")
	menu, ok = m.top().(*menuView)
	if !ok {
		t.Fatalf("top = %T, want menu", m.top())
	}
	bgIdx := -1
	for i, it := range menu.items {
		if strings.HasPrefix(it.Label, "Run in background") {
			bgIdx = i
		}
	}
	if bgIdx < 0 {
		t.Fatalf("background item missing")
	}
	for i := 0; i < bgIdx; i++ {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*storeDetailView); !ok {
		t.Fatalf("after background action top = %T", m.top())
	}
	call = f.lastCall()
	if call.Path != "/api/apps/zerodesk/action" || call.Action != "background" || call.Password != "" {
		t.Errorf("store settings background call = %+v", call)
	}
}

func TestStockSystemHidesGh0stControls(t *testing.T) {
	f := &fakeDaemon{stock: true}
	m := newTestModel(t, i18n.EN, true, f)
	// Apps list on stock: shows apps but no Gh0st state/flags or action chips.
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	text := plain(m.View())
	if !strings.Contains(text, "ZeroDesk") || !strings.Contains(text, "stock Cardputer Zero") {
		t.Errorf("stock apps list wrong:\n%s", text)
	}
	if strings.Contains(text, "sandboxed") || strings.Contains(text, "paused") || strings.Contains(text, "built-in") {
		t.Errorf("stock apps list shows Gh0st state:\n%s", text)
	}
	if strings.Contains(text, "Stop") || strings.Contains(text, "Pin") || strings.Contains(text, "Unpin") {
		t.Errorf("stock apps list shows Gh0st action chips:\n%s", text)
	}
	// App detail on stock: select ZeroDesk and verify no isolation cards.
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	text = plain(m.View())
	for _, want := range []string{"ZeroDesk", "APPLaunch", "Stock Cardputer Zero system", "Exec"} {
		if !strings.Contains(text, want) {
			t.Errorf("stock app detail missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Turn isolation off") || strings.Contains(text, "Root access") || strings.Contains(text, "Run in background") {
		t.Errorf("stock app detail shows Gh0st settings:\n%s", text)
	}
	// Back to root (Apps stays selected), open Store: stock notice.
	press(t, m, "4")
	press(t, m, "4")
	press(t, m, "down")
	press(t, m, "enter")
	text = plain(m.View())
	if !strings.Contains(text, "available only on Gh0st OS") {
		t.Errorf("stock store view missing notice:\n%s", text)
	}
	if strings.Contains(text, "Acid Zero") || strings.Contains(text, "Refresh") {
		t.Errorf("stock store view shows catalog/actions:\n%s", text)
	}
	// Packages: installed list works, update actions hidden.
	press(t, m, "4")
	press(t, m, "down")
	press(t, m, "enter")
	text = plain(m.View())
	if !strings.Contains(text, "dpkg") || strings.Contains(text, "System updates:") {
		t.Errorf("stock packages view wrong:\n%s", text)
	}
	if strings.Contains(text, "Check") || strings.Contains(text, "Install") {
		t.Errorf("stock packages view shows update chips:\n%s", text)
	}
	// About shows the stock platform, not the Gh0st shell ctl row.
	press(t, m, "4")
	press(t, m, "down")
	press(t, m, "down")
	press(t, m, "enter")
	text = plain(m.View())
	if !strings.Contains(text, "Stock Cardputer Zero system") {
		t.Errorf("stock about missing platform:\n%s", text)
	}
	if strings.Contains(text, "Shell ctl") || strings.Contains(text, "Updates") {
		t.Errorf("stock about shows Gh0st rows:\n%s", text)
	}
}

func TestAboutWebPanelSwitch(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	// Open About from the root menu (Web panel switch entry) or the last page.
	for i := 0; i < 7; i++ {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("top = %T, want aboutView", m.top())
	}
	text := plain(m.View())
	if !strings.Contains(text, "Web panel") || !strings.Contains(text, "https://0.0.0.0:443") || !strings.Contains(text, "Web off") {
		t.Errorf("about view missing web panel status or switch:\n%s", text)
	}
	// 7 turns the web panel off after a confirmation; the TUI stays on About.
	press(t, m, "7")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("turning off web panel did not confirm: %T", m.top())
	}
	if !strings.Contains(plain(m.View()), "Turn off the web panel?") {
		t.Errorf("web off confirmation text missing")
	}
	press(t, m, "7")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("after web toggle top = %T, want aboutView", m.top())
	}
	call := f.lastCall()
	if call.Path != "/api/web/toggle" || call.Password != "" {
		t.Errorf("web toggle call = %+v", call)
	}
	text = plain(m.View())
	if !strings.Contains(text, "off (press 7 to turn on)") || !strings.Contains(text, "Web on") {
		t.Errorf("about view did not show stopped web panel:\n%s", text)
	}
	// The TUI keeps working while the web panel is off; 7 turns it back on
	// without a password prompt.
	press(t, m, "7")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("turning on web panel left top = %T", m.top())
	}
	text = plain(m.View())
	if !strings.Contains(text, "running · https://0.0.0.0:443") || !strings.Contains(text, "Web off") {
		t.Errorf("about view did not show running web panel:\n%s", text)
	}
	// Root menu opens the About page that hosts the switch.
	press(t, m, "4")
	if len(m.stack) != 1 {
		t.Fatalf("expected root, depth=%d", len(m.stack))
	}
	press(t, m, "8")
	menu, ok := m.top().(*menuView)
	if !ok {
		t.Fatalf("top = %T, want root menu", m.top())
	}
	found := false
	for i, it := range menu.items {
		if it.Label == "Web panel status & switch" {
			found = true
			menu.sel = i
		}
	}
	if !found {
		t.Fatalf("root menu missing web panel entry")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("root menu web panel entry opened %T", m.top())
	}
}

func TestAboutCertAdminPasswordAndSessions(t *testing.T) {
	f := &fakeDaemon{
		sessions: []apiSession{
			{ID: "sess0001", Kind: "device", IP: "192.168.1.9", UserAgent: "BrowserA", LastSeen: time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)},
			{ID: "sess0002", Kind: "admin", IP: "192.168.1.10", UserAgent: "BrowserB", LastSeen: time.Date(2026, 12, 22, 1, 3, 4, 0, time.UTC)},
		},
	}
	m := newTestModel(t, i18n.EN, true, f)
	for i := 0; i < 7; i++ {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("top = %T, want aboutView", m.top())
	}
	text := plain(m.View())
	// Certificate details are visible and the menu offers renewal.
	wantExpiry := "valid until " + time.Date(2027, 3, 21, 17, 8, 32, 0, time.UTC).Local().Format("2006-01-02 15:04")
	if !strings.Contains(text, wantExpiry) || !strings.Contains(text, "Tailscale") || !strings.Contains(text, "Admin") {
		t.Errorf("about view missing certificate/admin details:\n%s", text)
	}
	press(t, m, "c")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("cert renew did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("after cert renew top = %T", m.top())
	}
	if call := f.lastCall(); call.Path != "/api/cert/refresh" {
		t.Errorf("cert renew call = %+v", call)
	}
	if !strings.Contains(plain(m.View()), "TLS certificate renewed.") {
		t.Errorf("cert renew flash missing:\n%s", plain(m.View()))
	}

	// Set the admin password: masked new password, repeat, then device password.
	press(t, m, "a")
	if _, ok := m.top().(*inputView); !ok {
		t.Fatalf("a did not open the new admin password prompt: %T", m.top())
	}
	typeText(t, m, "newadmin1")
	view := plain(m.View())
	if strings.Contains(view, "newadmin1") || !strings.Contains(view, "*********") {
		t.Errorf("new admin password is not masked:\n%s", view)
	}
	press(t, m, "enter")
	if _, ok := m.top().(*inputView); !ok {
		t.Fatalf("second admin password prompt missing: %T", m.top())
	}
	// Mismatch repeats the first prompt with an error.
	typeText(t, m, "newadmin2")
	press(t, m, "enter")
	if pv, ok := m.top().(*inputView); !ok || pv.errMsg == "" {
		t.Fatalf("mismatch should re-prompt with an error: %T", m.top())
	}
	typeText(t, m, "newadmin1")
	press(t, m, "enter")
	typeText(t, m, "newadmin1")
	press(t, m, "enter")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("device password prompt missing: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("after admin password change top = %T", m.top())
	}
	call := f.lastCall()
	if call.Path != "/api/admin-password" || call.Password != "pass4" {
		t.Errorf("admin password call = %+v", call)
	}
	f.mu.Lock()
	enabled := f.adminEnabled
	f.mu.Unlock()
	if !enabled {
		t.Errorf("admin password not enabled in fake daemon")
	}
	if !strings.Contains(plain(m.View()), "configured (web settings)") {
		t.Errorf("about view does not show configured admin password:\n%s", plain(m.View()))
	}

	// Browser sessions view: list, confirm, revoke through the API.
	press(t, m, "m")
	if _, ok := m.top().(*sessionsView); !ok {
		t.Fatalf("m did not open sessions: %T", m.top())
	}
	text = plain(m.View())
	if !strings.Contains(text, "192.168.1.9") || !strings.Contains(text, "BrowserA") || !strings.Contains(text, "device") {
		t.Errorf("sessions view missing rows:\n%s", text)
	}
	press(t, m, "d")
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("revoke did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*sessionsView); !ok {
		t.Fatalf("after revoke top = %T", m.top())
	}
	call = f.lastCall()
	if call.Path != "/api/sessions/sess0001/revoke" {
		t.Errorf("revoke call = %+v", call)
	}
	if f.sessionsLeft() != 1 {
		t.Errorf("sessions left = %d, want 1", f.sessionsLeft())
	}
	if text = plain(m.View()); strings.Contains(text, "192.168.1.9") || !strings.Contains(text, "192.168.1.10") {
		t.Errorf("sessions list not refreshed after revoke:\n%s", text)
	}

	// Clear the admin password from About; d asks for the device password.
	press(t, m, "4") // back to About
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("back from sessions = %T", m.top())
	}
	press(t, m, "d")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("d did not ask for the device password: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*aboutView); !ok {
		t.Fatalf("after clear top = %T", m.top())
	}
	if call = f.lastCall(); call.Path != "/api/admin-password" {
		t.Errorf("clear call = %+v", call)
	}
	f.mu.Lock()
	enabled = f.adminEnabled
	f.mu.Unlock()
	if enabled {
		t.Errorf("admin password not cleared in fake daemon")
	}
}

func (f *fakeDaemon) sessionsLeft() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sessions)
}

func TestDetectLangEnv(t *testing.T) {
	t.Setenv("WISPUTER_LANG", "en-US")
	if got := DetectLang(); got != i18n.EN {
		t.Errorf("WISPUTER_LANG en = %q", got)
	}
	t.Setenv("WISPUTER_LANG", "zh_CN.UTF-8")
	if got := DetectLang(); got != i18n.ZH {
		t.Errorf("WISPUTER_LANG zh = %q", got)
	}
}

// --- language preference, logs panning, task manager & services ------------

func TestLanguagePreferencePersistedAndRestored(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "L")
	if m.lang != i18n.ZH {
		t.Fatalf("lang after L = %q, want zh", m.lang)
	}
	f.mu.Lock()
	saved := f.lang
	f.mu.Unlock()
	if saved != "zh" {
		t.Fatalf("fake daemon saved lang = %q, want zh", saved)
	}
	if call := f.lastCall(); call.Path != "/api/prefs" {
		t.Fatalf("prefs save call = %+v", call)
	}
	// A fresh model starts in English, then Model.Init loads the saved Chinese
	// preference from the daemon.
	m2 := NewModel(testClient(t, f), i18n.EN, true)
	m2.Update(tea.WindowSizeMsg{Width: 53, Height: 14})
	drain(t, m2, m2.Init())
	if m2.lang != i18n.ZH {
		t.Fatalf("restored lang = %q, want zh", m2.lang)
	}
	if text := plain(m2.View()); !strings.Contains(text, "仪表盘") {
		t.Errorf("restored view not Chinese:\n%s", text)
	}
	// An explicit --lang (fixed) keeps its language despite the saved value.
	m3 := NewModelFixedLang(testClient(t, f), i18n.EN, true)
	m3.Update(tea.WindowSizeMsg{Width: 53, Height: 14})
	drain(t, m3, m3.Init())
	if m3.lang != i18n.EN {
		t.Errorf("fixed lang = %q, want en", m3.lang)
	}
}

func TestLogsHorizontalScrolling(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	for i := 0; i < 6; i++ { // Logs is root item 7 (index 6)
		press(t, m, "down")
	}
	press(t, m, "enter")
	lv, ok := m.top().(*logsView)
	if !ok {
		t.Fatalf("top = %T, want logsView", m.top())
	}
	text := plain(m.View())
	if !strings.Contains(text, "HEADSTART") || strings.Contains(text, "TAILMARK") {
		t.Fatalf("initial log view wrong:\n%s", text)
	}
	// Chip key 7 pans right; four presses show the clipped tail.
	for i := 0; i < 4; i++ {
		press(t, m, "7")
	}
	if lv.hscroll != 37 {
		t.Fatalf("hscroll = %d, want 37 (line width 89 - 52)", lv.hscroll)
	}
	text = plain(m.View())
	if !strings.Contains(text, "TAILMARK") || strings.Contains(text, "HEADSTART") {
		t.Fatalf("panned log view wrong (hscroll=%d):\n%s", lv.hscroll, text)
	}
	if !strings.Contains(plain(m.View()), "x37") {
		t.Errorf("right status missing x offset:\n%s", plain(m.View()))
	}
	// Left/right arrow keys pan the logs instead of leaving the view.
	press(t, m, "left")
	if lv.hscroll != 33 {
		t.Errorf("left arrow hscroll = %d, want 33", lv.hscroll)
	}
	press(t, m, "right")
	if lv.hscroll != 37 {
		t.Errorf("right arrow hscroll = %d, want 37", lv.hscroll)
	}
	// z/c also pan, matching the device's left/right keys.
	press(t, m, "z")
	if lv.hscroll != 33 {
		t.Errorf("z hscroll = %d, want 33", lv.hscroll)
	}
	if _, ok := m.top().(*logsView); !ok {
		t.Fatalf("z left the logs view while panned: %T", m.top())
	}
	press(t, m, "c")
	if lv.hscroll != 37 {
		t.Errorf("c hscroll = %d, want 37", lv.hscroll)
	}
	press(t, m, "0")
	if lv.hscroll != 0 {
		t.Errorf("0 hscroll = %d, want 0", lv.hscroll)
	}
	if text = plain(m.View()); !strings.Contains(text, "HEADSTART") {
		t.Errorf("resetting hscroll did not restore line start:\n%s", text)
	}
	// At the line start, z backs out to the root as usual.
	press(t, m, "z")
	if _, ok := m.top().(*logsView); ok {
		t.Fatalf("z at column zero should leave logs")
	}
}

func TestProcessesTaskManagerFlow(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "down") // Processes is root item 2 (index 1)
	press(t, m, "enter")
	pv, ok := m.top().(*processesView)
	if !ok {
		t.Fatalf("top = %T, want processesView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"4242", "root", "systemd", "12.5", "sshd", "steve", "tasks 2", "load 0.12"} {
		if !strings.Contains(text, want) {
			t.Errorf("process view missing %q:\n%s", want, text)
		}
	}
	// s cycles the sort mode.
	press(t, m, "s")
	if pv.sortDef().key != "mem" {
		t.Fatalf("sort after s = %q, want mem", pv.sortDef().key)
	}
	if !strings.Contains(plain(m.View()), "Sort: MEM") {
		t.Errorf("sort flash missing:\n%s", plain(m.View()))
	}
	// / filters rows by command/user/pid.
	press(t, m, "/")
	typeText(t, m, "ssh")
	press(t, m, "enter")
	text = plain(m.View())
	if !strings.Contains(text, "sshd") || strings.Contains(text, "systemd") {
		t.Errorf("process filter wrong:\n%s", text)
	}
	press(t, m, "4") // clear filter
	if _, ok := m.top().(*processesView); !ok {
		t.Fatalf("4 should clear filter and stay in processes: %T", m.top())
	}
	// Enter opens process details.
	press(t, m, "enter")
	if _, ok := m.top().(*procDetailView); !ok {
		t.Fatalf("enter did not open process detail: %T", m.top())
	}
	text = plain(m.View())
	for _, want := range []string{"PID", "4242", "systemd", "/lib/systemd/systemd --system", "Threads"} {
		if !strings.Contains(text, want) {
			t.Errorf("process detail missing %q:\n%s", want, text)
		}
	}
	press(t, m, "4") // back to list
	// Signal flow: k opens the signal menu, KILL asks for confirmation and then
	// the device password because the fake daemon requires it.
	press(t, m, "k")
	if _, ok := m.top().(*menuView); !ok {
		t.Fatalf("k did not open signal menu: %T", m.top())
	}
	press(t, m, "k") // hint k = force kill
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("signal did not confirm: %T", m.top())
	}
	if text := plain(m.View()); !strings.Contains(text, "SIGKILL") || !strings.Contains(text, "4242") {
		t.Errorf("signal confirm text wrong:\n%s", text)
	}
	press(t, m, "7")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("signal did not ask for password: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*processesView); !ok {
		t.Fatalf("after signal top = %T, want processesView", m.top())
	}
	if call := f.lastCall(); call.Path != "/api/procs/4242/signal" || call.Password != "pass4" {
		t.Errorf("signal call = %+v", call)
	}
	if !strings.Contains(plain(m.View()), "Signal sent") {
		t.Errorf("signal completion flash missing:\n%s", plain(m.View()))
	}
}

func TestServicesControllerFlow(t *testing.T) {
	f := &fakeDaemon{}
	m := newTestModel(t, i18n.EN, true, f)
	press(t, m, "down")
	press(t, m, "down") // Services is root item 3 (index 2)
	press(t, m, "enter")
	sv, ok := m.top().(*servicesView)
	if !ok {
		t.Fatalf("top = %T, want servicesView", m.top())
	}
	text := plain(m.View())
	for _, want := range []string{"bad.service", "ssh.service", "tailscaled.service", "gh0st.service", "failed", "active"} {
		if !strings.Contains(text, want) {
			t.Errorf("services view missing %q:\n%s", want, text)
		}
	}
	// s cycles scope: all -> system -> user -> all.
	press(t, m, "s")
	if sv.scope != "system" {
		t.Fatalf("scope = %q, want system", sv.scope)
	}
	if text = plain(m.View()); !strings.Contains(text, "ssh.service") || strings.Contains(text, "gh0st.service") {
		t.Errorf("system scope filter wrong:\n%s", text)
	}
	press(t, m, "s")
	if sv.scope != "user" {
		t.Fatalf("scope = %q, want user", sv.scope)
	}
	if text = plain(m.View()); !strings.Contains(text, "gh0st.service") || strings.Contains(text, "ssh.service") {
		t.Errorf("user scope filter wrong:\n%s", text)
	}
	press(t, m, "s")
	if sv.scope != "all" {
		t.Fatalf("scope = %q, want all", sv.scope)
	}
	// Filter and clear.
	press(t, m, "/")
	typeText(t, m, "tail")
	press(t, m, "enter")
	text = plain(m.View())
	if !strings.Contains(text, "tailscaled.service") || strings.Contains(text, "ssh.service") {
		t.Errorf("services filter wrong:\n%s", text)
	}
	press(t, m, "4")
	// Enter opens details; a opens the action menu there.
	press(t, m, "enter")
	detail, ok := m.top().(*serviceDetailView)
	if !ok {
		t.Fatalf("enter did not open service detail: %T", m.top())
	}
	if detail.unit != "bad.service" {
		t.Errorf("detail unit = %q, want bad.service", detail.unit)
	}
	text = plain(m.View())
	for _, want := range []string{"bad.service", "broken service", "failed", "static"} {
		if !strings.Contains(text, want) {
			t.Errorf("service detail missing %q:\n%s", want, text)
		}
	}
	press(t, m, "4") // back to list
	// Select ssh.service (second row after bad.service) and stop it.
	press(t, m, "down")
	if u, ok := m.top().(*servicesView).current(); !ok || u.Name != "ssh.service" {
		t.Fatalf("selected unit = %+v ok=%v", u, ok)
	}
	press(t, m, "a")
	if _, ok := m.top().(*menuView); !ok {
		t.Fatalf("a did not open service actions: %T", m.top())
	}
	press(t, m, "t") // hint t = stop
	if _, ok := m.top().(*confirmView); !ok {
		t.Fatalf("stop did not confirm: %T", m.top())
	}
	press(t, m, "7")
	if _, ok := m.top().(*passwordView); !ok {
		t.Fatalf("system service action did not ask for password: %T", m.top())
	}
	typeText(t, m, "pass4")
	press(t, m, "enter")
	if _, ok := m.top().(*servicesView); !ok {
		t.Fatalf("after stop top = %T, want servicesView", m.top())
	}
	if call := f.lastCall(); call.Path != "/api/services/action" || call.Action != "stop" || call.Password != "pass4" {
		t.Errorf("service action call = %+v", call)
	}

	// User-scope action runs directly without a password prompt.
	m2 := newTestModel(t, i18n.EN, true, f)
	press(t, m2, "down")
	press(t, m2, "down")
	press(t, m2, "enter")
	press(t, m2, "s") // system
	press(t, m2, "s") // user
	if sv := m2.top().(*servicesView); sv.scope != "user" {
		t.Fatalf("scope = %q", sv.scope)
	}
	press(t, m2, "a")
	if _, ok := m2.top().(*menuView); !ok {
		t.Fatalf("a did not open user service actions: %T", m2.top())
	}
	press(t, m2, "d") // hint d = disable at boot
	if _, ok := m2.top().(*confirmView); !ok {
		t.Fatalf("disable did not confirm: %T", m2.top())
	}
	press(t, m2, "7")
	if _, ok := m2.top().(*passwordView); ok {
		t.Fatalf("user service action asked for password")
	}
	if _, ok := m2.top().(*servicesView); !ok {
		t.Fatalf("after user action top = %T", m2.top())
	}
	if call := f.lastCall(); call.Path != "/api/services/action" || call.Action != "disable" || call.Password != "" {
		t.Errorf("user service action call = %+v", call)
	}
}
