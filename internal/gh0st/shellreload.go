package gh0st

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/runner"
)

// ShellPID asks the user manager for gh0st.service's main pid. It uses the
// caller's environment (XDG_RUNTIME_DIR, DBUS_SESSION_BUS_ADDRESS), which the
// systemd unit sets explicitly.
func ShellPID(ctx context.Context, r runner.Runner, p Paths) (int, error) {
	if r == nil {
		r = runner.OS{}
	}
	sc := p.Systemctl
	if sc == "" {
		sc = "/usr/bin/systemctl"
	}
	res := r.Run(ctx, runner.Request{
		Path:    sc,
		Args:    []string{"--user", "show", "-p", "MainPID", "--value", "gh0st.service"},
		Timeout: 4 * time.Second,
	})
	if res.Err != nil || res.ExitCode != 0 {
		return 0, fmt.Errorf("query gh0st.service: %s", firstLineOr(res.Stderr, res.Err))
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(res.Stdout)))
	if err != nil || pid <= 1 {
		return 0, fmt.Errorf("gh0st.service has no main pid (%q)", strings.TrimSpace(string(res.Stdout)))
	}
	// When /proc is available, make sure this really is the Gh0st shell before
	// sending it a signal.
	if cmd, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		line := strings.ReplaceAll(string(cmd), "\x00", " ")
		if !strings.Contains(line, "gh0st") || !strings.Contains(line, "shell") {
			return 0, fmt.Errorf("pid %d is not the gh0st shell", pid)
		}
	}
	return pid, nil
}

// ReloadShell sends SIGHUP to the Gh0st shell so it re-reads config.json,
// settings and pins and rescans applications. Errors are returned for logging
// only; callers still report the settings change as saved.
func ReloadShell(ctx context.Context, r runner.Runner, p Paths) (int, error) {
	pid, err := ShellPID(ctx, r, p)
	if err != nil {
		return 0, err
	}
	if err := signalSIGHUP(pid); err != nil {
		return pid, err
	}
	return pid, nil
}

func firstLineOr(b []byte, err error) string {
	if s := runner.Line(b); s != "" {
		return s
	}
	if err != nil {
		return err.Error()
	}
	return "command failed"
}
