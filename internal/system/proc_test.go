package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProcessesParsesProcfs(t *testing.T) {
	root := t.TempDir()
	proc := filepath.Join(root, "proc")
	etc := filepath.Join(root, "etc")
	writeFile(t, filepath.Join(etc, "passwd"), "root:x:0:0:root:/root:/bin/sh\nsteve:x:1000:1000::/home/steve:/bin/sh\n")
	writeFile(t, filepath.Join(proc, "uptime"), "1000.00 900.00\n")
	writeFile(t, filepath.Join(proc, "loadavg"), "0.15 0.10 0.05 1/50 123\n")
	writeFile(t, filepath.Join(proc, "meminfo"), "MemTotal:       400000 kB\nMemFree:         50000 kB\nMemAvailable:   100000 kB\n")
	// 22 fields after the comm: state ppid ... utime stime ... nice threads ... starttime vsize rss.
	stat := "123 (my (proc)) S 1 1 1 0 -1 0 0 0 0 0 250 50 0 0 20 5 3 0 12345 1234 100\n"
	writeFile(t, filepath.Join(proc, "123", "stat"), stat)
	writeFile(t, filepath.Join(proc, "123", "status"), "Name:\tmy (proc)\nUid:\t1000\t1000\t1000\t1000\nVmRSS:\t   4096 kB\nThreads:\t4\n")
	writeFile(t, filepath.Join(proc, "123", "cmdline"), "sleep\x0025\x00")
	writeFile(t, filepath.Join(proc, "124", "stat"), "124 (kworker/0:1) S 2 2 2 0 -1 0 0 0 0 0 10 5 0 0 20 0 1 0 500 0 0\n")
	writeFile(t, filepath.Join(proc, "124", "status"), "Uid:\t0\t0\t0\t0\nThreads:\t1\n")
	writeFile(t, filepath.Join(proc, "self"), "not a pid")

	c := &Collector{Proc: proc, Etc: etc}
	snap := c.Processes()
	if snap.Total != 2 || snap.Running != 0 || snap.Sleeping != 2 {
		t.Fatalf("snapshot counts = %+v", snap)
	}
	if snap.Load1 != 0.15 || snap.Load5 != 0.10 || snap.Load15 != 0.05 {
		t.Errorf("load = %v %v %v", snap.Load1, snap.Load5, snap.Load15)
	}
	if snap.MemTotalKB != 400000 || snap.MemUsedKB != 300000 || snap.MemPercent != 75 {
		t.Errorf("memory = %+v", snap)
	}
	if snap.Threads != 5 {
		t.Errorf("threads = %d, want 5", snap.Threads)
	}
	// Sorted by CPU: 123 has 300 ticks / 1000 s -> 0.3%.
	if snap.Processes[0].PID != 123 {
		t.Fatalf("first pid = %d, want 123", snap.Processes[0].PID)
	}
	p := snap.Processes[0]
	if p.Name != "my (proc)" || p.User != "steve" || p.UID != 1000 || p.State != "S" || p.Nice != 5 || p.Threads != 4 {
		t.Errorf("process 123 = %+v", p)
	}
	if p.RSSKB != 4096 || p.Command != "sleep 25" || p.CPUPercent != 0.3 || p.MemPercent != 1.0 {
		t.Errorf("process 123 values = %+v", p)
	}
	wantStart := time.Now().Add(-1000*time.Second).Unix() + 123
	if p.Started < wantStart-5 || p.Started > wantStart+5 {
		t.Errorf("Started = %d, want ~%d", p.Started, wantStart)
	}
	if q := snap.Processes[1]; q.PID != 124 || q.User != "root" || q.Command != "[kworker/0:1]" {
		t.Errorf("kernel thread = %+v", q)
	}
}

