//go:build unix

package server

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"wisputer/internal/gh0st"
)

// startVirtualDesktop launches a private headless sway compositor and a
// localhost-only wayvnc server without authentication. The browser client is
// tunneled through the authenticated wisputer WebSocket.
func startVirtualDesktop(p gh0st.Paths) (int, func(), error) {
	base := filepath.Join(p.StateDir, "vdesk")
	rt := filepath.Join(base, "runtime")
	_ = os.RemoveAll(base)
	if err := os.MkdirAll(rt, 0o700); err != nil {
		return 0, nil, err
	}
	if err := os.Chmod(base, 0o700); err != nil {
		return 0, nil, err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	swayCfg := filepath.Join(base, "sway.conf")
	wayvncCfg := filepath.Join(base, "wayvnc.conf")
	cfg := "output * bg #1e1e2e solid_color\n" +
		"default_border pixel 1\n" +
		"gaps inner 6\n" +
		"exec foot\n"
	if err := os.WriteFile(swayCfg, []byte(cfg), 0o600); err != nil {
		return 0, nil, err
	}
	vcfg := fmt.Sprintf("address=127.0.0.1\nport=%d\nenable_auth=false\n", port)
	if err := os.WriteFile(wayvncCfg, []byte(vcfg), 0o600); err != nil {
		return 0, nil, err
	}

	env := append(os.Environ(),
		"XDG_RUNTIME_DIR="+rt,
		"XDG_SESSION_TYPE=wayland",
		"WLR_BACKENDS=headless",
		"WLR_LIBINPUT_NO_DEVICES=1",
		"WLR_RENDERER=pixman",
		"WLR_HEADLESS_OUTPUTS=1",
		"MOZ_ENABLE_WAYLAND=1",
		"LANG=C.UTF-8",
	)

	swayPath := "/usr/bin/sway"
	if _, err := os.Stat(swayPath); err != nil {
		if found, lerr := exec.LookPath("sway"); lerr == nil {
			swayPath = found
		}
	}
	sway := exec.Command(swayPath, "-c", swayCfg)
	sway.Env = env
	sway.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	sway.Stdout = nil
	sway.Stderr = nil
	if err := sway.Start(); err != nil {
		return 0, nil, fmt.Errorf("start sway: %w", err)
	}
	swayDone := make(chan struct{})
	go func() { _ = sway.Wait(); close(swayDone) }()

	stop := func() {
		_ = syscall.Kill(-sway.Process.Pid, syscall.SIGTERM)
		select {
		case <-swayDone:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-sway.Process.Pid, syscall.SIGKILL)
			<-swayDone
		}
	}

	// Wait for the Wayland socket created by sway.
	sock := filepath.Join(rt, "wayland-1")
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		select {
		case <-swayDone:
			stop()
			return 0, nil, errors.New("sway exited before creating the virtual display")
		default:
		}
		if time.Now().After(deadline) {
			stop()
			return 0, nil, errors.New("timed out waiting for the virtual display")
		}
		time.Sleep(100 * time.Millisecond)
	}

	venv := append(append([]string(nil), env...), "WAYLAND_DISPLAY=wayland-1")
	wayvnc := exec.Command("wayvnc", "-C", wayvncCfg, "127.0.0.1", strconv.Itoa(port))
	wayvnc.Env = venv
	wayvnc.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := wayvnc.Start(); err != nil {
		stop()
		return 0, nil, fmt.Errorf("start wayvnc: %w", err)
	}
	wayvncDone := make(chan struct{})
	go func() { _ = wayvnc.Wait(); close(wayvncDone) }()

	stopAll := func() {
		_ = syscall.Kill(-wayvnc.Process.Pid, syscall.SIGTERM)
		select {
		case <-wayvncDone:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-wayvnc.Process.Pid, syscall.SIGKILL)
			<-wayvncDone
		}
		stop()
	}

	deadline = time.Now().Add(8 * time.Second)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for {
		c, derr := net.DialTimeout("tcp", addr, 300*time.Millisecond)
		if derr == nil {
			_ = c.Close()
			break
		}
		select {
		case <-wayvncDone:
			stopAll()
			return 0, nil, errors.New("wayvnc exited before listening")
		default:
		}
		if time.Now().After(deadline) {
			stopAll()
			return 0, nil, errors.New("timed out waiting for wayvnc")
		}
		time.Sleep(100 * time.Millisecond)
	}
	return port, stopAll, nil
}
