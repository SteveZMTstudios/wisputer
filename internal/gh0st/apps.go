package gh0st

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// App is one launcher entry scanned from the two desktop directories.
type App struct {
	Stem               string       `json:"stem"` // desktop file name without ".desktop"
	File               string       `json:"file"` // desktop file name, e.g. "zero-weather.desktop"
	Dir                string       `json:"-"`    // directory the entry came from
	Ours               bool         `json:"ours"`
	Name               string       `json:"name"`
	Comment            string       `json:"comment"`
	Exec               string       `json:"exec"`
	Entry              DesktopEntry `json:"-"`
	IconRef            string       `json:"icon_ref"`  // raw Icon= value
	IconKind           string       `json:"icon_kind"` // png, symbol, letter
	IconPath           string       `json:"-"`         // absolute path for png icons inside IconRoot
	Permissions        []string     `json:"permissions"`
	MimeTypes          []string     `json:"mime_types"`
	Terminal           bool         `json:"terminal"`
	NoDisplay          bool         `json:"no_display"`
	BackgroundDeclared bool         `json:"background_declared"`
	NoSandboxDeclared  bool         `json:"no_sandbox_declared"` // effective only for ours
	SDK                *int         `json:"sdk,omitempty"`
	ScreenAny          bool         `json:"screen_any"`
}

// Asks reports whether this app declares the given X-Gh0st-Permissions name.
func (a App) Asks(name string) bool { return a.Entry.HasPermission(name) }

// BuiltIn reports whether Gh0st runs this app outside the sandbox by design
// (our own apps with X-Gh0st-Sandbox=false). Built-in apps have no isolation
// switch.
func (a App) BuiltIn() bool { return a.Ours && a.Entry.NoSandbox }

// ScanApps reads both desktop directories. Hidden entries, non-Application
// entries and entries whose TryExec is missing are skipped, following
// gh0st_core::apps. Gh0st OS also skips Terminal entries when gh0st-term is
// missing; the stock APPLaunch draws terminal apps with its built-in PTY. Our
// own directory comes first; duplicate file names keep the first (ours) entry.
func ScanApps(p Paths) ([]App, error) {
	seen := map[string]bool{}
	var ours, stock []App
	read := func(dir string, isOurs bool, dst *[]App) error {
		ents, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", dir, err)
		}
		for _, ent := range ents {
			name := ent.Name()
			if !strings.HasSuffix(name, ".desktop") || !ValidStem(strings.TrimSuffix(name, ".desktop")) {
				continue
			}
			if seen[name] {
				continue
			}
			if ent.IsDir() {
				continue
			}
			path := filepath.Join(dir, name)
			entry, err := ParseDesktopFile(path)
			if err != nil {
				continue
			}
			app, ok := makeApp(name, dir, path, isOurs, entry, p)
			if !ok {
				continue
			}
			seen[name] = true
			*dst = append(*dst, app)
		}
		return nil
	}
	if err := read(p.AppsOurs, true, &ours); err != nil {
		return nil, err
	}
	if err := read(p.AppsStock, false, &stock); err != nil {
		return nil, err
	}
	sort.SliceStable(ours, func(i, j int) bool { return strings.ToLower(ours[i].Name) < strings.ToLower(ours[j].Name) })
	sort.SliceStable(stock, func(i, j int) bool { return strings.ToLower(stock[i].Name) < strings.ToLower(stock[j].Name) })
	return append(ours, stock...), nil
}

func makeApp(file, dir, path string, isOurs bool, e DesktopEntry, p Paths) (App, bool) {
	if e.Hidden || e.Type != "Application" || strings.TrimSpace(e.Exec) == "" {
		return App{}, false
	}
	if e.TryExec != "" && !tryExecFound(e.TryExec, p.TryExecDirs) {
		return App{}, false
	}
	if e.Terminal && p.IsGh0stOS() && !regularFile(p.Terminal) {
		return App{}, false
	}
	app := App{
		Stem:               StableID(file),
		File:               file,
		Dir:                dir,
		Ours:               isOurs,
		Name:               e.Name,
		Comment:            e.Comment,
		Exec:               e.Exec,
		Entry:              e,
		IconRef:            e.Icon,
		Permissions:        append([]string(nil), e.Permissions...),
		MimeTypes:          append([]string(nil), e.MimeTypes...),
		Terminal:           e.Terminal,
		NoDisplay:          e.NoDisplay,
		BackgroundDeclared: e.Background,
		NoSandboxDeclared:  isOurs && e.NoSandbox,
		SDK:                e.SDK,
		ScreenAny:          e.ScreenAny,
	}
	if app.Name == "" {
		app.Name = app.Stem
	}
	switch {
	case strings.HasPrefix(e.Icon, "gh0st:"):
		app.IconKind = "symbol"
	case e.Icon != "":
		if p, ok := ResolveIconPath(p.IconRoot, e.Icon); ok {
			app.IconKind, app.IconPath = "png", p
		} else {
			app.IconKind = "letter"
		}
	default:
		app.IconKind = "letter"
	}
	return app, true
}

// ResolveIconPath resolves a desktop Icon= PNG value and confines it to root.
// Relative values are relative to root (/usr/share/APPLaunch); absolute values
// must already live under root. The result must be a regular PNG file.
func ResolveIconPath(root, ref string) (string, bool) {
	if ref == "" || strings.HasPrefix(ref, "gh0st:") {
		return "", false
	}
	root = filepath.Clean(root)
	var cand string
	if filepath.IsAbs(ref) {
		cand = filepath.Clean(ref)
	} else {
		cand = filepath.Clean(filepath.Join(root, ref))
	}
	if cand != root && !strings.HasPrefix(cand, root+string(filepath.Separator)) {
		return "", false
	}
	fi, err := os.Lstat(cand)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 || fi.Size() > 2*1024*1024 {
		return "", false
	}
	if !strings.EqualFold(filepath.Ext(cand), ".png") {
		return "", false
	}
	return cand, true
}

func tryExecFound(name string, dirs []string) bool {
	if strings.Contains(name, "/") {
		return regularFile(name)
	}
	for _, d := range dirs {
		if regularFile(filepath.Join(d, name)) {
			return true
		}
	}
	return false
}

func regularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// FindApp returns the first app whose stem or Exec program answers to name.
func FindApp(apps []App, name string) (App, bool) {
	for _, a := range apps {
		if AnswersTo(a.File, a.Exec, name) {
			return a, true
		}
	}
	return App{}, false
}

// FindStem returns the app with the given exact desktop stem.
func FindStem(apps []App, stem string) (App, bool) {
	for _, a := range apps {
		if a.Stem == stem {
			return a, true
		}
	}
	return App{}, false
}
