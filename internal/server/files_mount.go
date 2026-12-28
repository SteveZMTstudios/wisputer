package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"

	"wisputer/internal/runner"
)

var blockNameRe = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// handleFileMount mounts one listed removable partition and redirects into its
// mount point. The device must be present in the system's unmounted-volume
// list, so a crafted request cannot ask the helper to mount arbitrary names.
func (s *Server) handleFileMount(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	dev := strings.TrimSpace(formField(r, "device"))
	if !blockNameRe.MatchString(dev) || s.Sys == nil {
		s.redirectFlash(w, r, "/files", "danger", tr.T("无效的卷设备", "Invalid volume device"))
		return
	}
	var found bool
	for _, v := range s.Sys.ListUnmountedVolumes(r.Context()) {
		if v.Name == dev {
			found = true
			break
		}
	}
	if !found {
		s.redirectFlash(w, r, "/files", "warning", tr.T("未找到该未挂载卷", "That unmounted volume was not found"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	mp, err := s.mountExternalVolume(ctx, dev)
	if err != nil {
		s.redirectFlash(w, r, "/files", "danger", tr.T("挂载失败：", "Mount failed: ")+err.Error())
		return
	}
	s.redirectFlash(w, r, s.filesRedirect(mp), "success", tr.Tf("已挂载 %s", "Mounted %s", dev))
}

// mountExternalVolume mounts a removable partition through Gh0st OS's helper
// (which already exposes a narrow, polkit-allowed drive verb) and falls back
// to udisksctl on generic Linux desktops/hosts.
func (s *Server) mountExternalVolume(ctx context.Context, dev string) (string, error) {
	if !blockNameRe.MatchString(dev) {
		return "", errors.New("invalid volume device")
	}
	helper := s.P.Helper
	if helper == "" {
		helper = "/usr/libexec/gh0st-helper"
	}
	if fi, err := os.Stat(helper); err == nil && !fi.IsDir() {
		res := s.Helper.Run(ctx, []string{"drive", "mount", dev}, nil)
		if !res.OK() {
			return "", errors.New(res.Message())
		}
		if mp := parseHelperMountedPath(res.Stdout); mp != "" {
			return mp, nil
		}
		if mp := s.mountPointForSource(dev); mp != "" {
			return mp, nil
		}
		return "", errors.New("mounted, but the mount point could not be found")
	}
	if udisks, err := exec.LookPath("udisksctl"); err == nil {
		rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		res := s.Runner.Run(rctx, runner.Request{
			Path:    udisks,
			Args:    []string{"mount", "-b", "/dev/" + dev, "--no-user-interaction"},
			Timeout: 15 * time.Second,
		})
		if res.Err != nil || res.TimedOut || res.ExitCode != 0 {
			msg := runner.Sanitize(string(res.Stderr), 200)
			if msg == "" && res.Err != nil {
				msg = res.Err.Error()
			}
			if msg == "" {
				msg = "udisksctl mount failed"
			}
			return "", errors.New(msg)
		}
		if mp := parseUdisksMountedPath(string(res.Stdout)); mp != "" {
			return mp, nil
		}
		if mp := s.mountPointForSource(dev); mp != "" {
			return mp, nil
		}
		return "", errors.New("mounted, but the mount point could not be found")
	}
	return "", errors.New("no mount helper available (need gh0st-helper or udisksctl)")
}

func parseHelperMountedPath(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "mounted ") {
			if p := strings.TrimSpace(strings.TrimPrefix(line, "mounted ")); strings.HasPrefix(p, "/") {
				return p
			}
		}
	}
	return ""
}

func parseUdisksMountedPath(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.LastIndex(line, " at ")
		if idx < 0 {
			continue
		}
		p := strings.TrimSpace(strings.TrimSuffix(line[idx+4:], "."))
		if strings.HasPrefix(p, "/") {
			return p
		}
	}
	return ""
}

// mountPointForSource locates a freshly mounted volume by its device node when
// the mount tool did not print a usable mount path.
func (s *Server) mountPointForSource(dev string) string {
	if s.Sys == nil {
		return ""
	}
	for _, v := range s.Sys.ListMountedVolumes() {
		if path.Base(strings.ReplaceAll(v.Source, `\`, "/")) == dev {
			return v.Mount
		}
	}
	return ""
}
