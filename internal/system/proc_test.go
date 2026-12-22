package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
