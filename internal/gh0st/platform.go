package gh0st

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// PlatformKind identifies which host integration wisputer is running on.
type PlatformKind string

const (
	PlatformLinux PlatformKind = "linux"
	PlatformStock PlatformKind = "stock-cardputer-zero"
	PlatformGh0st PlatformKind = "gh0st-os"
)

// IsGh0stOS reports whether the daemon is running on Gh0st OS. Gh0st ships
// the gh0st-helper executable and /usr/share/gh0st/applications; the stock
// M5Stack Cardputer Zero system (APPLaunch) has neither, so Gh0st-only
// controls (isolation, root access, permissions, background, Store engine,
// system updates) are hidden or refused there.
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

// HasStockLauncher reports whether the stock APPLaunch binary is present.
// The desktop directory alone is not evidence: this package installs the
// desktop entry on every architecture, while only the stock firmware ships
// the launcher binary.
func (p Paths) HasStockLauncher() bool {
	if p.StockLauncher == "" {
		return false
	}
	fi, err := os.Stat(p.StockLauncher)
	return err == nil && !fi.IsDir()
}

// IsStockCardputerZero reports whether the stock APPLaunch system is present
// and Gh0st OS is not.
func (p Paths) IsStockCardputerZero() bool {
	return !p.IsGh0stOS() && p.HasStockLauncher()
}

// Platform resolves the host integration from the paths detected once.
func (p Paths) Platform() PlatformKind {
	if p.IsGh0stOS() {
		return PlatformGh0st
	}
	if p.HasStockLauncher() {
		return PlatformStock
	}
	return PlatformLinux
}

// UserJournalUnit returns the systemd user unit that represents the launcher
// on Gh0st OS or stock Cardputer Zero. Generic Linux has no launcher unit.
func (p Paths) UserJournalUnit() string {
	switch p.Platform() {
	case PlatformGh0st:
		return "gh0st.service"
	case PlatformStock:
		return "APPLaunch.service"
	default:
		return "wisputer.service"
	}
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

// ResolveDeviceUser returns the configured unprivileged account. An explicit
// non-default account must exist and must not be root. The historical default
// "steve" may fall back to the current non-root user or UID 1000 when a config
// file was not created by the package, but it never falls back to root.
func ResolveDeviceUser(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name != "" {
		u, err := user.Lookup(name)
		if err == nil {
			if u.Uid == "0" {
				return "", fmt.Errorf("device user %q is root; an unprivileged account is required", name)
			}
			return u.Username, nil
		}
		if name != "steve" {
			return "", fmt.Errorf("configured device user %q does not exist", name)
		}
	}
	if u, err := user.Current(); err == nil && u.Uid != "0" {
		return u.Username, nil
	}
	if u, err := user.LookupId("1000"); err == nil && u.Uid != "0" {
		return u.Username, nil
	}
	return "", fmt.Errorf("no unprivileged device user found; set auth.device_user")
}
