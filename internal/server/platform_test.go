package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wisputer/internal/gh0st"
)

func TestStoreDetailExposesGh0stAppSettings(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, _ := env.login(testPassword)
	en := func(r *http.Request) { r.Header.Set("Accept-Language", "en-US,en;q=0.9") }

	// zerodesk is installed and matches the scanned app zerodesk.desktop.
	rec := env.do("GET", "/store/zerodesk", nil, en, cookies...)
	if rec.Code != 200 {
		t.Fatalf("GET /store/zerodesk = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`id="app-settings"`, "Sandbox isolation", `value="isolation"`, "Run in background", "Root access", "Network", "Camera", "Microphone", "Direct keyboard", "Pin", "Save", "Open full app page"} {
		if !strings.Contains(body, want) {
			t.Errorf("store detail settings missing %q", want)
		}
	}
	// The settings forms post to the app action endpoint with the store as back target.
	if !strings.Contains(body, `hx-post="/apps/zerodesk/action"`) || !strings.Contains(body, `name="back" value="/store/zerodesk"`) {
		t.Errorf("store settings forms do not target /apps/zerodesk/action with the store back link")
	}
	// acidzero is installed but has no scanned app entry in the fixture, so
	// no settings panel is rendered.
	rec = env.do("GET", "/store/acidzero", nil, en, cookies...)
	if rec.Code != 200 {
		t.Fatalf("GET /store/acidzero = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `id="app-settings"`) {
		t.Errorf("settings panel rendered for a Store app without a scanned launcher entry")
	}

	// Changing a setting through the same form back target works with the
	// existing action endpoint and preserves the Store redirect.
	form := "action=background&value=off&back=/store/zerodesk"
	rec = env.do("POST", "/apps/zerodesk/action", strings.NewReader(form), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", extractCSRF(body))
	}, cookies...)
	if rec.Code >= 400 {
		t.Errorf("setting from store detail failed: %d %s", rec.Code, rec.Body.String()[:min(len(rec.Body.String()), 300)])
	}
	if cfg := env.readDotted(env.paths.Config); cfg["gh0st.app.zerodesk_desktop.background"] != false {
		t.Errorf("background setting not saved: %#v", cfg["gh0st.app.zerodesk_desktop.background"])
	}
}

func TestStockCardputerZeroMode(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	env.simulateStock()
	cookies, csrf := env.login(testPassword)
	en := func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		if strings.HasPrefix(r.Method, "POST") {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", csrf)
		}
	}
	get := func(path string) string {
		rec := env.do("GET", path, nil, en, cookies...)
		if rec.Code != 200 {
			t.Fatalf("GET %s = %d body=%s", path, rec.Code, rec.Body.String()[:min(len(rec.Body.String()), 300)])
		}
		return rec.Body.String()
	}

	// Pages degrade to stock Cardputer Zero descriptions and hide Gh0st controls.
	if b := get("/apps"); !strings.Contains(b, "Stock Cardputer Zero system (APPLaunch)") || strings.Contains(b, "State comes from Gh0st cgroups") || strings.Contains(b, "Reload shell config") {
		t.Errorf("stock /apps page wrong:\n%.600s", b)
	}
	b := get("/apps/zerodesk")
	if !strings.Contains(b, "Stock Cardputer Zero system") || strings.Contains(b, `value="isolation"`) || strings.Contains(b, `value="background"`) || strings.Contains(b, `value="nettools"`) || strings.Contains(b, `value="root"`) {
		t.Errorf("stock /apps/zerodesk page still exposes Gh0st settings")
	}
	if b := get("/store"); !strings.Contains(b, "requires Gh0st OS") {
		t.Errorf("stock /store page missing notice")
	}
	if b := get("/packages"); !strings.Contains(b, "Installed") || strings.Contains(b, "Gh0st system updates") {
		t.Errorf("stock /packages page should be generic package manager")
	}
	if b := get("/store/zerodesk"); !strings.Contains(b, "requires Gh0st OS") || strings.Contains(b, `id="app-settings"`) {
		t.Errorf("stock /store/zerodesk page wrong")
	}
	b = get("/logs")
	if !strings.Contains(b, "APPLaunch.service") || strings.Contains(b, "gh0st.service") {
		t.Errorf("stock /logs should use APPLaunch.service:\n%.500s", b)
	}

	// JSON flags.
	var sys struct {
		OK   bool `json:"ok"`
		Data struct {
			Gh0stOS bool `json:"gh0st_os"`
		} `json:"data"`
	}
	if err := json.Unmarshal(env.do("GET", "/api/system", nil, en, cookies...).Body.Bytes(), &sys); err != nil || !sys.OK || sys.Data.Gh0stOS {
		t.Errorf("/api/system on stock = %+v (%v)", sys, err)
	}
	if raw := get("/api/apps"); !strings.Contains(raw, `"gh0st_os":false`) {
		t.Errorf("/api/apps on stock missing gh0st_os=false")
	}
	var logs struct {
		Data gh0st.LogBatch `json:"data"`
	}
	if err := json.Unmarshal(env.do("GET", "/api/logs?source=user&lines=5", nil, en, cookies...).Body.Bytes(), &logs); err != nil {
		t.Fatal(err)
	}
	if logs.Data.Unit != "APPLaunch.service" {
		t.Errorf("stock user logs unit = %q, want APPLaunch.service", logs.Data.Unit)
	}

	// Gh0st-only actions are refused on stock.
	for _, tc := range []struct{ path, body, want string }{
		{"/api/apps/zerodesk/action", `{"action":"isolation","value":"off","password":"x"}`, "requires Gh0st OS"},
		{"/api/apps/zerodesk/action", `{"action":"folder","value":"X"}`, "requires Gh0st OS"},
		{"/api/apps/zerodesk/action", `{"action":"open"}`, "requires Gh0st OS"},
		{"/api/apps/zerodesk/action", `{"action":"stop"}`, "requires Gh0st OS"},
		{"/api/apps/reload", `{}`, "requires Gh0st OS"},
		{"/api/store/action", `{"action":"refresh"}`, "requires Gh0st OS"},
		{"/api/system/update/action", `{"action":"check"}`, "require Gh0st OS"},
	} {
		rec := env.do("POST", tc.path, strings.NewReader(tc.body), en, cookies...)
		if rec.Code < 400 || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("POST %s on stock = %d %s, want error containing %q", tc.path, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

func TestCrossSiteLoginRequestRejected(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	// A login submitted from another origin is refused before password checking.
	form := "password=" + testPassword + "&next=%2F"
	rec := env.do("POST", "/login", strings.NewReader(form), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "http://evil.example")
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site login = %d, want 403", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("cross-site login set a cookie")
	}
	if strings.Contains(rec.Body.String(), "wisputer_session") {
		t.Errorf("cross-site login body mentions a session")
	}
	// Sec-Fetch-Site: cross-site is refused the same way.
	rec = env.do("POST", "/login", strings.NewReader(form), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	})
	if rec.Code != http.StatusForbidden {
		t.Errorf("Sec-Fetch-Site cross-site login = %d, want 403", rec.Code)
	}
}

func TestGh0stPlatformDetection(t *testing.T) {
	env := newTestEnv(t)
	if !env.paths.IsGh0stOS() {
		t.Error("fixture with /usr/share/gh0st/applications should be Gh0st OS")
	}
	if env.paths.Platform() != gh0st.PlatformGh0st {
		t.Errorf("platform = %q", env.paths.Platform())
	}
	if env.paths.UserJournalUnit() != "gh0st.service" {
		t.Errorf("journal unit = %q", env.paths.UserJournalUnit())
	}
	env.simulateStock()
	if env.paths.IsGh0stOS() {
		t.Error("fixture without Gh0st files should not be Gh0st OS")
	}
	if env.paths.Platform() != gh0st.PlatformStock {
		t.Errorf("stock platform = %q", env.paths.Platform())
	}
	if env.paths.UserJournalUnit() != "APPLaunch.service" {
		t.Errorf("stock journal unit = %q", env.paths.UserJournalUnit())
	}
	snap := gh0st.LoadSnapshot(env.paths)
	if snap.Gh0stOS || snap.RootListsBad {
		t.Errorf("stock snapshot flags = gh0st:%v bad:%v", snap.Gh0stOS, snap.RootListsBad)
	}
	for _, a := range snap.Apps {
		st := snap.States[a.Stem]
		if st.Isolation != "" || st.Running != "unknown" || st.RootAccess != "" || st.Pinned || st.Background {
			t.Errorf("stock state for %s = %+v", a.Stem, st)
		}
	}

	env.simulateLinux()
	if env.paths.Platform() != gh0st.PlatformLinux {
		t.Errorf("generic Linux platform = %q", env.paths.Platform())
	}
	if env.paths.UserJournalUnit() != "wisputer.service" {
		t.Errorf("Linux journal unit = %q", env.paths.UserJournalUnit())
	}
	caps := env.srv.Sys.DetectCapabilities(context.Background())
	if caps.HasLauncher || caps.IsGh0stOS {
		t.Errorf("generic Linux caps = %+v", caps)
	}
	cookies, _ := env.login(testPassword)
	rec := env.do("GET", "/api/logs?source=user&lines=5", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/logs on Linux = %d", rec.Code)
	}
	var logs struct {
		Data gh0st.LogBatch `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &logs); err != nil {
		t.Fatal(err)
	}
	if logs.Data.Source != "system" || logs.Data.Unit != "wisputer.service" {
		t.Errorf("Linux logs source/unit = %q/%q, want system/wisputer.service", logs.Data.Source, logs.Data.Unit)
	}
}
