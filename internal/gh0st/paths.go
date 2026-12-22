// Package gh0st contains the Gh0st OS specific integration: paths, desktop
// entries, settings/config/pins files, gh0st-helper and packaged state files.
// It never shells out with a shell string and keeps every filesystem root
// injectable so tests run against temporary directories.
package gh0st

import (
	"os"
	"os/user"
	"path/filepath"
	"strconv"

	"wisputer/internal/config"
)

// Paths lists every file and executable wisputer touches. Zero values are
// replaced by DefaultPaths.
type Paths struct {
	Home string

	// User desktop/app directories (read).
	AppsOurs    string // /usr/share/gh0st/applications
	AppsStock   string // /usr/share/APPLaunch/applications
	IconRoot    string // /usr/share/APPLaunch
	Terminal    string // gh0st-term executable (Terminal=true apps need it)
	TryExecDirs []string

	// User configuration (read/write).
	Settings   string // ~/.config/gh0st/settings.json
	Config     string // ~/.config/cardputerzero/config.json
	ConfigLock string // ~/.config/cardputerzero/config.json.lock
	Pins       string // ~/.local/state/gh0st/pinned
	Bridges    string // ~/.config/systemd/user/APPLaunch.service.d

	// Root-owned lists (read only for us).
	Unsandboxed string // /etc/gh0st/unsandboxed
	Nettools    string // /etc/gh0st/nettools
	RootBlocked string // /etc/gh0st/root-blocked
	RootAlways  string // /etc/gh0st/root-always

	// gh0st-store and update engine state.
	StoreDir    string // /var/lib/gh0st/store
	StoreRunDir string // /run/gh0st-store
	UpdateDir   string // /var/lib/gh0st/update
	UpdateRun   string // /run/gh0st-update

	// dpkg / apt read-only state.
	DpkgStatus string // /var/lib/dpkg/status
	DpkgInfo   string // /var/lib/dpkg/info
	PrefsDir   string // /etc/apt/preferences.d
	SourcesDir string // /etc/apt/sources.list.d
	SourcesTxt string // /etc/apt/sources.list

	// Cgroup of the Gh0st shell; running apps live in app-<stem> below it.
	CgroupRoot string

	// Executables.
	Helper     string // /usr/libexec/gh0st-helper
	Pkexec     string // /usr/bin/pkexec
	Sudo       string // /usr/bin/sudo
	Kill       string // /usr/bin/kill
	Chkpwd     string // /usr/sbin/unix_chkpwd
	Gh0stBin   string // /usr/bin/gh0st
	Journalctl string
	Systemctl  string
	DpkgQuery  string
	DpkgDeb    string
	AptGet     string
	Bash       string

	// wisputer's own runtime files under the user's state directory. The
	// Gh0st app sandbox hides /run/user/1000, so the control socket must live
	// in a home path both the daemon and the sandboxed TUI can reach.
	RuntimeDir string // ~/.local/state/wisputer/run (socket ctl.sock lives here)
	StateDir   string // ~/.local/state/wisputer
	ConfigFile string // ~/.config/wisputer/config.json
}

const cgroupSuffix = "user.slice/user-1000.slice/user@1000.service/app.slice/gh0st.service"

