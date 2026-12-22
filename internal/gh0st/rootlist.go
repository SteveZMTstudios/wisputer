package gh0st

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ParseRootList parses a Gh0st root-owned list (unsandboxed, nettools,
// root-blocked, root-always): one stem per line, '#' comments, invalid stems
// ignored, duplicates removed. Mirrors gh0st_core::unsandboxed::parse.
func ParseRootList(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !ValidStem(line) || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

// rootOnly mimics gh0st_core::unsandboxed::root_only_path: a regular file or
// directory owned by uid 0 with no group/other write bits. On hosts without
// unix metadata OwnerUID returns ^0 and the check only keeps the write-bit
// rule, so tests on Windows can still exercise the parsing paths.
func rootOnly(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if fi.IsDir() && !fi.Mode().IsDir() {
		return false
	}
	uid, perm := OwnerUID(fi)
	if uid != 0 {
		return false
	}
	return perm&0o022 == 0
}

// LoadRootList reads a root-owned list with the same trust check as Gh0st: if
// the file or its directory is not root-only, it counts as empty. valid
// reports whether the trust check passed (missing file counts as valid empty).
func LoadRootList(path string) (list []string, valid bool) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, true
	}
	if !rootOnly(filepath.Dir(path)) || !rootOnly(path) {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return ParseRootList(string(data)), true
}

// InList reports whether stem appears in list.
func InList(list []string, stem string) bool {
	for _, s := range list {
		if s == stem {
			return true
		}
	}
	return false
}
