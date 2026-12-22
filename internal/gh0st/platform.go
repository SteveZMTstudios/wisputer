package gh0st

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// IsGh0stOS reports whether the daemon is running on Gh0st OS. Gh0st ships
// the gh0st-helper executable and /usr/share/gh0st/applications; the stock
// M5Stack Cardputer Zero system (APPLaunch) has neither, so Gh0st-only
// controls (isolation, root access, permissions, background, Store engine,
// system updates, shell control) are hidden or refused there.
func (p Paths) IsGh0stOS() bool {
	if p.AppsOurs != "" {
		if fi, err := os.Stat(p.AppsOurs); err == nil && fi.IsDir() {
			return true
		}
	}
	if p.Helper != "" {
		if fi, err := os.Stat(p.Helper); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

// UserJournalUnit returns the systemd user unit of the appliance launcher for
// logs: gh0st.service on Gh0st OS or APPLaunch.service on the stock system.
func (p Paths) UserJournalUnit() string {
	if p.IsGh0stOS() {
		return "gh0st.service"
	}
	return "APPLaunch.service"
}

// FindStoreApp maps a Store catalog entry to the scanned launcher app and
// its runtime state. The catalog's desktop field is often empty; Store
// packages install their launcher entry as <package>.desktop, so the package
// name is the fallback identifier.
func FindStoreApp(snap Snapshot, pkg, desktop string) (App, AppState, bool) {
	var candidates []string
	if d := strings.TrimSpace(desktop); d != "" {
		candidates = append(candidates, d)
	}
	if p := strings.TrimSpace(pkg); p != "" {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		stem := strings.TrimSuffix(filepath.Base(c), ".desktop")
		if a, ok := FindStem(snap.Apps, stem); ok {
			return a, snap.States[a.Stem], true
		}
	}
	return App{}, AppState{}, false
}

// ResolveDeviceUser returns name when that account exists, otherwise the
// account running the daemon. This keeps the default "steve" on Gh0st OS while
// allowing the package to run on a normal Ubuntu or Debian server.
func ResolveDeviceUser(name string) string {
	if name != "" {
		if _, err := user.Lookup(name); err == nil {
			return name
		}
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if name == "" {
		return "root"
	}
	return name
}
