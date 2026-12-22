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
// arbitrary .deb installs, package removals, process signals and system
// service actions (Gh0st-native operations go through gh0st-helper instead):
//
//	sudo -k -S -v -p ""        verify the password with sudo itself (PAM)
//	sudo -k -S -p "" <argv>    run the fixed command with the password on stdin
//	sudo -K                    clear any cached timestamp afterwards
//
// The password is supplied again through stdin for each privileged command so
// the action never depends on a reusable sudo timestamp, and it is never
// stored or passed on a command line.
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

// PasswordStdin returns the password line supplied to `sudo -k -S -p ""`.
// Root deployments run commands directly after unix_chkpwd verification and
// need no stdin. Callers clear the slice after use.
func (s Sudoer) PasswordStdin(password []byte) []byte {
	if IsRoot() || len(password) == 0 {
		return nil
	}
	out := make([]byte, len(password)+1)
	copy(out, password)
	out[len(password)] = '\n'
	return out
}

// RunPrivileged verifies the password, runs the fixed command with the
// password on stdin, clears the buffer and clears the sudo timestamp. Use only
// for short commands; long apt jobs are streamed by the job manager.
func (s Sudoer) RunPrivileged(ctx context.Context, password []byte, argv []string, timeout time.Duration) (runner.Result, error) {
	ok, msg := s.VerifyPassword(ctx, password)
	if !ok {
		return runner.Result{}, errors.New(msg)
	}
	defer s.Clear(context.Background())
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	path, args := s.SudoArgv(argv)
	stdin := s.PasswordStdin(password)
	defer func() {
		for i := range stdin {
			stdin[i] = 0
		}
	}()
	return s.r().Run(ctx, runner.Request{
		Path:    path,
		Args:    args,
		Stdin:   stdin,
		Timeout: timeout,
		Env:     runner.CleanEnv(""),
	}), nil
}

// SudoArgv returns the complete argv for a password-gated sudo command. The
// caller supplies Sudoer.PasswordStdin(password) on stdin. Root deployments
// run the command directly after unix_chkpwd verification; no stdin is used.
func (s Sudoer) SudoArgv(argv []string) (string, []string) {
	if IsRoot() {
		if len(argv) == 0 {
			return "/usr/bin/apt-get", nil
		}
		return argv[0], append([]string(nil), argv[1:]...)
	}
	return s.sudo(), append([]string{"-k", "-S", "-p", ""}, argv...)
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

// aptCommonArgs are shared apt-get options for noninteractive package jobs.
func (s Sudoer) aptCommonArgs() []string {
	return []string{
		"env", "DEBIAN_FRONTEND=noninteractive", "LC_ALL=C", s.aptGet(),
		"-y", "--no-remove",
		"-o", "Dpkg::Options::=--force-confdef",
		"-o", "Dpkg::Options::=--force-confold",
		"-o", "Dpkg::Use-Pty=0",
	}
}

func (s Sudoer) AptInstallNameArgv(name string) []string {
	return append(s.aptCommonArgs(), "install", name)
}

func (s Sudoer) AptUpgradeArgv(name string) []string {
	return append(s.aptCommonArgs(), "install", "--only-upgrade", name)
}

func (s Sudoer) AptUpdateArgv() []string {
	return append(s.aptCommonArgs(), "update")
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
