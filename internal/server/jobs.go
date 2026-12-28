package server

import (
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Job is one background administrative task (apt install/remove). apt/dpkg
// runs as a child process of the daemon; the systemd unit uses KillMode=process
// so restarting the panel does not kill dpkg mid-transaction.
type Job struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Title    string     `json:"title"`
	State    string     `json:"state"` // running, done, failed
	ExitCode int        `json:"exit_code"`
	Error    string     `json:"error,omitempty"`
	Lines    []string   `json:"lines"`
	Started  time.Time  `json:"started"`
	Ended    *time.Time `json:"ended,omitempty"`
	logBytes int64
}

// JobManager owns running/retained jobs. Only one package transaction runs at
// a time, guarded by pkgMu.
type JobManager struct {
	mu     sync.Mutex
	jobs   map[string]*Job
	order  []string
	dir    string
	home   string
	pkgMu  sync.Mutex
	log    *slog.Logger
	closed bool
	wg     sync.WaitGroup
}

func NewJobManager(dir, home string, log *slog.Logger) *JobManager {
	if home == "" {
		home = "/home/steve"
	}
	return &JobManager{jobs: map[string]*Job{}, dir: dir, home: home, log: log}
}

// ErrBusy is returned when another package transaction is already running.
var ErrBusy = errors.New("another package operation is running")

// StartPackageJob runs argv (already including sudo ...) as a package
// transaction. stdin, when non-empty, is copied into a pipe before the call
// returns so the caller can clear its password buffer immediately. Only one
// job may run at a time. onDone is called after the process exits, before the
// lock is released (used to clear sudo and discard uploads).
func (m *JobManager) StartPackageJob(kind, title, dir string, argv []string, stdin []byte, onDone func()) (*Job, error) {
	// Only one privileged package transaction may run; reject immediately so
	// the documented "another package operation is already running" error is
	// reachable instead of blocking the HTTP request for minutes.
	if !m.pkgMu.TryLock() {
		return nil, ErrBusy
	}
	// Lock is released by the goroutine when the process ends.
	var stdinR *os.File
	if len(stdin) > 0 {
		pr, pw, err := os.Pipe()
		if err != nil {
			m.pkgMu.Unlock()
			return nil, err
		}
		if _, err := pw.Write(stdin); err != nil {
			pw.Close()
			pr.Close()
			m.pkgMu.Unlock()
			return nil, err
		}
		pw.Close()
		stdinR = pr
	}
	id := newID(8)
	now := time.Now()
	j := &Job{ID: id, Kind: kind, Title: title, State: "running", Lines: []string{}, Started: now}
	m.mu.Lock()
	m.jobs[id] = j
	m.order = append(m.order, id)
	m.pruneLocked()
	snap := j.snapshot()
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer m.pkgMu.Unlock()
		if onDone != nil {
			defer onDone()
		}
		code, err := m.runJob(j, dir, argv, stdinR)
		m.mu.Lock()
		end := time.Now()
		j.Ended = &end
		j.ExitCode = code
		if err != nil {
			j.State = "failed"
			if j.Error == "" {
				j.Error = err.Error()
			}
		} else {
			j.State = "done"
		}
		m.mu.Unlock()
	}()
	return snap, nil
}

func (m *JobManager) runJob(j *Job, dir string, argv []string, stdinR *os.File) (int, error) {
	var cmd *exec.Cmd
	if len(argv) == 0 {
		return -1, errors.New("empty command")
	}
	cmd = exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C", "HOME=" + m.home}
	if stdinR != nil {
		defer stdinR.Close()
		cmd.Stdin = stdinR
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return -1, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		m.appendLine(j, "命令启动失败："+err.Error())
		return -1, err
	}
	pw.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		var partial string
		for {
			n, err := pr.Read(buf)
			if n > 0 {
				partial += string(buf[:n])
				for {
					i := strings.IndexAny(partial, "\r\n")
					if i < 0 {
						break
					}
					line := partial[:i]
					partial = partial[i+1:]
					if line != "" {
						m.appendLine(j, line)
					}
				}
				if len(partial) > 4096 {
					m.appendLine(j, partial)
					partial = ""
				}
			}
			if err != nil {
				if partial != "" {
					m.appendLine(j, partial)
				}
				break
			}
		}
		pr.Close()
	}()
	err = cmd.Wait()
	<-done
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
			if code == 0 {
				code = 1
			}
		} else {
			code = -1
		}
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			code = 128 + int(ws.Signal())
		}
	}
	if err != nil {
		return code, jobError(code, j.Lines)
	}
	if code != 0 {
		return code, jobError(code, j.Lines)
	}
	return 0, nil
}

