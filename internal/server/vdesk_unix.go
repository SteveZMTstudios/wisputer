//go:build unix

package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wisputer/internal/gh0st"
)

// detectWaylandDesktop looks for a running wlroots desktop session (for
// example Gh0st OS's HDMI sway desktop) and returns its Wayland display and
// first enabled output. A real HDMI output wins over a headless output.
func detectWaylandDesktop(ctx context.Context, runtime string) (display, output string) {
	ents, err := os.ReadDir(runtime)
	if err != nil {
		return "", ""
	}
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, "wayland-") || strings.HasSuffix(name, ".lock") {
			continue
		}
		rctx, rcancel := context.WithTimeout(ctx, 2*time.Second)
		cmd := exec.CommandContext(rctx, "wlr-randr")
		cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtime, "WAYLAND_DISPLAY="+name)
		out, err := cmd.Output()
		rcancel()
		if err != nil {
			continue
		}
		var cur, best string
		var curEnabled, bestHeadless bool
		flush := func() {
			if cur == "" || !curEnabled {
				return
			}
			hl := strings.HasPrefix(cur, "NOOP") || strings.HasPrefix(cur, "HEADLESS")
			if best == "" || (bestHeadless && !hl) {
				best, bestHeadless = cur, hl
			}
		}
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			line := sc.Text()
			if line != "" && !strings.HasPrefix(line, " ") {
				flush()
				fields := strings.Fields(line)
				if len(fields) > 0 {
					cur = fields[0]
					curEnabled = false
				}
				continue
			}
			if strings.TrimSpace(line) == "Enabled: yes" {
				curEnabled = true
			}
		}
		flush()
		if best != "" {
			return name, best
		}
	}
	return "", ""
}

func prepareBundledWayvnc(p gh0st.Paths) string {
	if runtime.GOOS != "linux" || runtime.GOARCH != "arm64" || len(bundledWayvnc) == 0 {
		return ""
	}
	// The state dir may be on a noexec filesystem; fall back to /tmp in that
	// case only if execution from the state dir is refused.
	dirs := []string{filepath.Join(p.StateDir, "tools")}
	if p.StateDir != "" {
		dirs = append(dirs, filepath.Join(os.TempDir(), fmt.Sprintf("wisputer-tools-%d", os.Getuid())))
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		path := filepath.Join(dir, "wayvnc-0.9.1-wisputer")
		if b, err := os.ReadFile(path); err == nil && bytes.Equal(b, bundledWayvnc) {
			return path
		}
		tmp, err := os.CreateTemp(dir, "wayvnc-*")
		if err != nil {
			continue
		}
		name := tmp.Name()
		_, werr := tmp.Write(bundledWayvnc)
		cerr := tmp.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(name)
			continue
		}
		_ = os.Chmod(name, 0o700)
		if err := os.Rename(name, path); err != nil {
			_ = os.Remove(name)
			_ = os.Remove(path)
			if err2 := os.WriteFile(path, bundledWayvnc, 0o700); err2 != nil {
				continue
			}
		}
		return path
	}
	return ""
}

func wayvncCandidates(p gh0st.Paths) []string {
	var out []string
	if b := prepareBundledWayvnc(p); b != "" {
		out = append(out, b)
	}
	if sys, err := exec.LookPath("wayvnc"); err == nil {
		dup := false
		for _, b := range out {
			if b == sys {
				dup = true
			}
		}
		if !dup {
			out = append(out, sys)
		}
	}
	return out
}

// waylandRuntimeCandidates lists XDG runtime directories that may host the
// device user's Wayland desktop session.
func waylandRuntimeCandidates() []string {
	var out []string
	seen := map[string]bool{}
	add := func(dir string) {
		if dir == "" || seen[dir] {
			return
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return
		}
		seen[dir] = true
		out = append(out, dir)
	}
	add(os.Getenv("XDG_RUNTIME_DIR"))
	if uid := os.Getuid(); uid > 0 {
		add(fmt.Sprintf("/run/user/%d", uid))
	}
	return out
}

