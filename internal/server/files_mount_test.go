package server

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

func TestMountExternalVolumeViaHelper(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "gh0st-helper")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{}
	fr.fn = func(req runner.Request) runner.Result {
		joined := req.Path + " " + strings.Join(req.Args, " ")
		if strings.Contains(joined, "drive mount sda1") {
			return runner.Result{Stdout: []byte("mounted /run/media/steve/CHIPFANCIER SE\n")}
		}
		return runner.Result{ExitCode: 1, Stderr: []byte("unexpected " + joined)}
	}
	s := &Server{
		P:      gh0st.Paths{Helper: helper},
		Helper: gh0st.Helper{Runner: fr, P: gh0st.Paths{Helper: helper}},
		Runner: fr,
	}
	mp, err := s.mountExternalVolume(context.Background(), "sda1")
	if err != nil {
		t.Fatalf("mountExternalVolume: %v", err)
	}
	if mp != "/run/media/steve/CHIPFANCIER SE" {
		t.Errorf("mount point = %q", mp)
	}
	if _, err := s.mountExternalVolume(context.Background(), "../sda1"); err == nil {
		t.Error("invalid block name was accepted")
	}
}

func TestMountHelpersParsePaths(t *testing.T) {
	if got := parseHelperMountedPath("noise\nmounted /run/media/steve/USB Drive\n"); got != "/run/media/steve/USB Drive" {
		t.Errorf("helper path = %q", got)
	}
	if got := parseUdisksMountedPath("Mounted /dev/sda1 at /media/steve/USB Drive.\n"); got != "/media/steve/USB Drive" {
		t.Errorf("udisks path = %q", got)
	}
}

func TestFilesPageShowsUnmountedVolumeAndMountValidatesDevice(t *testing.T) {
	env := newTestEnv(t)
	env.run.fn = func(req runner.Request) runner.Result {
		base := filepath.Base(req.Path)
		if base == "lsblk" {
			return runner.Result{Stdout: []byte(`{"blockdevices":[{"name":"sdb","type":"disk","tran":"usb","model":"USB Stick","children":[{"name":"sdb1","type":"part","fstype":"exfat","label":"STICK","size":1000,"mountpoint":null}]}]}`)}
		}
		return runner.Result{ExitCode: 1, Stderr: []byte("unexpected")}
	}
	cookies, csrf := env.login(testPassword)
	page := env.do("GET", "/files", nil, nil, cookies...)
	if page.Code != http.StatusOK {
		t.Fatalf("GET /files = %d", page.Code)
	}
	body := page.Body.String()
	for _, want := range []string{`action="/files/mount"`, `value="sdb1"`, `STICK`} {
		if !strings.Contains(body, want) {
			t.Errorf("files page missing %q", want)
		}
	}
	if !strings.Contains(body, "未挂载") && !strings.Contains(body, "unmounted") {
		t.Error("files page missing unmounted badge")
	}
	post := func(dev string) *http.Response {
		form := url.Values{"device": {dev}, "_csrf": {csrf}}
		return env.do("POST", "/files/mount", strings.NewReader(form.Encode()), func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-CSRF-Token", csrf)
		}, cookies...).Result()
	}
	resp := post("../sdb1")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "tone=danger") {
		t.Errorf("traversal mount = %d loc=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = post("sdb9")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "tone=warning") {
		t.Errorf("unknown volume mount = %d loc=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if env.run.count("drive mount") != 0 {
		t.Error("mount request reached the helper for an unlisted device")
	}
}
