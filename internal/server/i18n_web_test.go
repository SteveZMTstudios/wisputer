package server

import (
	"net/http"
	"regexp"
	"runtime"
	"testing"
)

// TestEnglishPagesHaveNoHan checks the documented bilingual invariant for the
// web UI: when English is selected, no Chinese user-facing copy leaks through.
// Windows host adapter names can be localized by the OS itself and are data,
// not wisputer copy, so this check is meaningful on the Linux target/CI.
func TestEnglishPagesHaveNoHan(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("host interface names may be localized by Windows")
	}
	env := newTestEnv(t)
	cookies, _ := env.login(testPassword)
	han := regexp.MustCompile(`\p{Han}`)
	for _, path := range []string{
		"/", "/apps", "/apps/zero-weather", "/apps/zerodesk", "/store", "/store/acidzero",
		"/packages", "/logs", "/files", "/processes", "/services", "/terminal",
		"/settings", "/desktop", "/virtual-desktop", "/webcam",
	} {
		rec := env.do("GET", path, nil, func(r *http.Request) {
			r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		}, cookies...)
		if rec.Code != 200 {
			t.Errorf("GET %s = %d", path, rec.Code)
			continue
		}
		if body := rec.Body.String(); han.MatchString(body) {
			// The language switch intentionally labels the Chinese option 中文.
			stripped := regexp.MustCompile(`>\s*中文\s*</a>`).ReplaceAllString(body, "></a>")
			if !han.MatchString(stripped) {
				continue
			}
			idx := han.FindStringIndex(stripped)
			start := idx[0] - 120
			if start < 0 {
				start = 0
			}
			end := idx[1] + 120
			if end > len(stripped) {
				end = len(stripped)
			}
			t.Errorf("English %s contains Han copy near: %q", path, stripped[start:end])
		}
	}
}
