package gh0st

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"wisputer/internal/runner"
)

func TestAppKeyEscapingMatchesGh0st(t *testing.T) {
	cases := []struct{ file, leaf, want string }{
		{"test.desktop", "isolate", "gh0st.app.test_desktop.isolate"},
		{"zclaw.desktop", "network", "gh0st.app.zclaw_desktop.network"},
		{"zero-weather.desktop", "camera", "gh0st.app.zero_weather_desktop.camera"},
		{"Zero Desk+.desktop", "folder", "gh0st.app.Zero_Desk__desktop.folder"},
	}
	for _, c := range cases {
		if got := AppKey(c.file, c.leaf); got != c.want {
			t.Errorf("AppKey(%q,%q) = %q, want %q", c.file, c.leaf, got, c.want)
		}
	}
	if EscapeAppFile("zero-weather.desktop") != "zero_weather_desktop" {
		t.Errorf("EscapeAppFile mismatch")
	}
}

func TestValidators(t *testing.T) {
	for _, s := range []string{"zero-weather", "a", "A.b_c+d-e", "x123"} {
		if !ValidStem(s) {
			t.Errorf("ValidStem(%q) = false", s)
		}
	}
	for _, s := range []string{"", ".hidden", "a/b", "a b", "a\tb", strings.Repeat("a", 101), "ä"} {
		if ValidStem(s) {
			t.Errorf("ValidStem(%q) = true", s)
		}
	}
	for _, s := range []string{"acidzero", "zero-weather", "libfoo2.0", "a+b"} {
		if !ValidPackage(s) {
			t.Errorf("ValidPackage(%q) = false", s)
		}
	}
	for _, s := range []string{"", "A", "1", "-x", "a_b", "a b", "../x", "a;b"} {
		if ValidPackage(s) {
			t.Errorf("ValidPackage(%q) = true", s)
		}
	}
	if f, ok := ValidFolder("  Dev Tools "); !ok || f != "Dev Tools" {
		t.Errorf("ValidFolder trim = %q %v", f, ok)
	}
	if f, ok := ValidFolder(""); !ok || f != "" {
		t.Errorf("empty folder should be allowed")
	}
	if _, ok := ValidFolder("a/b"); ok {
		t.Errorf("folder with slash accepted")
	}
	if _, ok := ValidFolder(strings.Repeat("x", 33)); ok {
		t.Errorf("overlong folder accepted")
	}
}

