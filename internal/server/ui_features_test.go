package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFilesCopyMoveAndContextUI(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)
	docs := filepath.Join(env.home, "docs")
	dest := filepath.Join(env.home, "dest")
	moved := filepath.Join(env.home, "moved")
	for _, d := range []string{docs, dest, moved} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(docs, "a.txt")
	if err := os.WriteFile(src, []byte("hello copy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	post := func(action string, vals url.Values) *httptest.ResponseRecorder {
		t.Helper()
		vals.Set("_csrf", csrf)
		return env.do("POST", action, strings.NewReader(vals.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
	}

	rec := env.do("GET", "/files?path="+url.QueryEscape(docs), nil, nil, cookies...)
	body := rec.Body.String()
	for _, want := range []string{`id="file-manager"`, `data-file-row`, `id="file-ctx"`, `id="file-modal"`} {
		if rec.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("files page missing %q: %d", want, rec.Code)
		}
	}

	// Copy file twice: second copy gets a unique " copy" suffix.
	rec = post("/files/copy", url.Values{"path": {src}, "dest": {dest}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("copy file = %d body=%s", rec.Code, rec.Body.String())
	}
	if b, err := os.ReadFile(filepath.Join(dest, "a.txt")); err != nil || string(b) != "hello copy\n" {
		t.Fatalf("copied file = %q err=%v", b, err)
	}
	rec = post("/files/copy", url.Values{"path": {src}, "dest": {dest}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("second copy = %d", rec.Code)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "a copy.txt")); err != nil || string(b) != "hello copy\n" {
		t.Errorf("unique copy name wrong: %q err=%v", b, err)
	}

	// Move into another folder.
	rec = post("/files/move", url.Values{"path": {filepath.Join(dest, "a copy.txt")}, "dest": {moved}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("move = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dest, "a copy.txt")); !os.IsNotExist(err) {
		t.Errorf("moved source still exists")
	}
	if _, err := os.Stat(filepath.Join(moved, "a copy.txt")); err != nil {
		t.Errorf("moved target missing: %v", err)
	}
	// Move to a destination with the same name is refused.
	if err := os.WriteFile(filepath.Join(docs, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moved, "b.txt"), []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = post("/files/move", url.Values{"path": {filepath.Join(docs, "b.txt")}, "dest": {moved}})
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.Contains(loc, "tone=danger") {
		t.Errorf("move collision = %d loc=%q", rec.Code, loc)
	}
	if _, err := os.Stat(filepath.Join(docs, "b.txt")); err != nil {
		t.Errorf("source lost after refused move: %v", err)
	}

	// Copying a folder into itself is refused.
	sub := filepath.Join(docs, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	rec = post("/files/copy", url.Values{"path": {docs}, "dest": {sub}})
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.Contains(loc, "tone=danger") {
		t.Errorf("self copy = %d loc=%q", rec.Code, loc)
	}
	if _, err := os.Stat(filepath.Join(sub, "docs")); !os.IsNotExist(err) {
		t.Errorf("folder copied into itself")
	}
	// Copying a read-only source directory still succeeds (temporary writable
	// mode while populating, source permissions restored afterwards).
	if runtime.GOOS != "windows" {
		ro := filepath.Join(docs, "readonly")
		if err := os.MkdirAll(ro, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ro, "inside.txt"), []byte("inside"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(ro, 0o555); err != nil {
			t.Fatal(err)
		}
		rec = post("/files/copy", url.Values{"path": {ro}, "dest": {dest}})
		if rec.Code != http.StatusSeeOther || strings.Contains(rec.Header().Get("Location"), "tone=danger") {
			t.Errorf("read-only dir copy = %d loc=%q", rec.Code, rec.Header().Get("Location"))
		}
		if b, err := os.ReadFile(filepath.Join(dest, "readonly", "inside.txt")); err != nil || string(b) != "inside" {
			t.Errorf("read-only dir copy missing child: %q err=%v", b, err)
		}
		if fi, err := os.Stat(filepath.Join(dest, "readonly")); err != nil || fi.Mode().Perm() != 0o555 {
			t.Errorf("copied dir mode = %v err=%v", fi, err)
		}
		_ = os.Chmod(ro, 0o755)
		_ = os.Chmod(filepath.Join(dest, "readonly"), 0o755)
	}
	// Symlinks cannot be copied or moved (the final component is not dereferenced).
	if runtime.GOOS != "windows" {
		link := filepath.Join(docs, "link.txt")
		if err := os.Symlink(filepath.Join(dest, "a.txt"), link); err != nil {
			t.Logf("symlink unsupported: %v", err)
		} else {
			for _, action := range []string{"/files/copy", "/files/move"} {
				rec = post(action, url.Values{"path": {link}, "dest": {moved}})
				if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "tone=danger") {
					t.Errorf("%s symlink = %d loc=%q", action, rec.Code, rec.Header().Get("Location"))
				}
			}
			if _, err := os.Lstat(link); err != nil {
				t.Errorf("symlink removed or moved: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(dest, "a.txt")); err != nil {
				t.Errorf("symlink target moved: %v", err)
			}
		}
	}
	// Destination outside home is refused.
	outside := t.TempDir()
	rec = post("/files/copy", url.Values{"path": {src}, "dest": {outside}})
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.Contains(loc, "tone=danger") {
		t.Errorf("outside copy = %d loc=%q", rec.Code, loc)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("wrote outside home: %v", entries)
	}
}

func TestDashboardPollsAndKernelLogs(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, _ := env.login(testPassword)
	rec := env.do("GET", "/", nil, nil, cookies...)
	body := rec.Body.String()
	for _, want := range []string{`id="dash-body"`, `hx-trigger="load, every 2s"`, `hx-target="#dash-body"`} {
		if rec.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
	rec = env.do("GET", "/", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if strings.Contains(rec.Body.String(), "System updates") || strings.Contains(rec.Body.String(), "Gh0st update") {
		t.Errorf("dashboard still exposes the Gh0st system-update channel")
	}
	rec = env.do("GET", "/logs?source=dmesg", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Kernel log (dmesg)") {
		t.Errorf("logs page missing dmesg source: %d", rec.Code)
	}
	rec = env.do("GET", "/api/logs?source=dmesg", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"source":"dmesg"`) {
		t.Errorf("api dmesg logs = %d body=%s", rec.Code, rec.Body.String())
	}
	// Packages page is a generic paginated/filterable package manager; it does
	// not expose the Gh0st OS system-update channel or background job pages.
	rec = env.do("GET", "/packages", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	page := rec.Body.String()
	for _, want := range []string{"Available", "Installed", "Updates", `action="/packages"`} {
		if rec.Code != http.StatusOK || !strings.Contains(page, want) {
			t.Errorf("packages page missing %q: %d", want, rec.Code)
		}
	}
	if strings.Contains(page, "Gh0st system updates") || strings.Contains(page, "Recent jobs") || strings.Contains(page, `/jobs/`) {
		t.Errorf("packages page still shows Gh0st update or background jobs UI")
	}
	rec = env.do("GET", "/packages?q=zerodesk&filter=removable", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "zerodesk") || !strings.Contains(rec.Body.String(), "Showing 1-1 of 1") {
		t.Errorf("packages filtering failed: %d", rec.Code)
	}
	// After a daemon restart an old job id returns a terminal history modal
	// (200, no polling) instead of leaving an HTMX request stuck on 404.
	rec = env.do("GET", "/packages/jobs/0123456789abcdef/fragment", nil, func(r *http.Request) {
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "history") || strings.Contains(rec.Body.String(), "hx-get=") {
		t.Errorf("history job fragment = %d body=%.300s", rec.Code, rec.Body.String())
	}
}

func TestWebcamJPEGStreamParser(t *testing.T) {
	frame1 := []byte{0xFF, 0xD8, 1, 2, 3, 0xFF, 0xD9}
	frame2 := []byte{0xFF, 0xD8, 4, 5, 0xFF, 0xD9}
	junk := []byte{0x00, 0xFF, 0x11}
	js := newJPEGStream(bytes.NewReader(append(append(append([]byte{}, junk...), frame1...), frame2...)))
	for i, want := range [][]byte{frame1, frame2} {
		got, err := js.Next()
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("frame %d = %x err=%v, want %x", i, got, err, want)
		}
	}
	env := newTestEnv(t)
	env.assist()
	cookies, _ := env.login(testPassword)
	rec := env.do("GET", "/webcam", nil, nil, cookies...)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `id="webcam-root"`) {
		t.Errorf("webcam page = %d", rec.Code)
	}
}
