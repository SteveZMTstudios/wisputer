package gh0st

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"wisputer/internal/runner"
)

// Sudoer centralises the password-gated sudo discipline used only for
// arbitrary .deb installs and package removals (Gh0st-native operations go
// through gh0st-helper instead):
//
//	sudo -k -S -v -p ""   verify the password with sudo itself (PAM)
//	sudo -n <argv>        run the fixed command without another prompt
//	sudo -K               always clear the cached timestamp afterwards
//
// No password is ever stored or passed on a command line.
type Sudoer struct {
	Runner  runner.Runner
	P       Paths
	Timeout time.Duration
	// DeviceUser is the account whose password gates sudo actions (default
	// "steve"). In root deployment the password is checked with unix_chkpwd.
	User string
}

func (s Sudoer) deviceUser() string {
	if s.User != "" {
		return s.User
	}
	return "steve"
}

func (s Sudoer) r() runner.Runner {
	if s.Runner != nil {
		return s.Runner
	}
	return runner.OS{}
}

func (s Sudoer) sudo() string {
	if s.P.Sudo != "" {
		return s.P.Sudo
	}
	return "/usr/bin/sudo"
}

// VerifyPassword checks password through `sudo -k -S -v`. It returns ok and a
// short failure description. The temporary buffer is cleared before return.
func (s Sudoer) VerifyPassword(ctx context.Context, password []byte) (bool, string) {
	if len(password) == 0 {
		return false, "device password required"
	}
	if IsRoot() {
		// Root deployment has no sudo to ask; check the device user's password
		// directly with unix_chkpwd (the same check gh0st-helper uses).
		ok, err := VerifyDevicePassword(ctx, s.r(), s.P.Chkpwd, s.deviceUser(), password)
		if err != nil {
			return false, err.Error()
		}
		if !ok {
			return false, "wrong device password"
		}
		return true, ""
	}
	stdin := make([]byte, len(password)+1)
	copy(stdin, password)
	stdin[len(password)] = '\n'
	defer func() {
		for i := range stdin {
			stdin[i] = 0
		}
	}()
	res := s.r().Run(ctx, runner.Request{
		Path:    s.sudo(),
		Args:    []string{"-k", "-S", "-v", "-p", ""},
		Stdin:   stdin,
		Timeout: 10 * time.Second,
	})
	if res.TimedOut {
		return false, "sudo timed out"
	}
	if res.ExitCode != 0 {
		msg := runner.Line(res.Stderr)
		if msg == "" {
			msg = "wrong device password"
		}
		// sudo's own diagnostics can mention the user's host; keep it short.
		return false, runner.Sanitize(msg, 160)
	}
	return true, ""
}

// Clear removes any cached sudo timestamp for this user. Best effort. In root
// deployment there is no sudo timestamp to clear.
func (s Sudoer) Clear(ctx context.Context) {
	if IsRoot() {
		return
	}
	_ = s.r().Run(ctx, runner.Request{Path: s.sudo(), Args: []string{"-K"}, Timeout: 5 * time.Second})
}

// RunPrivileged verifies the password, runs sudo -n <argv> and always clears
// the timestamp. Use only for short, fixed commands; long apt jobs are
// streamed by the job manager with the same Verify/Clear bracket.
func (s Sudoer) RunPrivileged(ctx context.Context, password []byte, argv []string, timeout time.Duration) (runner.Result, error) {
	ok, msg := s.VerifyPassword(ctx, password)
	if !ok {
		return runner.Result{}, errors.New(msg)
	}
	defer s.Clear(context.Background())
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	args := append([]string{"-n"}, argv...)
	return s.r().Run(ctx, runner.Request{
		Path:    s.sudo(),
		Args:    args,
		Timeout: timeout,
		Env:     runner.CleanEnv(""),
	}), nil
}

// SudoArgv returns the complete argv for `sudo -n <argv>` (first element is
// the sudo path). Exposed so the streaming job runner uses one definition.
func (s Sudoer) SudoArgv(argv []string) (string, []string) {
	if IsRoot() {
		// Root deployment runs apt-get directly; the password was verified by
		// VerifyPassword (unix_chkpwd) immediately before the job starts.
		if len(argv) == 0 {
			return "/usr/bin/apt-get", nil
		}
		return argv[0], append([]string(nil), argv[1:]...)
	}
	return s.sudo(), append([]string{"-n"}, argv...)
}

