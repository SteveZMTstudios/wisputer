package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopFilesAndVdeskPages(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	for _, tc := range []struct{ path, want string }{
		{"/desktop", `id="zd"`},
		{"/desktop", `id="zd-dock"`},
		{"/files", `id="file-manager"`},
		{"/files", `data-file-row`},
		{"/webcam", `id="webcam-root"`},
		{"/virtual-desktop", "vdesk-host"},
	} {
		rec := env.do("GET", tc.path, nil, nil, cookies...)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("GET %s = %d body missing %q", tc.path, rec.Code, tc.want)
		}
	}

	for _, path := range []string{
		"/static/zerodesk.css", "/static/zerodesk.js", "/static/wallpapers/ridges-light.svg",
		"/static/vendor/novnc/novnc.bundle.js", "/static/webcam.js", "/static/files.js",
	} {
		rec := env.do("GET", path, nil, nil)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("GET %s = %d (len %d)", path, rec.Code, rec.Body.Len())
		}
	}

	// Upload a file into the user's home and download it back.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("_csrf", csrf)
	_ = mw.WriteField("path", env.home)
	fw, _ := mw.CreateFormFile("file", "hello.txt")
	_, _ = fw.Write([]byte("hello wisputer\n"))
	_ = mw.Close()
	rec := env.do("POST", "/files/upload", &body, func(r *http.Request) {
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("upload status = %d body=%s", rec.Code, rec.Body.String())
	}
	uploaded := filepath.Join(env.home, "hello.txt")
	if b, err := os.ReadFile(uploaded); err != nil || string(b) != "hello wisputer\n" {
		t.Fatalf("uploaded file = %q err=%v", b, err)
	}
	rec = env.do("GET", "/files/download?path="+url.QueryEscape(uploaded), nil, nil, cookies...)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello wisputer\n" {
		t.Errorf("download = %d %q", rec.Code, rec.Body.String())
	}

	// Deleting a file inside home removes it.
	form := url.Values{"_csrf": {csrf}, "path": {uploaded}}
	rec = env.do("POST", "/files/delete", strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", csrf)
	}, cookies...)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(uploaded); !os.IsNotExist(err) {
		t.Errorf("file still exists after delete: %v", err)
	}
}
