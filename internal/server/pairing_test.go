package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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