func (s Sudoer) aptGet() string {
	if s.P.AptGet != "" {
		return s.P.AptGet
	}
	return "/usr/bin/apt-get"
}

// AptInstallArgv builds the argv passed to sudo -n for installing a local deb
// file: dependencies come from existing sources, removals are forbidden.
func (s Sudoer) AptInstallArgv(debPath string) []string {
	return []string{
		"env", "DEBIAN_FRONTEND=noninteractive", "LC_ALL=C", s.aptGet(),
		"-y", "--no-remove",
		"-o", "Dpkg::Options::=--force-confdef",
		"-o", "Dpkg::Options::=--force-confold",
		"-o", "Dpkg::Use-Pty=0",
		"install", debPath,
	}
}

// AptRemoveArgv builds the argv passed to sudo -n for removing one package.
func (s Sudoer) AptRemoveArgv(name string) []string {
	return []string{
		"env", "DEBIAN_FRONTEND=noninteractive", "LC_ALL=C", s.aptGet(),
		"-y", "--no-remove",
		"-o", "Dpkg::Options::=--force-confdef",
		"-o", "Dpkg::Options::=--force-confold",
		"-o", "Dpkg::Use-Pty=0",
		"remove", name,
	}
}

// SimulateInstall runs `apt-get -s install --no-remove <deb>` unprivileged and
// parses the reported plan. apt writes both the plan and warnings to stdout.
func (s Sudoer) SimulateInstall(ctx context.Context, debPath string) (AptPlan, error) {
	res := s.r().Run(ctx, runner.Request{
		Path: s.aptGet(),
		Args: []string{
			"-s", "-q", "-o", "Debug::NoLocking=true", "-o", "APT::Get::Show-User-Simulation-Note=false",
			"install", "--no-remove", debPath,
		},
		Env:     runner.CleanEnv(""),
		Timeout: 60 * time.Second,
	})
	out := string(res.Stdout) + "\n" + string(res.Stderr)
	if res.TimedOut {
		return AptPlan{}, errors.New("apt-get simulation timed out")
	}
	if res.ExitCode != 0 {
		msg := AptErrorText([]byte(out))
		if msg == "" {
			msg = runner.Sanitize(out, 300)
		}
		return AptPlan{}, fmt.Errorf("apt simulation failed: %s", msg)
	}
	return ParseAptSim(string(res.Stdout)), nil
}

// SimulateRemove runs `apt-get -s remove <name>` unprivileged.
func (s Sudoer) SimulateRemove(ctx context.Context, name string) (AptPlan, error) {
	res := s.r().Run(ctx, runner.Request{
		Path: s.aptGet(),
		Args: []string{
			"-s", "-q", "-o", "Debug::NoLocking=true", "-o", "APT::Get::Show-User-Simulation-Note=false",
			"remove", name,
		},
		Env:     runner.CleanEnv(""),
		Timeout: 60 * time.Second,
	})
	out := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr))
	if res.TimedOut {
		return AptPlan{}, errors.New("apt-get simulation timed out")
	}
	if res.ExitCode != 0 {
		msg := AptErrorText([]byte(out))
		if msg == "" {
			msg = runner.Sanitize(out, 300)
		}
		return AptPlan{}, fmt.Errorf("apt simulation failed: %s", msg)
	}
	return ParseAptSim(string(res.Stdout)), nil
}

// InspectDeb asks dpkg-deb for the control fields and returns parsed values.
// It never runs maintainer scripts; dpkg-deb only unpacks the control member.
func (s Sudoer) InspectDeb(ctx context.Context, p Paths, debPath string) (DebControl, error) {
	dd := p.DpkgDeb
	if dd == "" {
		dd = "/usr/bin/dpkg-deb"
	}
	args := append([]string{"-f", debPath}, debControlFields...)
	res := s.r().Run(ctx, runner.Request{Path: dd, Args: args, Env: runner.CleanEnv(""), Timeout: 15 * time.Second})
	if res.TimedOut {
		return DebControl{}, errors.New("dpkg-deb timed out")
	}
	if res.ExitCode != 0 {
		return DebControl{}, fmt.Errorf("not a valid .deb package: %s", runner.Sanitize(string(res.Stderr), 160))
	}
	return ParseDebControl(string(res.Stdout)), nil
}