func TestParseDesktopEntry(t *testing.T) {
	in := `# comment
[Desktop Entry]
Type=Application
Name=Zero Weather
Comment=Forecast
Exec=/usr/share/APPLaunch/bin/zero-weather %f
Icon=share/images/zero-weather.png
Terminal=false
NoDisplay=true
MimeType=text/plain;image/png;
X-Gh0st-Background=true
X-Gh0st-Sandbox=false
X-Gh0st-SDK=1
X-Gh0st-Screen=any
X-Gh0st-Permissions=keyboard; root;nettools;network;keyboard;
[Desktop Action other]
Exec=/bin/evil
`
	e, err := ParseDesktopEntry(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if e.Type != "Application" || e.Name != "Zero Weather" || e.Comment != "Forecast" || e.Icon != "share/images/zero-weather.png" {
		t.Fatalf("basic fields wrong: %+v", e)
	}
	if !e.NoDisplay || e.Terminal || !e.Background || !e.NoSandbox || !e.ScreenAny || e.SDK == nil || *e.SDK != 1 {
		t.Fatalf("gh0st fields wrong: %+v", e)
	}
	if len(e.Permissions) != 3 || e.Permissions[0] != "keyboard" || e.Permissions[1] != "nettools" || e.Permissions[2] != "network" {
		t.Fatalf("permissions = %v", e.Permissions)
	}
	if !e.HasPermission("nettools") || e.HasPermission("root") {
		t.Fatalf("HasPermission wrong")
	}
	if len(e.MimeTypes) != 2 {
		t.Fatalf("mime = %v", e.MimeTypes)
	}
	if !AnswersTo("zero-weather.desktop", e.Exec, "zero-weather") {
		t.Fatalf("AnswersTo should match stem / exec program")
	}
	if AnswersTo("zero-weather.desktop", e.Exec, "other") {
		t.Fatalf("AnswersTo matched wrong name")
	}
}

func TestDottedConfigRoundTripPreservesUnknownKeys(t *testing.T) {
	d := Dotted{}
	raw := `{"brightness":70,"nested":{"keep":true,"list":[1,2,3],"num":1.5},"s":"x","nil":null}`
	root := t.TempDir()
	p := filepath.Join(root, "config.json")
	if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, exists, err := LoadDotted(p)
	if err != nil || !exists {
		t.Fatalf("load: %v exists=%v", err, exists)
	}
	d = loaded
	d["gh0st.app.zero_weather_desktop.folder"] = "Dev"
	delete(d, "s")
	out, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	// Reload the marshaled JSON and check preserved values.
	tmp := filepath.Join(root, "out.json")
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		t.Fatal(err)
	}
	d2, _, err := LoadDotted(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d2["s"]; ok {
		t.Errorf("deleted key still present")
	}
	if d2["gh0st.app.zero_weather_desktop.folder"] != "Dev" {
		t.Errorf("folder key not stored nested/dotted correctly: %s", out)
	}
	if d2["nested.keep"] != true {
		t.Errorf("nested.keep lost: %s", out)
	}
	if list, ok := d2["nested.list"].([]any); !ok || len(list) != 3 {
		t.Errorf("array not preserved: %#v (%s)", d2["nested.list"], out)
	}
	if _, ok := d2["nil"]; !ok {
		t.Errorf("null value lost")
	}
}

func TestUpdateUserFileRejectsBrokenFile(t *testing.T) {
	root := t.TempDir()
	p := Paths{Settings: filepath.Join(root, "settings.json"), Config: filepath.Join(root, "config.json"), ConfigLock: filepath.Join(root, "config.json.lock")}
	if err := os.WriteFile(p.Settings, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := UpdateUserFile(p, FileSettings, func(d Dotted) error { d["x"] = true; return nil })
	if err == nil {
		t.Fatal("expected error for broken settings.json")
	}
	b, _ := os.ReadFile(p.Settings)
	if string(b) != "{broken" {
		t.Fatalf("broken file was overwritten: %q", b)
	}
	// New file creation uses 0600 for settings.json.
	if err := UpdateUserFile(p, FileConfig, func(d Dotted) error { d["folder"] = "X"; return nil }); err != nil {
		t.Fatal(err)
	}
	d, _, err := LoadDotted(p.Config)
	if err != nil || d["folder"] != "X" {
		t.Fatalf("config write: %v %v", err, d)
	}
	if err := os.Remove(p.Settings); err != nil {
		t.Fatal(err)
	}
	if err := UpdateUserFile(p, FileSettings, func(d Dotted) error { d["a"] = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p.Settings); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("new settings.json mode = %o, want 600", fi.Mode().Perm())
	}
}

func TestPins(t *testing.T) {
	root := t.TempDir()
	p := Paths{Pins: filepath.Join(root, "pinned"), ConfigLock: filepath.Join(root, "lock")}
	pins, err := ReadPins(p)
	if err != nil || len(pins) != 0 {
		t.Fatalf("missing pins: %v %v", pins, err)
	}
	if err := ModifyPins(p, func(in []string) ([]string, error) { return append(in, "store.desktop", "folder:Dev"), nil }); err != nil {
		t.Fatal(err)
	}
	pins, _ = ReadPins(p)
	if len(pins) != 2 || pins[1] != "folder:Dev" {
		t.Fatalf("pins = %v", pins)
	}
	if !ValidPinEntry("zero-weather.desktop") || !ValidPinEntry("folder:Dev") {
		t.Errorf("valid pins rejected")
	}
	if ValidPinEntry("../evil.desktop") || ValidPinEntry("folder:") || ValidPinEntry("folder:a/b") || ValidPinEntry("nodot") {
		t.Errorf("invalid pins accepted")
	}
}

func writeApp(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scannerPaths(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	p := Paths{
		AppsOurs:    filepath.Join(root, "gh0st-apps"),
		AppsStock:   filepath.Join(root, "APPLaunch/applications"),
		IconRoot:    filepath.Join(root, "APPLaunch"),
		Terminal:    filepath.Join(root, "gh0st-term"),
		TryExecDirs: []string{filepath.Join(root, "bin")},
	}
	_ = os.MkdirAll(filepath.Join(root, "APPLaunch/share/images"), 0o755)
	_ = os.MkdirAll(p.TryExecDirs[0], 0o755)
	_ = os.WriteFile(filepath.Join(root, "APPLaunch/share/images/a.png"), []byte("\x89PNG\r\n\x1a\nxxxx"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "outside.png"), []byte("\x89PNG\r\n\x1a\nxxxx"), 0o644)
	return p
}

func TestScanAppsRules(t *testing.T) {
	p := scannerPaths(t)
	writeApp(t, p.AppsOurs, "store.desktop", "[Desktop Entry]\nType=Application\nName=Store\nExec=/usr/bin/gh0st-store\nIcon=gh0st:bag\nX-Gh0st-Sandbox=false\n")
	writeApp(t, p.AppsOurs, "hidden.desktop", "[Desktop Entry]\nType=Application\nName=Hidden\nExec=/bin/true\nHidden=true\n")
	writeApp(t, p.AppsStock, "a.desktop", "[Desktop Entry]\nType=Application\nName=alpha\nExec=/bin/alpha\nIcon=share/images/a.png\n")
	writeApp(t, p.AppsStock, "b.desktop", "[Desktop Entry]\nType=Application\nName=Beta\nExec=/bin/beta\nIcon=../outside.png\n")
	writeApp(t, p.AppsStock, "c.desktop", "[Desktop Entry]\nType=Application\nName=Gamma\nExec=/bin/gamma\nTryExec=missing-prog\n")
	writeApp(t, p.AppsStock, "d.desktop", "[Desktop Entry]\nType=Application\nName=Delta\nExec=/bin/delta\nTerminal=true\n")
	writeApp(t, p.AppsStock, "e.desktop", "[Desktop Entry]\nName=NoType\nExec=/bin/e\n")
	writeApp(t, p.AppsStock, "store.desktop", "[Desktop Entry]\nType=Application\nName=Dup\nExec=/bin/dup\n")
	apps, err := ScanApps(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 3 {
		t.Fatalf("got %d apps: %+v", len(apps), apps)
	}
	if apps[0].Stem != "store" || !apps[0].Ours || !apps[0].BuiltIn() || apps[0].IconKind != "symbol" {
		t.Errorf("ours app wrong: %+v", apps[0])
	}
	// Stock apps sorted by name: alpha, Beta. Gamma hidden by TryExec, Delta by Terminal, NoType by Type, duplicate skipped.
	if apps[1].Stem != "a" || apps[1].IconKind != "png" || apps[1].IconPath == "" {
		t.Errorf("alpha wrong: %+v", apps[1])
	}
	if apps[2].Stem != "b" || apps[2].IconKind != "letter" {
		t.Errorf("beta icon escape should fall back to letter: %+v", apps[2])
	}
	if _, err := os.Stat(p.TryExecDirs[0]); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(p.TryExecDirs[0], "present"), []byte("x"), 0o755)
	writeApp(t, p.AppsStock, "ok.desktop", "[Desktop Entry]\nType=Application\nName=Okay\nExec=/bin/ok\nTryExec=present\n")
	apps, _ = ScanApps(p)
	found := false
	for _, a := range apps {
		if a.Stem == "ok" {
			found = true
		}
	}
	if !found {
		t.Errorf("TryExec found program should show app")
	}
}

func TestScanAppsAllowsTerminalOnStock(t *testing.T) {
	root := t.TempDir()
	p := Paths{
		AppsOurs:    filepath.Join(root, "gh0st-apps"),
		AppsStock:   filepath.Join(root, "APPLaunch/applications"),
		IconRoot:    filepath.Join(root, "APPLaunch"),
		Terminal:    filepath.Join(root, "gh0st-term"),
		TryExecDirs: []string{filepath.Join(root, "bin")},
	}
	writeApp(t, p.AppsStock, "wisputer.desktop", "[Desktop Entry]\nType=Application\nName=Wisputer\nExec=/usr/bin/wisputer tui\nIcon=share/images/wisputer.png\nTerminal=true\n")
	_ = os.MkdirAll(filepath.Join(p.IconRoot, "share/images"), 0o755)
	_ = os.WriteFile(filepath.Join(p.IconRoot, "share/images/wisputer.png"), []byte("\x89PNG\r\n\x1a\nxxxx"), 0o644)

	apps, err := ScanApps(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 {
		t.Fatalf("got %d apps: %+v", len(apps), apps)
	}
	if apps[0].Stem != "wisputer" || !apps[0].Terminal || apps[0].IconKind != "png" || apps[0].IconPath == "" {
		t.Errorf("stock terminal app wrong: %+v", apps[0])
	}
}

func TestResolveIconPathRejectsEscapes(t *testing.T) {
	p := scannerPaths(t)
	if _, ok := ResolveIconPath(p.IconRoot, "share/images/a.png"); !ok {
		t.Errorf("valid icon rejected")
	}
	for _, bad := range []string{"", "gh0st:bag", "../outside.png", "share/../../outside.png", filepath.Join(filepath.Dir(p.IconRoot), "outside.png"), "share/images/missing.png"} {
		if pth, ok := ResolveIconPath(p.IconRoot, bad); ok {
			t.Errorf("bad icon %q accepted as %q", bad, pth)
		}
	}
}

func TestComputeStates(t *testing.T) {
	apps := []App{
		{Stem: "store", File: "store.desktop", Ours: true, Entry: DesktopEntry{NoSandbox: true}},
		{Stem: "weather", File: "zero-weather.desktop"},
		{Stem: "game", File: "game.desktop", BackgroundDeclared: true, Entry: DesktopEntry{Permissions: []string{"nettools", "keyboard"}}},
	}
	settings := Dotted{
		"gh0st.app.zero_weather_desktop.network":  false,
		"gh0st.app.zero_weather_desktop.camera":   false,
		"gh0st.app.zero_weather_desktop.mic":      false,
		"gh0st.app.zero_weather_desktop.input":    true,
		"gh0st.app.zero_weather_desktop.keyboard": true,
		"gh0st.app.store_desktop.network":         false,
	}
	cfg := Dotted{
		"gh0st.app.zero_weather_desktop.folder": "Dev",
		"gh0st.app.store_desktop.background":    true,
		"gh0st.app.game_desktop.background":     false,
	}
	pins := []string{"game.desktop", "folder:Dev", "game.desktop", "store.desktop"}
	lists := RootLists{
		Unsandboxed: []string{"weather"},
		Nettools:    []string{"game"},
		RootBlocked: []string{"weather"},
	}
	root := t.TempDir()
	cg := filepath.Join(root, "app-weather")
	_ = os.MkdirAll(cg, 0o755)
	_ = os.WriteFile(filepath.Join(cg, "cgroup.procs"), []byte("10\n11\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cg, "cgroup.freeze"), []byte("1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cg, "memory.current"), []byte("4096\n"), 0o644)
	st := ComputeStates(apps, settings, cfg, pins, lists, true, root)

	s := st["store"]
	if s.Isolation != "built_in" || s.Grants.Network || !s.Background || !s.Pinned || s.PinIndex != 3 {
		t.Errorf("store state: %+v", s)
	}
	w := st["weather"]
	if w.Isolation != "unsandboxed" || w.Grants.Network || w.Grants.Camera || w.Grants.Mic || !w.Grants.Input || !w.Grants.Keyboard {
		t.Errorf("weather state wrong: %+v", w)
	}
	if w.Folder != "Dev" || w.Running != "paused" || w.MemoryBytes != 4096 || w.PIDs != 2 {
		t.Errorf("weather runtime/folder wrong: %+v", w)
	}
	g := st["game"]
	if g.Grants.Nettools != true || !g.Grants.Network || !g.Grants.Camera || !g.Grants.Mic || g.Grants.Input || g.Grants.Keyboard {
		t.Errorf("game grants wrong: %+v", g.Grants)
	}
	if g.Background {
		t.Errorf("explicit background=false should override declared true")
	}
	if g.BackgroundSet == nil || *g.BackgroundSet != false {
		t.Errorf("BackgroundSet wrong: %v", g.BackgroundSet)
	}
	if g.RootAccess != "ask" || !g.Pinned || g.PinIndex != 0 {
		t.Errorf("game pin/root wrong: %+v", g)
	}
	if w.RootAccess != "never" {
		t.Errorf("root-blocked should win: %q", w.RootAccess)
	}
	if st["store"].Running != "stopped" {
		t.Errorf("missing cgroup should be stopped: %q", st["store"].Running)
	}
}

func TestFindStoreAppFallsBackToPackageName(t *testing.T) {
	snap := Snapshot{
		Apps:   []App{{Stem: "zerodesk", File: "zerodesk.desktop"}, {Stem: "foo", File: "foo.desktop"}},
		States: map[string]AppState{"zerodesk": {Isolation: "sandboxed"}, "foo": {Isolation: "unsandboxed"}},
	}
	// The real gh0st-store catalog leaves desktop empty; <package>.desktop wins.
	a, st, ok := FindStoreApp(snap, "zerodesk", "")
	if !ok || a.Stem != "zerodesk" || st.Isolation != "sandboxed" {
		t.Errorf("package fallback = %+v %+v %v", a, st, ok)
	}
	a, _, ok = FindStoreApp(snap, "other", "foo.desktop")
	if !ok || a.Stem != "foo" {
		t.Errorf("explicit desktop = %+v %v", a, ok)
	}
	if _, _, ok := FindStoreApp(snap, "missing", "missing.desktop"); ok {
		t.Error("missing app found")
	}
	if _, _, ok := FindStoreApp(snap, "", ""); ok {
		t.Error("empty lookup found")
	}
}

func TestRootListTrust(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "unsandboxed")
	content := "# comment\nzero-ssh\nbad stem\nzero-ssh\n.a\nok_app\n"
	_ = os.WriteFile(path, []byte(content), 0o644)
	got := ParseRootList(content)
	if strings.Join(got, ",") != "zero-ssh,ok_app" {
		t.Errorf("ParseRootList = %v", got)
	}
	// The temp file is owned by the current test user. It passes the root-only
	// trust check only when the tests run as root; otherwise it must be
	// rejected as untrusted.
	list, valid := LoadRootList(path)
	if os.Geteuid() == 0 {
		if !valid || strings.Join(list, ",") != "zero-ssh,ok_app" {
			t.Errorf("root-owned list rejected: valid=%v list=%v", valid, list)
		}
	} else if valid || len(list) != 0 {
		t.Errorf("untrusted root list accepted: valid=%v list=%v", valid, list)
	}
	// Missing file is a valid empty list.
	list, valid = LoadRootList(filepath.Join(root, "missing"))
	if !valid || len(list) != 0 {
		t.Errorf("missing root list: valid=%v list=%v", valid, list)
	}
}

func TestReadCgroupState(t *testing.T) {
	root := t.TempDir()
	if st := ReadCgroupState(root, "x"); st.State != "stopped" {
		t.Errorf("missing = %q", st.State)
	}
	cg := filepath.Join(root, "app-x")
	_ = os.MkdirAll(cg, 0o755)
	_ = os.WriteFile(filepath.Join(cg, "cgroup.procs"), []byte(""), 0o644)
	if st := ReadCgroupState(root, "x"); st.State != "stopped" {
		t.Errorf("empty procs = %q", st.State)
	}
	_ = os.WriteFile(filepath.Join(cg, "cgroup.procs"), []byte("42\n"), 0o644)
	if st := ReadCgroupState(root, "x"); st.State != "running" || st.PIDs != 1 {
		t.Errorf("running = %+v", st)
	}
	_ = os.WriteFile(filepath.Join(cg, "cgroup.freeze"), []byte("1\n"), 0o644)
	if st := ReadCgroupState(root, "x"); st.State != "paused" {
		t.Errorf("frozen = %+v", st)
	}
	if st := ReadCgroupState(root, "../bad"); st.State != "unknown" {
		t.Errorf("invalid stem = %+v", st)
	}
}

func TestStoreParsers(t *testing.T) {
	sha := strings.Repeat("a", 64)
	cat := "gh0st-store 1\ndate 10\nexpires 20\nabout " + sha + " 2\nicons " + sha + " 3\nunknownkey whatever\n" +
		"app\tacidzero\t1.0\t100\t" + sha + "\tGames\tservice,network\tAcid Zero\tSummary\tAlice\tMIT\thttps://a\t\tACID\tacidzero.desktop\n"
	c, err := ParseCatalog(cat)
	if err != nil {
		t.Fatal(err)
	}
	if c.Date != 10 || c.Expires != 20 || len(c.Apps) != 1 || c.AboutSize != 2 {
		t.Fatalf("catalog = %+v", c)
	}
	a, ok := c.Find("acidzero")
	if !ok || a.Title != "Acid Zero" || a.Desktop != "acidzero.desktop" || a.Share != "ACID" {
		t.Fatalf("Find = %+v %v", a, ok)
	}
	if _, err := ParseCatalog("wrong\n"); err == nil {
		t.Error("bad magic accepted")
	}
	if _, err := ParseCatalog("gh0st-store 1\napp\tx\n"); err == nil {
		t.Error("short app record accepted")
	}
	if _, err := ParseCatalog("gh0st-store 1\ndate 1\nexpires 2\napp\tdup\t1\t1\t" + sha + "\tC\t-\tT\tS\tA\tL\tu\tu\tS\td.desktop\napp\tdup\t1\t1\t" + sha + "\tC\t-\tT\tS\tA\tL\tu\tu\tS\td.desktop\n"); err == nil {
		t.Error("duplicate app accepted")
	}
	if _, err := ParseCatalog("gh0st-store 1\ndate 1\n"); err == nil {
		t.Error("missing expires accepted")
	}

	about := ParseAbout("acidzero\tLine1\\nLine2\t- https://x/shot.png\t" + sha + " https://x/shot2.png\n")
	ab := about["acidzero"]
	if ab.Description != "Line1\nLine2" || len(ab.Shots) != 2 || ab.Shots[0].SHA256 != "" || ab.Shots[1].SHA256 != sha {
		t.Fatalf("about = %+v", ab)
	}

	png := []byte("\x89PNG\r\n\x1a\nDATA")
	pack := append([]byte("gh0st-icons 1\nacidzero 0 12\nbad 5 999\n\n"), png...)
	ic, err := ParseIcons(pack)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := ic.PNG("acidzero"); !ok || len(b) != 12 {
		t.Errorf("PNG slice: %v %d", ok, len(b))
	}
	if _, ok := ic.PNG("bad"); ok {
		t.Errorf("out-of-range icon accepted")
	}
	if _, ok := ic.PNG("missing"); ok {
		t.Errorf("missing icon accepted")
	}
	if _, err := ParseIcons([]byte("nope\n\n")); err == nil {
		t.Error("bad icon magic accepted")
	}

	st := ParseStoreState("refreshed=5\nended=6\nop=install\noutcome=depends\npackages=a b c\nfailed=b\ndetail=missing lib\n")
	if st.Refreshed != 5 || st.Op != "install" || st.Outcome != "depends" || len(st.Packages) != 3 || st.Failed != "b" || st.Detail != "missing lib" {
		t.Fatalf("state = %+v", st)
	}
	if StoreOutcomeText("depends") == "depends" || StoreOutcomeText("ok") != "ok" {
		t.Errorf("outcome text not mapped")
	}

	fifty := "50"
	p := ParseProgress("install\tdownload\t50\t10\t100\t1\t3\tpkg name\tmore\n")
	if p == nil || !p.Install || p.Phase != "download" || p.Percent == nil || *p.Percent != 50 || p.Done != 10 || p.Total != 100 || p.N != 1 || p.M != 3 || p.Item != "pkg name more" {
		t.Fatalf("progress = %+v", p)
	}
	if p2 := ParseProgress("check\tlists\t-\t0\t0\t0\t0\tLists\t\n"); p2 == nil || p2.Percent != nil || p2.Install {
		t.Fatalf("progress 2 = %+v", p2)
	}
	if ParseProgress("garbage") != nil || ParseProgress("x\tnope\t-\t0\t0\t0\t0\ti") != nil {
		t.Errorf("bad progress accepted")
	}
	_ = fifty
}

func TestDebVersionComparisonVectors(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0", "1.0", 0}, {"1.0", "1.1", -1}, {"1.10", "1.9", 1}, {"1.0~rc1", "1.0", -1},
		{"1.0~~", "1.0~", -1}, {"1.0", "1.0a", -1}, {"1.0a", "1.0+", -1}, {"1:0.1", "2.0", 1},
		{"2.0-1", "2.0-2", -1}, {"2.0", "2.0-0", 0}, {"0.2.0", "0.10.0", -1}, {"007", "7", 0},
		{"3.5.1-1", "3.5.1-1+deb13u1", -1}, {"1.2-3-4", "1.2-3-5", -1},
		{"6.18.47-1+rpt1", "6.18.60-1+rpt1", -1},
	}
	for _, c := range cases {
		if got := CompareDebVersions(c.a, c.b); got != c.want {
			t.Errorf("cmp(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
		if got := CompareDebVersions(c.b, c.a); got != -c.want {
			t.Errorf("reverse cmp(%q,%q)=%d want %d", c.b, c.a, got, -c.want)
		}
	}
	if !NewerDebVersion("0.2.1", "0.2.0") || NewerDebVersion("0.2.0", "0.2.0") || NewerDebVersion("0.1.9", "0.2.0") {
		t.Errorf("NewerDebVersion wrong")
	}
}

func TestDpkgStatusParsing(t *testing.T) {
	in := "Package: dpkg\nStatus: install ok installed\nPriority: required\nEssential: yes\nProtected: yes\nVersion: 1.22\nArchitecture: arm64\nInstalled-Size: 100\nDescription: package manager\n second line\n .\n third\n\nPackage: removed\nStatus: deinstall ok config-files\nVersion: 1\n\nPackage: broken\nStatus: install reinstreq half-installed\nVersion: 2\n"
	pkgs, err := ParseDpkgStatus(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	d := pkgs["dpkg"]
	if !d.Installed || !d.Essential || !d.Protected || d.Version != "1.22" || d.InstalledSize != 100 || d.Summary != "package manager" || !strings.Contains(d.Description, "third") {
		t.Errorf("dpkg stanza = %+v", d)
	}
	if pkgs["removed"].Installed || pkgs["broken"].Installed {
		t.Errorf("non-installed packages marked installed")
	}
}

func TestProtectionPolicy(t *testing.T) {
	for _, n := range []string{"gh0st", "gh0st-kernel", "linux-image-6.18", "raspi-firmware", "apt", "dpkg", "sudo", "systemd", "libc6", "openssh-server", "tailscale", "polkitd"} {
		if ProtectionReason(n) == "" {
			t.Errorf("%s should be protected", n)
		}
	}
	for _, n := range []string{"vlc", "htop", "my-app", "python3-foo", "acidzero"} {
		if r := ProtectionReason(n); r != "" {
			t.Errorf("%s should be allowed, got %q", n, r)
		}
	}
}

func TestDebControlValidation(t *testing.T) {
	out := "Package: my-app\nVersion: 1.2.3-1\nArchitecture: arm64\nDepends: libc6 (>= 2.36),\n libfoo\nMaintainer: Me <me@example.com>\nDescription: A test\n extended description\nEssential: no\nProtected: no\n"
	c := ParseDebControl(out)
	if c.Package != "my-app" || c.Version != "1.2.3-1" || c.Architecture != "arm64" || c.Maintainer != "Me <me@example.com>" || !strings.Contains(c.Depends, "libfoo") || c.Essential {
		t.Fatalf("control = %+v", c)
	}
	if err := ValidateDebControl(c); err != nil {
		t.Errorf("valid control rejected: %v", err)
	}
	bad := []DebControl{
		{Package: "BadName", Version: "1", Architecture: "arm64"},
		{Package: "ok", Version: "1", Architecture: "mips64"},
		{Package: "ok", Version: "1", Architecture: "arm64", Essential: true},
		{Package: "ok", Version: "1", Architecture: "all", Protected: true},
		{Package: "gh0st-tools", Version: "1", Architecture: "arm64"},
		{Package: "sudo", Version: "1", Architecture: "arm64"},
		{Package: "ok", Version: "bad version", Architecture: "arm64"},
	}
	for i, b := range bad {
		if err := ValidateDebControl(b); err == nil {
			t.Errorf("bad control %d accepted: %+v", i, b)
		}
	}
	if err := ValidateDebControl(DebControl{Package: "ok", Version: "1", Architecture: "all"}); err != nil {
		t.Errorf("arch all rejected: %v", err)
	}
	for _, arch := range []string{"arm64", "amd64", "riscv64"} {
		if err := ValidateDebControl(DebControl{Package: "ok", Version: "1", Architecture: arch}); err != nil {
			t.Errorf("supported arch %s rejected: %v", arch, err)
		}
	}
}

func TestAptSimulationParsingAndPolicy(t *testing.T) {
	out := "Reading package lists...\nInst my-app (1.0 local [arm64])\nInst libnew (2.0 stable [arm64])\nInst existing [1.0] (1.1 stable [arm64])\nConf my-app (1.0 local [arm64])\n"
	p := ParseAptSim(out)
	if len(p.Install) != 2 || p.Install[0] != "my-app" || p.Install[1] != "libnew" {
		t.Errorf("install list = %v", p.Install)
	}
	if len(p.Upgrade) != 1 || p.Upgrade[0] != "existing" {
		t.Errorf("upgrade list = %v", p.Upgrade)
	}
	if err := CheckInstallPlan(p); err != nil {
		t.Errorf("clean plan rejected: %v", err)
	}
	// Removing anything is refused.
	pr := ParseAptSim("Remv old [1.0]\n")
	if err := CheckInstallPlan(pr); err == nil {
		t.Error("plan with removal accepted")
	}
	// Upgrading/changing a protected package is refused.
	for _, line := range []string{"Inst sudo [1.0] (1.9 stable [arm64])", "Inst libc6 (3.0 stable [arm64])", "Inst gh0st (0.8 local [arm64])"} {
		if err := CheckInstallPlan(ParseAptSim(line)); err == nil {
			t.Errorf("protected change accepted: %s", line)
		}
	}
	// Remove plan: exactly the requested package is fine.
	okPlan := ParseAptSim("Remv htop [3.0]\n")
	if err := CheckRemovePlan(okPlan, "htop"); err != nil {
		t.Errorf("single remove rejected: %v", err)
	}
	// Cascading removal refused.
	if err := CheckRemovePlan(ParseAptSim("Remv htop [3.0]\nRemv libfoo [1.0]\n"), "htop"); err == nil {
		t.Error("cascading remove accepted")
	}
	if err := CheckRemovePlan(ParseAptSim(""), "htop"); err == nil {
		t.Error("empty remove accepted")
	}
	if err := CheckRemovePlan(ParseAptSim("Remv sudo [1.0]\n"), "sudo"); err == nil {
		t.Error("protected remove accepted")
	}
	if got := AptErrorText([]byte("Reading...\nE: Unable to locate package foo\nW: noise\n")); !strings.Contains(got, "Unable to locate") {
		t.Errorf("AptErrorText = %q", got)
	}
}

func TestUpdateStateParsing(t *testing.T) {
	text := "checked=100\noutcome=ok\nwhy=\nchannel=edge\nheld=2\ngrow=4096\ninstalled=90\ninstalled_count=7\nrestart=shell\n" +
		"pkg\tlibc6\t2.40\t2.41\t2048\tsecurity\tdevice\tGNU C Library\n" +
		"pkg\tgh0st\t0.7.0\t0.7.1\t1024\tgh0st\tshell\tShell\n" +
		"unused\tvlc\t3.0\t500\tmedia player\n"
	s := ParseUpdateState(text)
	if s.Checked != 100 || s.Outcome != "ok" || s.Channel != "edge" || s.Held != 2 || s.Grow != 4096 || s.Installed != 90 || s.InstalledCount != 7 || s.Restart != "shell" || !s.NeedsRestart() {
		t.Fatalf("update state header = %+v", s)
	}
	if len(s.Packages) != 2 || s.Packages[0].Name != "libc6" || s.Packages[0].From != "2.40" || s.Packages[0].To != "2.41" || s.Packages[0].Size != 2048 || s.Packages[0].Group != "security" || s.Packages[0].Restart != "device" || s.Packages[0].Summary != "GNU C Library" {
		t.Fatalf("pkg parse = %+v", s.Packages)
	}
	if len(s.Unused) != 1 || s.Unused[0].Name != "vlc" || s.Unused[0].Size != 500 {
		t.Fatalf("unused parse = %+v", s.Unused)
	}
	if s.Packages[1].Group != "gh0st" || s.Packages[1].Restart != "shell" {
		t.Errorf("second pkg = %+v", s.Packages[1])
	}
	if UpdateOutcomeText("battery", "low") == "battery" || UpdateOutcomeText("ok", "") != "ok" {
		t.Errorf("UpdateOutcomeText not mapped")
	}
}

func TestJournalArgsAllowlist(t *testing.T) {
	if _, err := JournalArgs("user", "gh0st.service", 100); err != nil {
		t.Errorf("user gh0st rejected: %v", err)
	}
	if _, err := JournalArgs("user", "ssh.service", 100); err == nil {
		t.Error("user unit other than gh0st accepted")
	}
	if args, err := JournalArgs("system", "", 50); err != nil || args[0] != "--no-pager" {
		t.Errorf("system all: %v %v", args, err)
	}
	if _, err := JournalArgs("system", "ssh.service", 50); err != nil {
		t.Errorf("allowlisted system unit rejected: %v", err)
	}
	if _, err := JournalArgs("system", "evil.service", 50); err == nil {
		t.Error("non-allowlisted unit accepted")
	}
	if _, err := JournalArgs("system", "-f", 50); err == nil {
		t.Error("option-like unit accepted")
	}
	if _, err := JournalArgs("other", "", 50); err == nil {
		t.Error("bad source accepted")
	}
}

func TestReadLogsSanitizesAndLimits(t *testing.T) {
	r := fakeRunnerFn(func(req runner.Request) runner.Result {
		if req.Path == "/usr/bin/journalctl" {
			return runner.Result{Stdout: []byte("line1\nline2\x1b[31mred\x07\n" + strings.Repeat("x", 700) + "\n"), ExitCode: 0}
		}
		return runner.Result{ExitCode: 1, Stderr: []byte("noperm")}
	})
	p := Paths{Journalctl: "/usr/bin/journalctl"}
	b := ReadLogs(context.Background(), r, p, "user", "", 10)
	if b.Denied || len(b.Lines) != 3 {
		t.Fatalf("logs = %+v", b)
	}
	if strings.Contains(b.Lines[1], "\x1b") || strings.Contains(b.Lines[1], "\x07") {
		t.Errorf("control chars kept: %q", b.Lines[1])
	}
	if len(b.Lines[2]) > 602 {
		t.Errorf("long line not clipped: %d", len(b.Lines[2]))
	}
}

func TestReadDmesgSanitizesAndLimits(t *testing.T) {
	old := kernelLogRead
	defer func() { kernelLogRead = old }()
	kernelLogRead = func(ctx context.Context, r runner.Runner) ([]byte, error) {
		return []byte("line1\nline2\x1b[31mred\nline3\nline4\n"), nil
	}
	b := ReadLogs(context.Background(), nil, Paths{}, "dmesg", "", 2)
	if b.Source != "dmesg" || b.Denied || len(b.Lines) != 2 || b.Lines[0] != "line3" || b.Lines[1] != "line4" {
		t.Errorf("dmesg batch = %+v", b)
	}
	if _, err := JournalArgs("dmesg", "x", 10); err == nil {
		t.Error("JournalArgs accepted dmesg source")
	}
}

func TestPostNotice(t *testing.T) {
	home := t.TempDir()
	now := time.Unix(1700000000, 0)
	if err := PostNotice(home, "wisputer", "pair", "Browser pairing\nrequest", strings.Repeat("x", 140), "warning", "wisputer", now); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(NoticeDir(home), "wisputer.pair"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"title=Browser pairing request\n", "tone=warning\n", "time=1700000000\n", "open=wisputer\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("notice missing %q:\n%s", want, text)
		}
	}
	bodyPart := strings.SplitN(strings.SplitN(text, "body=", 2)[1], "\n", 2)[0]
	if len([]rune(bodyPart)) != 120 {
		t.Errorf("notice body not clipped to 120 runes: %d", len([]rune(bodyPart)))
	}
	if err := PostNotice(home, "Bad/App", "pair", "x", "", "info", "", now); err == nil {
		t.Error("invalid notice app accepted")
	}
	if err := PostNotice(home, "wisputer", "pair", "", "x", "info", "", now); err == nil {
		t.Error("empty notice title accepted")
	}
}

type fakeRunnerFn func(req runner.Request) runner.Result

func (f fakeRunnerFn) Run(ctx context.Context, req runner.Request) runner.Result { return f(req) }

func TestHelperRunMapping(t *testing.T) {
	var got runner.Request
	r := fakeRunnerFn(func(req runner.Request) runner.Result {
		req.Stdin = append([]byte(nil), req.Stdin...)
		got = req
		switch string(req.Stdin) {
		case "good\n":
			return runner.Result{ExitCode: 0}
		case "wrong\n":
			return runner.Result{ExitCode: 11, Stderr: []byte("gh0st-helper: wrong password\n")}
		case "lock\n":
			return runner.Result{ExitCode: 12, Stderr: []byte("gh0st-helper: locked 42\n")}
		case "":
			return runner.Result{ExitCode: 10, Stderr: []byte("gh0st-helper: password required\n")}
		}
		return runner.Result{ExitCode: 1, Stderr: []byte("boom\x1b[31m")}
	})
	p := Paths{Helper: "/usr/libexec/gh0st-helper", Pkexec: "/usr/bin/pkexec", Home: "/home/steve"}
	h := Helper{Runner: r, P: p, User: "steve"}
	res := h.Run(context.Background(), []string{"isolation", "foo", "off"}, []byte("good"))
	if !res.OK() || got.Path != "/usr/bin/pkexec" || len(got.Args) != 4 || got.Args[0] != "/usr/libexec/gh0st-helper" || got.Args[1] != "isolation" || got.Args[3] != "off" {
		t.Fatalf("helper call wrong: res=%+v req=%+v", res, got)
	}
	if string(got.Stdin) != "good\n" {
		t.Errorf("stdin = %q", got.Stdin)
	}
	if res := h.Run(context.Background(), []string{"isolation", "foo", "off"}, nil); !res.Reauth() || res.OK() {
		t.Errorf("empty password should map to reauth: %+v", res)
	}
	res = h.Run(context.Background(), []string{"isolation", "foo", "off"}, []byte("wrong"))
	if res.Code != HelperWrongPass || res.OK() || !strings.Contains(res.Message(), "wrong") {
		t.Errorf("wrong password mapping: %+v", res)
	}
	res = h.Run(context.Background(), []string{"isolation", "foo", "off"}, []byte("lock"))
	if res.Code != HelperLocked || res.LockSeconds != 42 || !strings.Contains(res.Message(), "42") {
		t.Errorf("locked mapping: %+v msg=%q", res, res.Message())
	}
	res = h.Run(context.Background(), []string{"isolation", "foo", "off"}, []byte("other"))
	if res.OK() || strings.ContainsRune(res.Message(), '\x1b') {
		t.Errorf("default failure mapping: %+v msg=%q", res, res.Message())
	}
	// Timeouts and exec errors are reported as failures, not success.
	h.Runner = fakeRunnerFn(func(runner.Request) runner.Result {
		return runner.Result{TimedOut: true, ExitCode: -1, Err: context.DeadlineExceeded}
	})
	if res := h.Run(context.Background(), []string{"isolation", "foo", "off"}, []byte("good")); res.OK() || !res.TimedOut {
		t.Errorf("timeout mapping: %+v", res)
	}
}

func TestVerifyDevicePasswordProtocol(t *testing.T) {
	var got runner.Request
	r := fakeRunnerFn(func(req runner.Request) runner.Result {
		got = req
		if string(req.Stdin) == testPw()+"\x00" {
			return runner.Result{ExitCode: 0}
		}
		return runner.Result{ExitCode: 1}
	})
	ok, err := VerifyDevicePassword(context.Background(), r, "/usr/sbin/unix_chkpwd", "steve", []byte(testPw()))
	if err != nil || !ok {
		t.Fatalf("verify: %v %v", ok, err)
	}
	if got.Path != "/usr/sbin/unix_chkpwd" || len(got.Args) != 2 || got.Args[0] != "steve" || got.Args[1] != "nonull" {
		t.Errorf("chkpwd args = %+v", got)
	}
	if ok, _ := VerifyDevicePassword(context.Background(), r, "/usr/sbin/unix_chkpwd", "steve", []byte("nope")); ok {
		t.Errorf("wrong password verified")
	}
	if ok, _ := VerifyDevicePassword(context.Background(), r, "/usr/sbin/unix_chkpwd", "steve", nil); ok {
		t.Errorf("empty password verified")
	}
}

func testPw() string { return "s3cret-pw" }

func TestSudoerSimulateAndVerify(t *testing.T) {
	var calls []runner.Request
	r := fakeRunnerFn(func(req runner.Request) runner.Result {
		req.Stdin = append([]byte(nil), req.Stdin...)
		calls = append(calls, req)
		switch filepath.Base(req.Path) {
		case "sudo":
			if strings.TrimRight(string(req.Stdin), "\n") == testPw() {
				return runner.Result{ExitCode: 0}
			}
			return runner.Result{ExitCode: 1, Stderr: []byte("Sorry, try again.")}
		case "apt-get":
			return runner.Result{Stdout: []byte("Inst my-app (1.0 local [arm64])\n"), ExitCode: 0}
		case "dpkg-deb":
			return runner.Result{Stdout: []byte("Package: my-app\nVersion: 1.0\nArchitecture: arm64\n"), ExitCode: 0}
		}
		return runner.Result{}
	})
	s := Sudoer{Runner: r, P: Paths{Sudo: "/usr/bin/sudo", AptGet: "/usr/bin/apt-get", DpkgDeb: "/usr/bin/dpkg-deb"}, User: "steve"}
	ok, msg := s.VerifyPassword(context.Background(), []byte(testPw()))
	if !ok {
		t.Fatalf("verify failed: %s", msg)
	}
	last := calls[len(calls)-1]
	if last.Path != "/usr/bin/sudo" || strings.Join(last.Args, " ") != "-k -S -v -p " || string(last.Stdin) != testPw()+"\n" {
		t.Errorf("sudo verify invocation = %+v", last)
	}
	if ok, _ := s.VerifyPassword(context.Background(), []byte("bad")); ok {
		t.Errorf("wrong sudo password verified")
	}
	plan, err := s.SimulateInstall(context.Background(), "/tmp/x.deb")
	if err != nil || len(plan.Install) != 1 || plan.Install[0] != "my-app" {
		t.Errorf("simulate = %+v %v", plan, err)
	}
	last = calls[len(calls)-1]
	if last.Path != "/usr/bin/apt-get" || !strings.Contains(strings.Join(last.Args, " "), "install --no-remove /tmp/x.deb") {
		t.Errorf("simulate args = %v", last.Args)
	}
	ctrl, err := s.InspectDeb(context.Background(), s.P, "/tmp/x.deb")
	if err != nil || ctrl.Package != "my-app" {
		t.Errorf("inspect = %+v %v", ctrl, err)
	}
	argv := s.AptInstallArgv("/tmp/x.deb")
	if !strings.Contains(strings.Join(argv, " "), "--no-remove") || !strings.Contains(strings.Join(argv, " "), "Dpkg::Options::=--force-confnew") && !strings.Contains(strings.Join(argv, " "), "Dpkg::Options::=--force-confdef") {
		t.Errorf("install argv = %v", argv)
	}
	if !strings.HasPrefix(s.AptRemoveArgv("htop")[len(s.AptRemoveArgv("htop"))-1], "htop") {
		t.Errorf("remove argv = %v", s.AptRemoveArgv("htop"))
	}
	path, args := s.SudoArgv([]string{"/usr/bin/systemctl", "restart", "ssh.service"})
	if path != "/usr/bin/sudo" || strings.Join(args, " ") != "-k -S -p  /usr/bin/systemctl restart ssh.service" {
		t.Errorf("SudoArgv = %q %v", path, args)
	}
	sin := s.PasswordStdin([]byte(testPw()))
	if string(sin) != testPw()+"\n" {
		t.Errorf("PasswordStdin = %q", sin)
	}
	for i := range sin {
		sin[i] = 0
	}
	s.Clear(context.Background())
	last = calls[len(calls)-1]
	if last.Path != "/usr/bin/sudo" || strings.Join(last.Args, " ") != "-K" {
		t.Errorf("sudo -K not called: %+v", last)
	}
}

var _ = strings.TrimSpace

func TestDottedConfigEmptyObjectAndTrailingGarbage(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "config.json")
	if err := os.WriteFile(p, []byte(`{"empty":{},"nested":{"keep":1}} trailing`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadDotted(p); err == nil {
		t.Fatal("trailing garbage accepted")
	}
	if err := os.WriteFile(p, []byte(`{"empty":{},"nested":{"keep":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d, _, err := LoadDotted(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d["empty"].(map[string]any); !ok {
		t.Fatalf("empty object not preserved in dotted view: %#v", d["empty"])
	}
	out, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"empty": {}`) {
		t.Fatalf("empty object lost on marshal: %s", out)
	}
}

func TestResolveDeviceUserErrors(t *testing.T) {
	if _, err := ResolveDeviceUser("no-such-wisputer-user-42"); err == nil {
		t.Error("missing explicit device user accepted")
	}
	if _, err := ResolveDeviceUser("root"); err == nil {
		t.Error("root device user accepted")
	}
	if _, err := DeviceUID(""); err == nil {
		t.Error("empty device user accepted")
	}
	if _, err := DeviceUID("no-such-wisputer-user-42"); err == nil {
		t.Error("missing device user accepted")
	}
	if _, err := DeviceUID("root"); err == nil {
		t.Error("root DeviceUID accepted")
	}
	if u, err := ResolveDeviceUser("steve"); err != nil || u == "" || u == "root" {
		t.Errorf("default fallback = %q err=%v", u, err)
	}
}