func TestValidUnitNamesAndActions(t *testing.T) {
	for _, ok := range []string{"ssh.service", "gh0st.service", "gh0st-update-daily.timer", "my-app.socket", "getty@tty1.service", "dev-disk-by\\x2duuid.service"} {
		if !ValidUnitName(ok) {
			t.Errorf("ValidUnitName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "foo", "../ssh.service", "-evil.service", "a b.service", "x.service;rm", "foo.target", strings.Repeat("a", 130) + ".service", "a..service"} {
		if ValidUnitName(bad) {
			t.Errorf("ValidUnitName(%q) = true", bad)
		}
	}
	for _, a := range []string{"start", "stop", "restart", "reload", "enable", "disable"} {
		if !ValidUnitAction(a) {
			t.Errorf("ValidUnitAction(%q) = false", a)
		}
	}
	for _, a := range []string{"mask", "kill", "", "start; reboot"} {
		if ValidUnitAction(a) {
			t.Errorf("ValidUnitAction(%q) = true", a)
		}
	}
}

type unitFakeRunner struct {
	calls []runner.Request
	fn    func(runner.Request) runner.Result
}

func (f *unitFakeRunner) Run(ctx context.Context, req runner.Request) runner.Result {
	f.calls = append(f.calls, req)
	if f.fn != nil {
		return f.fn(req)
	}
	return runner.Result{}
}

func TestCollectUnitsMergesScopesAndFiles(t *testing.T) {
	fr := &unitFakeRunner{}
	fr.fn = func(req runner.Request) runner.Result {
		joined := strings.Join(req.Args, " ")
		user := strings.Contains(joined, "--user")
		if strings.Contains(joined, "list-units") {
			if user {
				return runner.Result{Stdout: []byte("gh0st.service loaded active running Gh0st OS shell\n")}
			}
			return runner.Result{Stdout: []byte("ssh.service loaded active running OpenSSH\nbad.service loaded failed failed Broken\n● ignored.mount loaded active mounted Mount\n")}
		}
		if strings.Contains(joined, "list-unit-files") {
			if user {
				return runner.Result{Stdout: []byte("gh0st.service enabled enabled\n")}
			}
			return runner.Result{Stdout: []byte("ssh.service enabled enabled\nbad.service static\ngh0st-update-daily.timer disabled enabled\n")}
		}
		return runner.Result{ExitCode: 1, Stderr: []byte("unexpected")}
	}
	c := &Collector{Runner: fr, Paths: gh0st.Paths{Systemctl: "/fake/systemctl"}}
	snap := c.CollectUnits(context.Background())
	if !snap.SystemAvailable || !snap.UserAvailable {
		t.Fatalf("availability = %+v", snap)
	}
	if snap.Total != 4 || snap.SystemCount != 3 || snap.UserCount != 1 {
		t.Fatalf("counts = %+v", snap)
	}
	if snap.Running != 2 || snap.Failed != 1 || snap.Enabled != 2 {
		t.Errorf("state counts = %+v", snap)
	}
	// Alphabetical within scope: system first, then user.
	got := []string{}
	for _, u := range snap.Units {
		got = append(got, u.Scope+":"+u.Name+":"+u.Active+":"+u.UnitFileState)
	}
	want := "system:bad.service:failed:static,system:gh0st-update-daily.timer:inactive:disabled,system:ssh.service:active:enabled,user:gh0st.service:active:enabled"
	if strings.Join(got, ",") != want {
		t.Errorf("units = %s\nwant    = %s", strings.Join(got, ","), want)
	}
	// Two commands per scope.
	if len(fr.calls) != 4 {
		t.Errorf("calls = %d, want 4", len(fr.calls))
	}
}

func TestCollectUnitsDegradesWhenUserScopeFails(t *testing.T) {
	fr := &unitFakeRunner{}
	fr.fn = func(req runner.Request) runner.Result {
		joined := strings.Join(req.Args, " ")
		if strings.Contains(joined, "--user") {
			return runner.Result{ExitCode: 1, Stderr: []byte("Failed to connect to bus")}
		}
		if strings.Contains(joined, "list-units") {
			return runner.Result{Stdout: []byte("ssh.service loaded active running OpenSSH\n")}
		}
		if strings.Contains(joined, "list-unit-files") {
			return runner.Result{Stdout: []byte("ssh.service enabled enabled\n")}
		}
		return runner.Result{ExitCode: 1}
	}
	c := &Collector{Runner: fr, Paths: gh0st.Paths{Systemctl: "/fake/systemctl"}}
	snap := c.CollectUnits(context.Background())
	if !snap.SystemAvailable || snap.UserAvailable {
		t.Fatalf("availability = system %v user %v", snap.SystemAvailable, snap.UserAvailable)
	}
	if snap.Total != 1 || snap.Units[0].Name != "ssh.service" {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestParseUnitList(t *testing.T) {
	out := ParseUnitList("ssh.service loaded active running OpenSSH server\nnot-a-unit loaded active running x\nfoo.timer loaded inactive dead timer description\n", "system")
	if len(out) != 2 || out[1].Name != "foo.timer" || out[1].Description != "timer description" {
		t.Fatalf("parsed = %+v", out)
	}
}
