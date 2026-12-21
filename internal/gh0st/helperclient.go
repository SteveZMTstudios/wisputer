package gh0st

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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

// ShellTask is one running/background app as known by the gh0st shell.
type ShellTask struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// ShellCtlResponse is the shell's reply to one control command.
type ShellCtlResponse struct {
	OK     bool        `json:"ok"`
	Error  string      `json:"error,omitempty"`
	Screen string      `json:"screen,omitempty"`
	Front  string      `json:"front,omitempty"`
	Tasks  []ShellTask `json:"tasks,omitempty"`
}

// ShellCtl talks to the optional gh0st-shell control socket (M6 patch). When
// the socket is absent every call reports unavailable and callers degrade to
// read-only running state from cgroups.
type ShellCtl struct {
	Path    string
	Timeout time.Duration
	// Dial is injectable for tests; nil uses net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// NewShellCtl returns a client for path (default: the documented runtime path).
func NewShellCtl(path string) *ShellCtl {
	if path == "" {
		path = ShellCtlSocket()
	}
	return &ShellCtl{Path: path, Timeout: 2 * time.Second}
}

func (c *ShellCtl) dial(ctx context.Context) (net.Conn, error) {
	d := &net.Dialer{Timeout: c.timeout()}
	if c.Dial != nil {
		return c.Dial(ctx, "unix", c.Path)
	}
	return d.DialContext(ctx, "unix", c.Path)
}

func (c *ShellCtl) timeout() time.Duration {
	if c.Timeout <= 0 {
		return 2 * time.Second
	}
	return c.Timeout
}

// Send performs one request/response exchange over the control socket.
func (c *ShellCtl) Send(ctx context.Context, cmd, app string) (ShellCtlResponse, error) {
	req := map[string]string{"cmd": cmd}
	if app != "" {
		req["app"] = app
	}
	if cmd == "open" || cmd == "stop" {
		if !ValidStem(app) {
			return ShellCtlResponse{}, fmt.Errorf("invalid app stem %q", app)
		}
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return ShellCtlResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	conn, err := c.dial(ctx)
	if err != nil {
		return ShellCtlResponse{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(c.timeout()))
	if _, err := conn.Write(append(payload, '\n')); err != nil {
		return ShellCtlResponse{}, err
	}
	buf := make([]byte, 0, 1024)
	tmp := make([]byte, 512)
	for len(buf) < 4096 {
		n, err := conn.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if idx := indexByte(buf, '\n'); idx >= 0 {
				buf = buf[:idx]
				break
			}
		}
		if err != nil {
			if len(buf) == 0 {
				return ShellCtlResponse{}, err
			}
			break
		}
	}
	var resp ShellCtlResponse
	if err := json.Unmarshal(buf, &resp); err != nil {
		return ShellCtlResponse{}, fmt.Errorf("bad shell ctl reply: %w", err)
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "shell refused the request"
		}
		return resp, errors.New(runner.Sanitize(msg, 160))
	}
	return resp, nil
}

// Status asks the shell for its current screen/front/tasks.
func (c *ShellCtl) Status(ctx context.Context) (ShellCtlResponse, error) {
	return c.Send(ctx, "status", "")
}

// Open launches or focuses app.
func (c *ShellCtl) Open(ctx context.Context, app string) (ShellCtlResponse, error) {
	return c.Send(ctx, "open", app)
}

// Stop closes app (SIGTERM then SIGKILL after grace, as the switcher does).
func (c *ShellCtl) Stop(ctx context.Context, app string) (ShellCtlResponse, error) {
	return c.Send(ctx, "stop", app)
}

// Home asks the shell to park the front app and return home.
func (c *ShellCtl) Home(ctx context.Context) (ShellCtlResponse, error) {
	return c.Send(ctx, "home", "")
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}