func jobError(code int, lines []string) error {
	msg := ""
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "E:") || strings.HasPrefix(l, "dpkg: error") || strings.Contains(l, "Unable to") ||
			strings.Contains(l, "unmet dependencies") || strings.Contains(l, "Errors were encountered") {
			msg = l
			break
		}
	}
	if msg == "" {
		msg = "命令失败，退出码 " + itoa(code) + "。查看输出日志。"
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return errors.New(msg)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func (m *JobManager) appendLine(j *Job, line string) {
	line = strings.TrimRight(line, "\r")
	if len(line) > 500 {
		line = line[:500] + "…"
	}
	// Strip control characters.
	var b strings.Builder
	for _, r := range line {
		if r == '\t' || r >= 0x20 {
			b.WriteRune(r)
		}
	}
	line = b.String()
	m.mu.Lock()
	defer m.mu.Unlock()
	j.Lines = append(j.Lines, line)
	if len(j.Lines) > 300 {
		j.Lines = j.Lines[len(j.Lines)-300:]
	}
	// Append to the on-disk log, keeping it bounded and rewriting the tail
	// once it exceeds the cap.
	if m.dir != "" {
		logPath := filepath.Join(m.dir, j.ID+".log")
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			n, _ := f.WriteString(line + "\n")
			f.Close()
			j.logBytes += int64(n)
			if j.logBytes > maxJobLogBytes {
				m.rewriteJobLogLocked(j, logPath)
			}
		}
	}
}

const maxJobLogBytes = 192 << 10

func (m *JobManager) rewriteJobLogLocked(j *Job, logPath string) {
	lines := j.Lines
	if len(lines) > 300 {
		lines = lines[len(lines)-300:]
	}
	for {
		var b strings.Builder
		for _, l := range lines {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		if b.Len() <= maxJobLogBytes || len(lines) <= 1 {
			if err := os.WriteFile(logPath, []byte(b.String()), 0o600); err == nil {
				j.logBytes = int64(b.Len())
			}
			return
		}
		lines = lines[len(lines)/2:]
	}
}

func (j *Job) snapshot() *Job {
	cp := *j
	cp.Lines = append([]string(nil), j.Lines...)
	return &cp
}

// Get returns a copy of the job.
func (m *JobManager) Get(id string) (*Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, false
	}
	return j.snapshot(), true
}

// Running returns the newest in-memory package job still running, if any.
func (m *JobManager) Running() *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.order) - 1; i >= 0; i-- {
		if j, ok := m.jobs[m.order[i]]; ok && j.State == "running" {
			return j.snapshot()
		}
	}
	return nil
}

// Recent returns up to n newest jobs first.
func (m *JobManager) Recent(n int) []*Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Job, 0, n)
	for i := len(m.order) - 1; i >= 0 && len(out) < n; i-- {
		if j, ok := m.jobs[m.order[i]]; ok {
			out = append(out, j.snapshot())
		}
	}
	return out
}

// pruneLocked keeps the in-memory table bounded (newest 30 jobs) and removes
// the log files of evicted finished jobs.
func (m *JobManager) pruneLocked() {
	const keep = 30
	if len(m.order) <= keep {
		return
	}
	drop := m.order[:len(m.order)-keep]
	for _, id := range drop {
		if j, ok := m.jobs[id]; ok && j.State != "running" {
			delete(m.jobs, id)
			if m.dir != "" {
				_ = os.Remove(filepath.Join(m.dir, id+".log"))
			}
		}
	}
	m.order = append([]string(nil), m.order[len(m.order)-keep:]...)
}

// readJobLogTail reads at most the last maxBytes of a retained job log and
// returns its final maxLines lines.
func readJobLogTail(path string, maxLines int, maxBytes int64) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := int64(0)
	if st.Size() > maxBytes {
		off = st.Size() - maxBytes
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && len(buf) == 0 {
		return nil
	}
	raw := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if maxLines > 0 && len(raw) > maxLines {
		raw = raw[len(raw)-maxLines:]
	}
	return raw
}

// Close waits for running jobs to finish on shutdown. Because apt children
// are deliberately tied to the unit's process lifetime, systemd stop sends
// SIGTERM only to the main process (KillMode=process); this wait only helps
// graceful in-process shutdown paths (tests).
func (m *JobManager) Close() {
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// sortedIDs is a small helper for deterministic tests.
func (m *JobManager) sortedIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.jobs))
	for id := range m.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
