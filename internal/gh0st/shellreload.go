package gh0st

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"wisputer/internal/runner"
)

// ShellPID finds the running Gh0st shell's main process for the current user
// by reading /proc, without invoking systemctl.
func ShellPID(ctx context.Context, p Paths) (int, error) {
	_ = ctx
	uid := os.Getuid()
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return 0, fmt.Errorf("list /proc: %w", err)
	}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 {
			continue
		}
		dir := filepath.Join("/proc", e.Name())
		fi, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if uid >= 0 {
			if owner, _ := OwnerUID(fi); owner != ^uint32(0) && int(owner) != uid {
				continue
			}
		}
		cmd, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || len(cmd) == 0 {
			continue
		}
		line := strings.ReplaceAll(string(cmd), "\x00", " ")
		if strings.Contains(line, "gh0st") && strings.Contains(line, "shell") {
			return pid, nil
		}
	}
	return 0, errors.New("gh0st shell process not found")
}

// ReloadShell sends SIGHUP to the user's Gh0st shell so it re-reads config,
// settings and pins and rescans applications. It needs no privilege beyond
// the current user.
func ReloadShell(ctx context.Context, r runner.Runner, p Paths) (int, error) {
	_ = r
	pid, err := ShellPID(ctx, p)
	if err != nil {
		return 0, err
	}
	if err := signalSIGHUP(pid); err != nil {
		return pid, err
	}
	return pid, nil
}
