package gh0st

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// DesktopEntry is the subset of a .desktop [Desktop Entry] group that Gh0st
// reads. Keys follow docs/apps.md.
type DesktopEntry struct {
	Type        string
	Name        string
	Comment     string
	Exec        string
	Icon        string
	TryExec     string
	Terminal    bool
	Sysplause   bool
	Hidden      bool
	NoDisplay   bool
	MimeTypes   []string
	Background  bool     // X-Gh0st-Background=true
	NoSandbox   bool     // X-Gh0st-Sandbox=false (honoured only in the ours dir)
	SDK         *int     // X-Gh0st-SDK major
	ScreenAny   bool     // X-Gh0st-Screen=any
	Permissions []string // X-Gh0st-Permissions names, normalized to known ones
	Categories  []string
}

var knownPermissions = map[string]bool{
	"keyboard": true, "network": true, "camera": true, "mic": true, "nettools": true,
}

// ParseDesktopEntry parses a desktop file. Unknown keys are ignored, following
// the launcher's forgiving behaviour. Errors are returned for unreadable input
// only; malformed entries yield whatever could be parsed.
func ParseDesktopEntry(r io.Reader) (DesktopEntry, error) {
	var e DesktopEntry
	sc := bufio.NewScanner(io.LimitReader(r, 64*1024))
	sc.Buffer(make([]byte, 0, 8*1024), 64*1024)
	inEntry := false
	sawHeader := false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inEntry = trimmed == "[Desktop Entry]"
			sawHeader = sawHeader || inEntry
			continue
		}
		if !inEntry {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "Type":
			e.Type = v
		case "Name":
			e.Name = v
		case "Comment":
			e.Comment = v
		case "Exec":
			e.Exec = v
		case "Icon":
			e.Icon = v
		case "TryExec":
			e.TryExec = v
		case "Terminal":
			e.Terminal = truthy(v)
		case "Sysplause":
			e.Sysplause = truthy(v)
		case "Hidden":
			e.Hidden = truthy(v)
		case "NoDisplay":
			e.NoDisplay = truthy(v)
		case "MimeType":
			e.MimeTypes = splitSemicolon(v)
		case "Categories":
			e.Categories = splitSemicolon(v)
		case "X-Gh0st-Background":
			e.Background = truthy(v)
		case "X-Gh0st-Sandbox":
			e.NoSandbox = !truthy(v)
		case "X-Gh0st-Screen":
			e.ScreenAny = v == "any"
		case "X-Gh0st-SDK":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 && n < 1000 {
				e.SDK = &n
			}
		case "X-Gh0st-Permissions":
			seen := map[string]bool{}
			for _, p := range splitSemicolon(v) {
				if knownPermissions[p] && !seen[p] {
					seen[p] = true
					e.Permissions = append(e.Permissions, p)
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return e, fmt.Errorf("read desktop entry: %w", err)
	}
	if !sawHeader {
		return e, nil
	}
	if e.Name == "" {
		e.Name = e.Exec
	}
	return e, nil
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes":
		return true
	}
	return false
}

func splitSemicolon(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ";") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ParseDesktopFile parses a .desktop file from disk.
func ParseDesktopFile(path string) (DesktopEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return DesktopEntry{}, err
	}
	defer f.Close()
	return ParseDesktopEntry(f)
}

// HasPermission reports whether the entry declares permission name.
func (e DesktopEntry) HasPermission(name string) bool {
	for _, p := range e.Permissions {
		if p == name {
			return true
		}
	}
	return false
}

// ExecProgram returns the first whitespace-separated token of Exec, matching
// how Gh0st answers to program names.
func (e DesktopEntry) ExecProgram() string {
	f := strings.Fields(e.Exec)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// AnswersTo reports whether name (a desktop stem or the program its Exec runs)
// identifies this entry, mirroring apps::App::answers_to.
func AnswersTo(file, exec, name string) bool {
	if name == "" {
		return false
	}
	if StableID(file) == name {
		return true
	}
	prog := exec
	if f := strings.Fields(exec); len(f) > 0 {
		prog = f[0]
	}
	if i := strings.LastIndexByte(prog, '/'); i >= 0 {
		prog = prog[i+1:]
	}
	return prog == name
}
