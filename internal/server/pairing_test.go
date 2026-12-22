package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPairingAPICreatesOneTimeCodeAndLogin(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	rec := httptest.NewRecorder()
	env.srv.LocalHandler().ServeHTTP(rec, httptest.NewRequest("POST", "http://local/api/pair/new", strings.NewReader("{}")))
	if rec.Code != http.StatusOK {
		t.Fatalf("pair new = %d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Code string `json:"code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Data.Code) != 9 {
		t.Fatalf("pair new reply = %s err=%v", rec.Body.String(), err)
	}
	form := url.Values{"code": {out.Data.Code}}
	rec = env.do("POST", "/login", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("pair login = %d body=%s", rec.Code, rec.Body.String())
	}
	// Same code cannot be reused.
	rec = env.do("POST", "/login", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("reused pair code = %d, want 401", rec.Code)
	}
}

func TestLoginSessionLifetimesAndLoginRedirect(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	postLogin := func(values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		return env.do("POST", "/login", strings.NewReader(values.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		})
	}
	// Default sign-in is persistent for the configured remember window (60 days).
	code, _, err := env.srv.Pairs.Issue(env.now, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rec := postLogin(url.Values{"code": {code}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("persistent login = %d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v", cookies)
	}
	if got, want := cookies[0].MaxAge, 60*24*3600; got != want {
		t.Errorf("persistent cookie MaxAge = %d, want %d", got, want)
	}
	sessions := env.srv.Sessions.List(env.now)
	if len(sessions) != 1 || !sessions[0].Persistent {
		t.Errorf("persistent session record = %+v", sessions)
	}
	// The sessions API exposes the persistent flag for clients such as the TUI.
	rec = env.do("GET", "/api/sessions", nil, nil, cookies[0])
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"persistent":true`) {
		t.Errorf("GET /api/sessions = %d %s", rec.Code, rec.Body.String())
	}
	// Visiting /login while signed in redirects to the dashboard.
	rec = env.do("GET", "/login", nil, nil, cookies[0])
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Errorf("GET /login while signed in = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// The checkbox creates a temporary 3-hour session.
	env.now = env.now.Add(time.Second)
	code, _, err = env.srv.Pairs.Issue(env.now, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rec = postLogin(url.Values{"code": {code}, "temporary": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("temporary login = %d body=%s", rec.Code, rec.Body.String())
	}
	tmpCookies := rec.Result().Cookies()
	if len(tmpCookies) != 1 {
		t.Fatalf("temporary cookies = %v", tmpCookies)
	}
	if got, want := tmpCookies[0].MaxAge, 3*3600; got != want {
		t.Errorf("temporary cookie MaxAge = %d, want %d", got, want)
	}
	sessions = env.srv.Sessions.List(env.now)
	if len(sessions) != 2 {
		t.Fatalf("sessions after temporary login = %d, want 2", len(sessions))
	}
	foundTemporary := false
	for _, s := range sessions {
		if !s.Persistent {
			foundTemporary = true
			if !s.AbsUntil.Equal(env.now.Add(3 * time.Hour)) {
				t.Errorf("temporary session expires %v, want %v", s.AbsUntil, env.now.Add(3*time.Hour))
			}
		}
	}
	if !foundTemporary {
		t.Errorf("no temporary session recorded: %+v", sessions)
	}
}

func TestPairingRequestNotification(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	rec := env.do("GET", "/login", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Send pairing request to device") {
		t.Fatalf("login page missing pairing request button: %d", rec.Code)
	}
	postRequest := func() *httptest.ResponseRecorder {
		t.Helper()
		return env.do("POST", "/login/pair-request", strings.NewReader(url.Values{"next": {"/apps"}}.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		})
	}
	rec = postRequest()
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login?requested=1") {
		t.Fatalf("pair request = %d loc=%q body=%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	notice := filepath.Join(env.home, ".local", "state", "gh0st", "notify", "wisputer.pair")
	data, err := os.ReadFile(notice)
	if err != nil {
		t.Fatalf("pairing notification not written: %v", err)
	}
	text := string(data)
	for _, want := range []string{"title=Browser pairing request\n", "192.168.1.50", "tone=warning\n", "open=wisputer\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("notification missing %q:\n%s", want, text)
		}
	}
	rec = env.do("GET", "/login?requested=1", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Pairing request sent to the device") {
		t.Errorf("requested notice missing: %d body=%s", rec.Code, rec.Body.String())
	}
	// The second request in the window is allowed; the third is rate limited.
	if rec = postRequest(); rec.Code != http.StatusSeeOther {
		t.Errorf("second pair request = %d", rec.Code)
	}
	if rec = postRequest(); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("rate limited pair request = %d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestLoginPageUsesConfiguredSessionLifetimes(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cfg := *env.srv.Config()
	cfg.Session.RememberDays = 45
	cfg.Session.TemporaryHours = 5
	if err := env.srv.SetConfig(&cfg); err != nil {
		t.Fatal(err)
	}
	rec := env.do("GET", "/login", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	})
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "after 5 hours") || !strings.Contains(body, "for 45 days") {
		t.Errorf("login page does not reflect configured lifetimes: %d\n%s", rec.Code, body)
	}
}
