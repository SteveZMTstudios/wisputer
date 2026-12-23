package server

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"wisputer/web"
)

func TestTemplatesParseAndPagesRender(t *testing.T) {
	env := newTestEnv(t)
	cookies, _ := env.login(testPassword)
	for _, path := range []string{"/", "/processes", "/services", "/apps", "/apps/zero-weather", "/apps/zerodesk", "/store", "/store/acidzero", "/packages", "/logs", "/terminal", "/settings"} {
		rec := env.do("GET", path, nil, nil, cookies...)
		if rec.Code != 200 {
			t.Fatalf("GET %s = %d, body: %s", path, rec.Code, rec.Body.String()[:min(len(rec.Body.String()), 400)])
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("GET %s content-type %q", path, ct)
		}
		if strings.Contains(rec.Body.String(), "template error") {
			t.Fatalf("GET %s rendered a template error", path)
		}
	}
	// Login page itself
	rec := env.do("GET", "/login", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "wisputer") {
		t.Fatalf("login page = %d", rec.Code)
	}
}

func TestPagesEnglishAndChinese(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do("GET", "/login", nil, func(r *http.Request) { r.Header.Set("Accept-Language", "en-US,en;q=0.9") })
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Pair this browser") || !strings.Contains(rec.Body.String(), "Pairing code") {
		t.Fatalf("english login page missing strings: %d", rec.Code)
	}
	rec = env.do("GET", "/login", nil, func(r *http.Request) { r.Header.Set("Accept-Language", "zh-CN,zh;q=0.9") })
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "浏览器配对") || !strings.Contains(rec.Body.String(), "配对码") {
		t.Fatalf("chinese login page missing strings")
	}
}

func TestStaticAssetsServedWithCaching(t *testing.T) {
	env := newTestEnv(t)
	for _, tc := range []struct{ path, ct, cache string }{
		{"/static/vendor/tabler/tabler.min.css", "text/css", "public, max-age=604800"},
		{"/static/vendor/tabler/tabler.min.js", "javascript", "public, max-age=604800"},
		{"/static/vendor/htmx/htmx.min.js", "javascript", "public, max-age=604800"},
		{"/static/vendor/xterm/xterm.js", "javascript", "public, max-age=604800"},
		{"/static/vendor/xterm/xterm.css", "text/css", "public, max-age=604800"},
		{"/static/app.js", "javascript", "no-cache"},
		{"/static/app.css", "text/css", "no-cache"},
		{"/static/icons/home.svg", "image/svg+xml", "public, max-age=604800"},
	} {
		rec := env.do("GET", tc.path, nil, nil)
		if rec.Code != 200 {
			t.Errorf("GET %s = %d, want 200", tc.path, rec.Code)
			continue
		}
		if got := rec.Header().Get("Content-Type"); !strings.Contains(got, tc.ct) {
			t.Errorf("GET %s Content-Type = %q, want contains %q", tc.path, got, tc.ct)
		}
		if got := rec.Header().Get("Cache-Control"); got != tc.cache {
			t.Errorf("GET %s Cache-Control = %q, want %q", tc.path, got, tc.cache)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("GET %s empty body", tc.path)
		}
	}
	for _, bad := range []string{"/static/../go.mod", "/static/vendor/%2e%2e/%2e%2e/go.mod", "/static/nope.js"} {
		if rec := env.do("GET", bad, nil, nil); rec.Code == 200 {
			t.Errorf("GET %s = 200, want refusal", bad)
		}
	}
}

func TestLanguageCookieSwitch(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do("GET", "/lang/en?next=/login", nil, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/login" {
		t.Fatalf("lang switch = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	var langCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "wisputer_lang" && c.Value == "en" {
			langCookie = c
		}
	}
	if langCookie == nil {
		t.Fatalf("no wisputer_lang cookie set")
	}
	rec = env.do("GET", "/login", nil, nil, langCookie)
	if !strings.Contains(rec.Body.String(), "Pair this browser") {
		t.Fatalf("cookie language not applied")
	}
	// Unsafe next is neutralised.
	rec = env.do("GET", "/lang/en?next=//evil.example/", nil, nil)
	if rec.Header().Get("Location") != "/" {
		t.Fatalf("unsafe next accepted: %q", rec.Header().Get("Location"))
	}
}

func TestStoreDetailGrantBackPath(t *testing.T) {
	env := newTestEnv(t)
	cookies, _ := env.login(testPassword)
	rec := env.do("GET", "/store/zerodesk", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if rec.Code != 200 {
		t.Fatalf("GET /store/zerodesk = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="back" value="/store/zerodesk"`) {
		t.Errorf("grant back path not rendered for zerodesk")
	}
	if strings.Contains(body, "\u007b\u007b.App.Package") || strings.Contains(body, "(printf") {
		t.Errorf("template expression leaked into a grant back path")
	}
}

func TestDashboardMemoryUsesKBConversion(t *testing.T) {
	if got := humanBytes(uint64(208 * 1024 * 1024)); !strings.Contains(got, "208") || !strings.Contains(got, "MB") {
		t.Errorf("memory formatting = %q, want 208 MB", got)
	}
	raw, err := web.FS.ReadFile("templates/dashboard.html")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("humanBytes (mulKB .UsedKB)")) || !bytes.Contains(raw, []byte("humanBytes (mulKB .TotalKB)")) {
		t.Errorf("dashboard memory template no longer converts KB to bytes")
	}
}