// DefaultPaths builds the deployment paths. HOME and WISPUTER_* variables
// override roots for tests and local development (never needed in production).
func DefaultPaths() Paths {
	home := userHome()
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	stateDir := config.DefaultStateDir()
	p := Paths{
		Home:        home,
		AppsOurs:    "/usr/share/gh0st/applications",
		AppsStock:   "/usr/share/APPLaunch/applications",
		IconRoot:    "/usr/share/APPLaunch",
		Terminal:    "/usr/bin/gh0st-term",
		TryExecDirs: []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"},

		Settings:   filepath.Join(home, ".config/gh0st/settings.json"),
		Config:     filepath.Join(home, ".config/cardputerzero/config.json"),
		ConfigLock: filepath.Join(home, ".config/cardputerzero/config.json.lock"),
		Pins:       filepath.Join(home, ".local/state/gh0st/pinned"),
		Bridges:    filepath.Join(home, ".config/systemd/user/APPLaunch.service.d"),

		Unsandboxed: "/etc/gh0st/unsandboxed",
		Nettools:    "/etc/gh0st/nettools",
		RootBlocked: "/etc/gh0st/root-blocked",
		RootAlways:  "/etc/gh0st/root-always",

		StoreDir:    "/var/lib/gh0st/store",
		StoreRunDir: "/run/gh0st-store",
		UpdateDir:   "/var/lib/gh0st/update",
		UpdateRun:   "/run/gh0st-update",

		DpkgStatus: "/var/lib/dpkg/status",
		DpkgInfo:   "/var/lib/dpkg/info",
		PrefsDir:   "/etc/apt/preferences.d",
		SourcesDir: "/etc/apt/sources.list.d",
		SourcesTxt: "/etc/apt/sources.list",

		CgroupRoot: "/sys/fs/cgroup/" + cgroupSuffix,

		Helper:     "/usr/libexec/gh0st-helper",
		Pkexec:     "/usr/bin/pkexec",
		Sudo:       "/usr/bin/sudo",
		Kill:       "/usr/bin/kill",
		Chkpwd:     "/usr/sbin/unix_chkpwd",
		Gh0stBin:   "/usr/bin/gh0st",
		Journalctl: "/usr/bin/journalctl",
		Systemctl:  "/usr/bin/systemctl",
		DpkgQuery:  "/usr/bin/dpkg-query",
		DpkgDeb:    "/usr/bin/dpkg-deb",
		AptGet:     "/usr/bin/apt-get",
		Bash:       "/bin/bash",

		RuntimeDir: filepath.Join(stateDir, "run"),
		StateDir:   stateDir,
		ConfigFile: filepath.Join(home, ".config/wisputer/config.json"),
	}
	override := func(dst *string, env string) {
		if v := os.Getenv(env); v != "" {
			*dst = v
		}
	}
	override(&p.AppsOurs, "WISPUTER_APPS_OURS")
	override(&p.AppsStock, "WISPUTER_APPS_STOCK")
	override(&p.IconRoot, "WISPUTER_ICON_ROOT")
	override(&p.Settings, "WISPUTER_SETTINGS")
	override(&p.Config, "WISPUTER_GH0ST_CONFIG")
	override(&p.Pins, "WISPUTER_PINS")
	override(&p.Unsandboxed, "WISPUTER_UNSANDBOXED")
	override(&p.Nettools, "WISPUTER_NETTOOLS")
	override(&p.StoreDir, "WISPUTER_STORE_DIR")
	override(&p.StoreRunDir, "WISPUTER_STORE_RUN")
	override(&p.UpdateDir, "WISPUTER_UPDATE_DIR")
	override(&p.DpkgStatus, "WISPUTER_DPKG_STATUS")
	override(&p.DpkgInfo, "WISPUTER_DPKG_INFO")
	override(&p.CgroupRoot, "WISPUTER_CGROUP_ROOT")
	override(&p.RuntimeDir, "WISPUTER_RUNTIME_DIR")
	override(&p.StateDir, "WISPUTER_STATE_DIR")
	override(&p.ConfigFile, "WISPUTER_CONFIG")
	override(&p.Helper, "WISPUTER_HELPER")
	override(&p.Pkexec, "WISPUTER_PKEXEC")
	override(&p.Sudo, "WISPUTER_SUDO")
	override(&p.Kill, "WISPUTER_KILL")
	override(&p.Chkpwd, "WISPUTER_CHKPWD")
	return p
}

// SocketPath is the daemon's local control socket used by the TUI.
func (p Paths) SocketPath() string { return filepath.Join(p.RuntimeDir, "ctl.sock") }

// ShellCtlSocket is the optional gh0st-shell control socket (M6 patch).
func ShellCtlSocket() string {
	if v := os.Getenv("WISPUTER_SHELL_CTL"); v != "" {
		return v
	}
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		rt = "/run/user/1000"
	}
	return filepath.Join(rt, "gh0st-shell-ctl.sock")
}

// userHome resolves the home directory from the account database for the
// running uid, so a systemd unit with a root HOME still uses the service
// user's home.
func userHome() string {
	if uid := os.Getuid(); uid >= 0 {
		if u, err := user.LookupId(strconv.Itoa(uid)); err == nil && u.HomeDir != "" {
			return u.HomeDir
		}
	}
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}