func startWayvnc(bin string, env []string, cfgPath string, port int, output string) (*exec.Cmd, chan struct{}, error) {
	args := []string{"-C", cfgPath}
	if output != "" {
		args = append(args, "-o", output)
	}
	args = append(args, "127.0.0.1", strconv.Itoa(port))
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start wayvnc: %w", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return cmd, done, nil
}

func stopGroup(cmd *exec.Cmd, done chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			// An unkillable (D-state) child must not wedge every later
			// virtual-desktop acquisition.
		}
	}
}

func waitPort(port int, pid int, done chan struct{}, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = c.Close()
			select {
			case <-done:
				return errors.New("wayvnc exited before listening")
			default:
			}
			if portOwnedByPID(port, pid) {
				return nil
			}
		}
		select {
		case <-done:
			return errors.New("wayvnc exited before listening")
		default:
		}
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for wayvnc")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// portOwnedByPID verifies on Linux that the listening socket on port belongs
// to pid, closing the bind race after pickPort closes its probe listener.
func portOwnedByPID(port, pid int) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	inode := listeningSocketInode(port)
	if inode == "" {
		return false
	}
	fdDir := fmt.Sprintf("/proc/%d/fd", pid)
	ents, err := os.ReadDir(fdDir)
	if err != nil {
		return false
	}
	want := "socket:[" + inode + "]"
	for _, e := range ents {
		if link, err := os.Readlink(filepath.Join(fdDir, e.Name())); err == nil && link == want {
			return true
		}
	}
	return false
}

func listeningSocketInode(port int) string {
	hexPort := fmt.Sprintf("%04X", port)
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) < 10 || f[3] != "0A" {
				continue
			}
			local := f[1]
			if i := strings.LastIndexByte(local, ':'); i >= 0 && strings.EqualFold(local[i+1:], hexPort) {
				return f[9]
			}
		}
	}
	return ""
}

func pickPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// startVirtualDesktop attaches to an existing HDMI/Wayland desktop when one
// is running. Otherwise it starts sway on card0 (HDMI) with the Gh0st OS
// seat-less settings; if no usable DRM output exists (for example on a server
// without HDMI) it falls back to a private headless sway output.
func startVirtualDesktop(ctx context.Context, p gh0st.Paths) (int, func(), error) {
	port, err := pickPort()
	if err != nil {
		return 0, nil, err
	}
	base := filepath.Join(p.StateDir, "vdesk")
	rt := filepath.Join(base, "runtime")
	_ = os.RemoveAll(base)
	if err := os.MkdirAll(rt, 0o700); err != nil {
		return 0, nil, err
	}
	_ = os.Chmod(base, 0o700)
	wayvncCfg := filepath.Join(base, "wayvnc.conf")
	if err := os.WriteFile(wayvncCfg, []byte(fmt.Sprintf("address=127.0.0.1\nport=%d\nenable_auth=false\n", port)), 0o600); err != nil {
		return 0, nil, err
	}

	// 1. An existing Wayland desktop (e.g. Gh0st OS HDMI sway) is used directly
	// so the browser sees exactly the same screen as the HDMI output.
	runtimes := waylandRuntimeCandidates()
	for _, runtime := range runtimes {
		display, output := detectWaylandDesktop(ctx, runtime)
		if display == "" {
			continue
		}
		env := append(os.Environ(), "XDG_RUNTIME_DIR="+runtime, "WAYLAND_DISPLAY="+display)
		for _, bin := range wayvncCandidates(p) {
			cmd, done, err := startWayvnc(bin, env, wayvncCfg, port, output)
			if err != nil {
				continue
			}
			if err := waitPort(port, cmd.Process.Pid, done, 8*time.Second); err == nil {
				return port, func() { stopGroup(cmd, done) }, nil
			}
			stopGroup(cmd, done)
		}
	}
	bins := wayvncCandidates(p)
	if len(bins) == 0 {
		return 0, nil, errors.New("wayvnc is not installed")
	}

	// 2. Start our own sway. HDMI/DRM is tried first, then headless.
	swayCfg := filepath.Join(base, "sway.conf")
	cfg := "output * bg #1e1e2e solid_color\n" +
		"default_border pixel 1\n" +
		"gaps inner 6\n" +
		"exec foot\n"
	if err := os.WriteFile(swayCfg, []byte(cfg), 0o600); err != nil {
		return 0, nil, err
	}
	baseEnv := append(os.Environ(),
		"XDG_RUNTIME_DIR="+rt,
		"XDG_SESSION_TYPE=wayland",
		"LANG=C.UTF-8",
		"MOZ_ENABLE_WAYLAND=1",
		"WLR_RENDERER=pixman",
		"WLR_LIBINPUT_NO_DEVICES=1",
	)
	// Remove inherited variables that would force a different backend.
	cleanEnv := func(extra ...string) []string {
		out := make([]string, 0, len(baseEnv)+len(extra))
		for _, e := range baseEnv {
			k, _, _ := strings.Cut(e, "=")
			switch k {
			case "WLR_BACKENDS", "WLR_DRM_DEVICES", "LIBSEAT_BACKEND", "WAYLAND_DISPLAY", "DISPLAY", "WLR_HEADLESS_OUTPUTS":
				continue
			}
			out = append(out, e)
		}
		return append(out, extra...)
	}

	trySway := func(extra ...string) (*exec.Cmd, chan struct{}, string, error) {
		// Use a clean runtime dir for each attempt so the socket is wayland-1.
		for _, e := range mustReadDir(rt) {
			_ = os.RemoveAll(filepath.Join(rt, e.Name()))
		}
		sway := exec.Command("/usr/bin/sway", "-c", swayCfg)
		if _, err := os.Stat("/usr/bin/sway"); err != nil {
			if path, lerr := exec.LookPath("sway"); lerr == nil {
				sway = exec.Command(path, "-c", swayCfg)
			}
		}
		sway.Env = cleanEnv(extra...)
		sway.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := sway.Start(); err != nil {
			return nil, nil, "", fmt.Errorf("start sway: %w", err)
		}
		done := make(chan struct{})
		go func() { _ = sway.Wait(); close(done) }()
		sock := filepath.Join(rt, "wayland-1")
		deadline := time.Now().Add(6 * time.Second)
		for {
			if _, err := os.Stat(sock); err == nil {
				return sway, done, "wayland-1", nil
			}
			select {
			case <-done:
				return nil, nil, "", errors.New("sway exited before creating the display")
			default:
			}
			if time.Now().After(deadline) {
				stopGroup(sway, done)
				return nil, nil, "", errors.New("timed out waiting for sway")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	var sway *exec.Cmd
	var swayDone chan struct{}
	display := ""
	// HDMI through vc4 DRM, with no seat/VT takeover (same environment as the
	// Gh0st OS Desktop app).
	if fi, err := os.Stat("/dev/dri/card0"); err == nil && !fi.IsDir() {
		if c, d, disp, err := trySway("LIBSEAT_BACKEND=noop", "WLR_DRM_DEVICES=/dev/dri/card0"); err == nil {
			sway, swayDone, display = c, d, disp
		}
	}
	if sway == nil {
		c, d, disp, err := trySway("WLR_BACKENDS=headless", "WLR_HEADLESS_OUTPUTS=1")
		if err != nil {
			return 0, nil, err
		}
		sway, swayDone, display = c, d, disp
	}
	stopAll := func() { stopGroup(sway, swayDone) }

	venv := cleanEnv("WAYLAND_DISPLAY=" + display)
	var wayvnc *exec.Cmd
	var vdone chan struct{}
	for _, bin := range bins {
		c, d, err := startWayvnc(bin, venv, wayvncCfg, port, "")
		if err != nil {
			continue
		}
		if err := waitPort(port, c.Process.Pid, d, 8*time.Second); err == nil {
			wayvnc, vdone = c, d
			break
		}
		stopGroup(c, d)
	}
	if wayvnc == nil {
		stopAll()
		return 0, nil, errors.New("wayvnc failed to listen")
	}
	stop := func() {
		stopGroup(wayvnc, vdone)
		stopAll()
	}
	return port, stop, nil
}

type dirEnt interface{ Name() string }

func mustReadDir(path string) []dirEnt {
	ents, err := os.ReadDir(path)
	if err != nil {
		return nil
	}
	out := make([]dirEnt, 0, len(ents))
	for _, e := range ents {
		out = append(out, e)
	}
	return out
}
