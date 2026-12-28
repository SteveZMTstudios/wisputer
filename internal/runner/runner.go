// Package runner isolates the main external commands behind one small
// interface with fixed argv and a timeout. Standalone system probes and
// streaming helpers still start processes directly; tests substitute a fake
// Runner where they use this interface.
package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Request describes one command to run.
type Request struct {
	Path    string
	Args    []string
	Stdin   []byte
	Env     []string // nil inherits this process's environment; non-nil replaces it
	Dir     string
	Timeout time.Duration
}

// Result is the captured outcome of a command.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	TimedOut bool
	Err      error
}

// Runner executes commands. The only production implementation is OS.
type Runner interface {
	Run(ctx context.Context, req Request) Result
}

// OS runs commands on the host.
type OS struct{}

// Run executes req, enforcing Timeout when set.
func (OS) Run(ctx context.Context, req Request) Result {
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, req.Path, req.Args...)
	cmd.Dir = req.Dir
	if req.Env != nil {
		cmd.Env = req.Env
	}
	if req.Stdin != nil {
		cmd.Stdin = bytes.NewReader(req.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
	} else {
		res.Err = err
		res.ExitCode = -1
	}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		res.Err = context.DeadlineExceeded
	}
	return res
}

// CleanEnv returns a minimal, explicit environment for privileged helpers.
func CleanEnv(home string) []string {
	env := []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
		"LANG=C",
	}
	if home != "" {
		env = append(env, "HOME="+home)
	}
	return env
}

// Line returns the first non-empty trimmed line of b, clipped for error text.
func Line(b []byte) string {
	for _, s := range strings.Split(string(b), "\n") {
		s = strings.TrimSpace(s)
		if s != "" {
			if len(s) > 240 {
				s = s[:240] + "…"
			}
			return s
		}
	}
	return ""
}

// Sanitize removes control characters and clips text for display in errors.
func Sanitize(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			if b.Len() < max {
				b.WriteByte(' ')
			}
		case r < 0x20 || r == 0x7f:
			continue
		default:
			if b.Len() < max {
				b.WriteRune(r)
			}
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > max && max > 1 {
		out = out[:max-1] + "…"
	}
	return out
}

// DefaultPath looks up name in a fixed system PATH; useful on hosts whose
// process PATH differs from systemd's.
func DefaultPath(name string) string {
	if strings.Contains(name, "/") {
		return name
	}
	for _, dir := range []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"} {
		p := dir + "/" + name
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return name
}
