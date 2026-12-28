package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wisputer/internal/runner"
)

func TestParseUpgradable(t *testing.T) {
	out := "Reading package lists...\n" +
		"Inst zerodesk [0.9.0] (0.10.1 Debian:13/stable [arm64])\n" +
		"Inst curl [8.0.1] (8.1.0 Debian:13/stable [arm64])\n" +
		"Conf zerodesk (0.10.1 Debian:13/stable [arm64])\n" +
		"Inst zerodesk [0.9.0] (0.10.1 Debian:13/stable [arm64])\n"
	rows := parseUpgradable(out)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2", rows)
	}
	if rows[0].Name != "zerodesk" || rows[0].From != "0.9.0" || rows[0].To != "0.10.1" {
		t.Errorf("row0 = %+v", rows[0])
	}
	if rows[1].Name != "curl" || rows[1].To != "8.1.0" {
		t.Errorf("row1 = %+v", rows[1])
	}
	listRows := parseUpgradableList("Listing...\nzerodesk/trixie-updates 0.10.1 arm64 [upgradable from: 0.9.0]\n")
	if len(listRows) != 1 || listRows[0].Name != "zerodesk" || listRows[0].From != "0.9.0" || listRows[0].To != "0.10.1" {
		t.Errorf("apt list rows = %+v", listRows)
	}
}

func TestValidSourceName(t *testing.T) {
	for _, ok := range []string{"debian.list", "gh0st.sources", "a-b_c.1.list"} {
		if !validSourceName(ok) {
			t.Errorf("%q should be allowed", ok)
		}
	}
	for _, bad := range []string{"../passwd.list", "x.list.bak", ".hidden.list", "a/b.list", "", "a..b.list"} {
		if validSourceName(bad) {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestCameraQueryAndQuality(t *testing.T) {
	r := httptest.NewRequest("GET", "/webcam/stream?size=800x600&fps=15", nil)
	w, h, fps := parseCameraQuery(r)
	if w != 800 || h != 600 || fps != 15 {
		t.Fatalf("query = %dx%d@%d", w, h, fps)
	}
	// Out-of-range and odd sizes are rejected back to the defaults.
	r = httptest.NewRequest("GET", "/webcam/stream?size=9999x121&fps=99", nil)
	w, h, fps = parseCameraQuery(r)
	if w != 640 || h != 480 || fps != 10 {
		t.Fatalf("bad query = %dx%d@%d", w, h, fps)
	}
	rpicam := withCameraQuality([]string{"-n", "--width", "640", "--height", "480", "--framerate", "10", "-o", "-"}, 800, 600, 15)
	joined := strings.Join(rpicam, " ")
	if !strings.Contains(joined, "--width 800 --height 600 --framerate 15") {
		t.Errorf("rpicam args = %s", joined)
	}
	ffmpeg := withCameraQuality([]string{"-f", "v4l2", "-video_size", "640x480", "-framerate", "10", "-i", "/dev/video0"}, 320, 240, 5)
	joined = strings.Join(ffmpeg, " ")
	if !strings.Contains(joined, "-video_size 320x240 -framerate 5") {
		t.Errorf("ffmpeg args = %s", joined)
	}
}

func TestNamedInstallRejectsProtectedPackages(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, csrf := env.login(testPassword)

	for _, name := range []string{"sudo", "linux-image-arm64", "gh0st-store"} {
		body := "_csrf=" + csrf + "&name=" + name + "&password=" + testPassword
		rec := env.do("POST", "/packages/install-name", strings.NewReader(body), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...)
		if rec.Code != http.StatusOK || !(strings.Contains(rec.Body.String(), "protected") || strings.Contains(rec.Body.String(), "受保护")) {
			t.Errorf("%s: code=%d body=%.300s", name, rec.Code, rec.Body.String())
		}
	}
	if n := env.run.count("apt-get"); n != 0 {
		t.Errorf("apt ran %d times for protected named installs", n)
	}
}

func TestReadCameraFrameTimeout(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	js := newJPEGStream(pr)
	start := time.Now()
	_, err := readCameraFrame(context.Background(), js, 60*time.Millisecond)
	if !errors.Is(err, errCameraFrameTimeout) {
		t.Fatalf("err = %v, want timeout", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
	if _, err := readCameraFrame(context.Background(), js, time.Second); err == nil {
		t.Fatalf("expected EOF after closing pipe")
	}
}

func TestPackagesAptManagementPage(t *testing.T) {
	env := newTestEnv(t)
	env.assist()
	cookies, _ := env.login(testPassword)

	srcDir := filepath.Join(env.root, "etc/apt/sources.list.d")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcTxt := filepath.Join(env.root, "etc/apt/sources.list")
	if err := os.WriteFile(srcTxt, []byte("deb https://deb.debian.org/debian trixie main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "gh0st.list"), []byte("deb https://example.invalid/gh0st stable main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.srv.P.SourcesTxt = srcTxt
	env.srv.P.SourcesDir = srcDir

	env.run.fn = func(req runner.Request) runner.Result {
		base := filepath.Base(req.Path)
		joined := strings.Join(req.Args, " ")
		switch {
		case base == "apt-cache" && strings.Contains(joined, "search"):
			return runner.Result{ExitCode: 0, Stdout: []byte("my-app - My test app\n")}
		case base == "apt" && strings.Contains(joined, "--upgradable"):
			return runner.Result{ExitCode: 0, Stdout: []byte("Listing...\nzerodesk/trixie-updates 0.10.1 arm64 [upgradable from: 0.9.0]\n")}
		case base == "sudo":
			return runner.Result{ExitCode: 0}
		}
		return runner.Result{ExitCode: 0}
	}

	get := func(path string) string {
		t.Helper()
		rec := env.do("GET", path, nil, func(r *http.Request) {
			r.Header.Set("Accept-Language", "en-US,en;q=0.9")
		}, cookies...)
		if rec.Code != 200 {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	installed := get("/packages?tab=installed&q=my-app")
	for _, want := range []string{"Disk space:", "progress-bar", "Update lists…", "Upload package…", "Configure APT", "Available", "Installed", "Updates"} {
		if !strings.Contains(installed, want) {
			t.Errorf("installed tab missing %q", want)
		}
	}
	updates := get("/packages?tab=updates")
	for _, want := range []string{"Upgradable packages (1)", "zerodesk", "0.9.0", "0.10.1", "Upgrade…"} {
		if !strings.Contains(updates, want) {
			t.Errorf("updates tab missing %q", want)
		}
	}
	avail := get("/packages?tab=available&q=my-app")
	for _, want := range []string{"my-app", "My test app", "Install…"} {
		if !strings.Contains(avail, want) {
			t.Errorf("available tab missing %q", want)
		}
	}
	cfgModal := get("/packages/config/modal")
	for _, want := range []string{"APT configuration", "sources.list", "gh0st.list", "Save", "deb https://example.invalid/gh0st stable main"} {
		if !strings.Contains(cfgModal, want) {
			t.Errorf("config modal missing %q", want)
		}
	}
}
