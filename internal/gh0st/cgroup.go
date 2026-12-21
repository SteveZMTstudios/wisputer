package gh0st

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RunningState is what the cgroup tells us about an app.
type RunningState struct {
	State       string `json:"state"` // stopped, running, paused, unknown
	MemoryBytes int64  `json:"memory_bytes,omitempty"`
	PIDs        int    `json:"pids,omitempty"`
}

// ReadCgroupState reads app-<stem> below the Gh0st shell cgroup. Missing
// directories mean stopped; unreadable or unexpected content means unknown
// rather than a hard error.
func ReadCgroupState(cgroupRoot, stem string) RunningState {
	if cgroupRoot == "" || !ValidStem(stem) {
		return RunningState{State: "unknown"}
	}
	dir := filepath.Join(cgroupRoot, "app-"+stem)
	procs, err := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	if errors.Is(err, os.ErrNotExist) {
		return RunningState{State: "stopped"}
	}
	if err != nil {
		return RunningState{State: "unknown"}
	}
	pids := 0
	for _, l := range strings.Split(string(procs), "\n") {
		if strings.TrimSpace(l) != "" {
			pids++
		}
	}
	if pids == 0 {
		return RunningState{State: "stopped"}
	}
	state := "running"
	if b, err := os.ReadFile(filepath.Join(dir, "cgroup.freeze")); err == nil && strings.TrimSpace(string(b)) == "1" {
		state = "paused"
	}
	out := RunningState{State: state, PIDs: pids}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.current")); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
			out.MemoryBytes = n
		}
	}
	return out
}
