// Package gh0st contains the Gh0st OS integration: paths, desktop entries,
// settings/config/pins files, read-only Store/update/dpkg state and journal
// parsing. Commands use fixed argv; nothing here raises privileges.
package gh0st

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"

	"wisputer/internal/config"
)

// Paths lists every file wisputer touches. Zero values are replaced by
// DefaultPaths. All writable paths live under the user's home directory.
type Paths struct {
	Home string

	// Launcher app directories (read).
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

	// Store, update and dpkg state (read-only).
	StoreDir    string // /var/lib/gh0st/store
	StoreRunDir string // /run/gh0st-store
	UpdateDir   string // /var/lib/gh0st/update
	UpdateRun   string // /run/gh0st-update
	DpkgStatus  string // /var/lib/dpkg/status
	DpkgInfo    string // /var/lib/dpkg/info

	// Cgroup of the Gh0st shell; running apps live in app-<stem> below it.
	CgroupRoot string

	// Read-only executables.
	Gh0stBin   string // /usr/bin/gh0st
	Journalctl string // /usr/bin/journalctl

	// wisputer's own runtime files under the user's home/runtime dir.
	RuntimeDir string // $XDG_RUNTIME_DIR/wisputer (socket ctl.sock lives here)
	StateDir   string // ~/.local/state/wisputer
	ConfigFile string // ~/.config/wisputer/config.json
}

const cgroupSuffix = "user.slice/user-1000.slice/user@1000.service/app.slice/gh0st.service"

// DefaultPaths builds the deployment paths. HOME, XDG_RUNTIME_DIR and
// WISPUTER_* variables override roots for tests and local development.
func DefaultPaths() Paths {
	home := userHome()
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	uidRuntime := os.Getenv("XDG_RUNTIME_DIR")
	if uidRuntime == "" {
		if uid := os.Getuid(); uid >= 0 {
			uidRuntime = fmt.Sprintf("/run/user/%d", uid)
		} else {
			uidRuntime = filepath.Join(os.TempDir(), "wisputer-runtime")
		}
	}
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

		StoreDir:    "/var/lib/gh0st/store",
		StoreRunDir: "/run/gh0st-store",
		UpdateDir:   "/var/lib/gh0st/update",
		UpdateRun:   "/run/gh0st-update",

		DpkgStatus: "/var/lib/dpkg/status",
		DpkgInfo:   "/var/lib/dpkg/info",

		CgroupRoot: "/sys/fs/cgroup/" + cgroupSuffix,

		Gh0stBin:   "/usr/bin/gh0st",
		Journalctl: "/usr/bin/journalctl",

		RuntimeDir: filepath.Join(uidRuntime, "wisputer"),
		StateDir:   config.DefaultStateDir(),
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
	override(&p.StoreDir, "WISPUTER_STORE_DIR")
	override(&p.StoreRunDir, "WISPUTER_STORE_RUN")
	override(&p.UpdateDir, "WISPUTER_UPDATE_DIR")
	override(&p.DpkgStatus, "WISPUTER_DPKG_STATUS")
	override(&p.DpkgInfo, "WISPUTER_DPKG_INFO")
	override(&p.CgroupRoot, "WISPUTER_CGROUP_ROOT")
	override(&p.RuntimeDir, "WISPUTER_RUNTIME_DIR")
	override(&p.StateDir, "WISPUTER_STATE_DIR")
	override(&p.ConfigFile, "WISPUTER_CONFIG")
	return p
}

// SocketPath is the daemon's local control socket used by the TUI.
func (p Paths) SocketPath() string { return filepath.Join(p.RuntimeDir, "ctl.sock") }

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
