package gh0st

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/runner"
)

// Helper exit codes documented by gh0st-helper.
const (
	HelperOK        = 0
	HelperFailed    = 1
	HelperUsage     = 2
	HelperNeedPass  = 10
	HelperWrongPass = 11
	HelperLocked    = 12
	HelperSetupOnly = 13
)

// Helper runs /usr/libexec/gh0st-helper through pkexec. The helper itself
// verifies the password (unix_chkpwd), enforces its 3-try exponential backoff
// and grants a 5 minute grace keyed to this daemon's pid. wisputer never runs
// the helper as root directly: auth::check_inner in the helper would skip the
// password when euid==0 and PKEXEC_UID is unset.
type Helper struct {
	Runner  runner.Runner
	P       Paths
	Timeout time.Duration
	// DeviceUser is the unprivileged device account (default "steve"). Used
	// only in root deployment to build PKEXEC_UID.
	User string
}

// DeviceUser returns the configured device account or "steve".
func (h Helper) DeviceUser() string {
	if h.User != "" {
		return h.User
	}
	return "steve"
}

// HelperResult is one helper invocation outcome.
type HelperResult struct {
	Code        int
	Stdout      string
	Stderr      string
	TimedOut    bool
	LockSeconds int
	ExecErr     string
}

// OK reports a successful helper run.
func (r HelperResult) OK() bool { return r.Code == HelperOK && r.ExecErr == "" && !r.TimedOut }

// Reauth reports that the helper wants the device password (or grace expired).
func (r HelperResult) Reauth() bool { return r.Code == HelperNeedPass }

var lockedRe = regexp.MustCompile(`locked\s+(\d+)`)

// Run invokes the helper with verb and arguments. password may be nil/empty:
// inside the helper's grace period an empty line succeeds without a password;
// outside it the helper returns 10 (password required). The password is only
// ever written to the child's stdin and the temporary buffer is cleared.
func (h Helper) Run(ctx context.Context, verb []string, password []byte) HelperResult {
	r := h.Runner
	if r == nil {
		r = runner.OS{}
	}
	pkexec := h.P.Pkexec
	if pkexec == "" {
		pkexec = "/usr/bin/pkexec"
	}
	helper := h.P.Helper
	if helper == "" {
		helper = "/usr/libexec/gh0st-helper"
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	req := runner.Request{
		Timeout: timeout,
	}
	if IsRoot() {
		// Optional root deployment: run the helper directly but keep the
		// helper's own password + grace check active by naming the device user
		// in PKEXEC_UID (without it auth::check_inner would skip passwords for
		// euid 0).
		req.Path = helper
		req.Args = append([]string(nil), verb...)
		deviceUID, err := DeviceUID(h.DeviceUser())
		if err != nil {
			return HelperResult{Code: HelperFailed, ExecErr: err.Error()}
		}
		req.Env = append(runner.CleanEnv(h.P.Home), "PKEXEC_UID="+strconv.Itoa(deviceUID))
	} else {
		req.Path = pkexec
		req.Args = append([]string{helper}, verb...)
		req.Env = runner.CleanEnv(h.P.Home)
	}
	var stdin []byte
	if len(password) > 0 {
		stdin = make([]byte, len(password)+1)
		copy(stdin, password)
		stdin[len(password)] = '\n'
		req.Stdin = stdin
	}
	res := r.Run(ctx, req)
	for i := range stdin {
		stdin[i] = 0
	}
	out := HelperResult{
		Code:     res.ExitCode,
		Stdout:   strings.TrimSpace(string(res.Stdout)),
		Stderr:   strings.TrimSpace(string(res.Stderr)),
		TimedOut: res.TimedOut,
	}
	if res.Err != nil && res.ExitCode < 0 {
		out.ExecErr = res.Err.Error()
	}
	if out.Code == HelperLocked {
		if m := lockedRe.FindStringSubmatch(out.Stderr); m != nil {
			out.LockSeconds, _ = strconv.Atoi(m[1])
		}
	}
	return out
}

// Message returns a short, safe description of a failed helper run. It never
// includes the password (the helper does not print it).
func (r HelperResult) Message() string {
	switch {
	case r.TimedOut:
		return "gh0st-helper timed out"
	case r.Reauth():
		return "device password required"
	case r.Code == HelperWrongPass:
		return "wrong device password"
	case r.Code == HelperLocked:
		if r.LockSeconds > 0 {
			return fmt.Sprintf("too many attempts; locked for %d s", r.LockSeconds)
		}
		return "too many attempts; temporarily locked"
	case r.ExecErr != "":
		return "cannot run pkexec: " + r.ExecErr
	default:
		msg := r.Stderr
		if msg == "" {
			msg = fmt.Sprintf("gh0st-helper failed (exit %d)", r.Code)
		}
		return runner.Sanitize(msg, 240)
	}
}
