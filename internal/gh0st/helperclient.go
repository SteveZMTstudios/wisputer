package gh0st

import (
	"context"
	"errors"
	"time"

	"wisputer/internal/runner"
)

// VerifyDevicePassword checks the device user's password exactly like the
// Gh0st helper and lock screen: /usr/sbin/unix_chkpwd <user> nonull with
// "password\0" on stdin in a clean environment. It does NOT touch the helper's
// own failure counter, so anonymous web login attempts cannot lock the device
// Settings out.
func VerifyDevicePassword(ctx context.Context, r runner.Runner, chkpwd, user string, password []byte) (bool, error) {
	if r == nil {
		r = runner.OS{}
	}
	if chkpwd == "" {
		chkpwd = "/usr/sbin/unix_chkpwd"
	}
	if user == "" {
		return false, errors.New("empty device user")
	}
	if len(password) == 0 || len(password) > 512 {
		return false, nil
	}
	stdin := make([]byte, len(password)+1)
	copy(stdin, password)
	// unix_chkpwd takes the password NUL-terminated on stdin (see
	// gh0st_core::password::chkpwd_input).
	res := r.Run(ctx, runner.Request{
		Path:    chkpwd,
		Args:    []string{user, "nonull"},
		Stdin:   stdin,
		Env:     runner.CleanEnv(""),
		Timeout: 5 * time.Second,
	})
	for i := range stdin {
		stdin[i] = 0
	}
	if res.ExitCode < 0 {
		if res.Err != nil {
			return false, res.Err
		}
		return false, errors.New("unix_chkpwd failed to start")
	}
	return res.ExitCode == 0, nil
}
