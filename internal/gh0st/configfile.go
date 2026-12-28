package gh0st

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"wisputer/internal/config"
)

// Dotted is Gh0st's flat dotted-key view of a JSON object, the same view as
// gh0st_core::config::Config. Values are string, bool, json.Number, nil or
// []any (arrays, kept whole). Nested objects become dotted keys.
type Dotted map[string]any

var parseMu sync.Mutex

// LoadDotted reads path and flattens its JSON object. A missing file yields an
// empty map and exists=false. Malformed JSON is an error (callers must not
// overwrite a broken file silently).
func LoadDotted(path string) (d Dotted, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Dotted{}, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	exists = true
	if len(bytes.TrimSpace(data)) == 0 {
		return Dotted{}, true, nil
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	// Reject trailing garbage like Gh0st's parser does.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, true, fmt.Errorf("parse %s: trailing data", path)
	}
	d = Dotted{}
	flatten("", raw, d)
	return d, true, nil
}

func flatten(prefix string, obj map[string]any, out Dotted) {
	for k, v := range obj {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			flatten(key, m, out)
			continue
		}
		out[key] = v
	}
}

// Marshal turns dotted keys back into a nested JSON object, matching
// gh0st_core::config::to_json (keys sorted, 2-space indent, a node with
// children emits its children rather than a leaf). Arrays are kept whole.
func (d Dotted) Marshal() ([]byte, error) {
	root := map[string]any{}
	keys := make([]string, 0, len(d))
	for k := range d {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.Split(k, ".")
		cur := root
		for i, part := range parts {
			if i == len(parts)-1 {
				if _, hasKids := cur[part].(map[string]any); hasKids {
					break // children win over a conflicting leaf, as in Gh0st
				}
				cur[part] = d[k]
				break
			}
			next, ok := cur[part].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[part] = next
			}
			cur = next
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GetString returns the dotted key as a string ("" if absent or not a string).
func (d Dotted) GetString(key string) (string, bool) {
	v, ok := d[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// GetBool returns the dotted key as a bool.
func (d Dotted) GetBool(key string) (bool, bool) {
	v, ok := d[key]
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

// Kind of user configuration file.
type UserFile int

const (
	FileSettings UserFile = iota // ~/.config/gh0st/settings.json (secure keys, 0600)
	FileConfig                   // ~/.config/cardputerzero/config.json (0644)
)

func fileSpec(p Paths, f UserFile) (path string, newMode os.FileMode) {
	if f == FileSettings {
		return p.Settings, 0o600
	}
	return p.Config, 0o644
}

// ReadUserFile loads one of the two user configuration files.
func ReadUserFile(p Paths, f UserFile) (Dotted, error) {
	path, _ := fileSpec(p, f)
	d, _, err := LoadDotted(path)
	return d, err
}

// UpdateUserFile runs mutate against a freshly loaded file under the shared
// Gh0st config lock and writes the result atomically. Unknown keys survive.
// A malformed existing file is an error rather than being overwritten.
func UpdateUserFile(p Paths, f UserFile, mutate func(Dotted) error) error {
	withLock := func(fn func() error) error { return withFileLock(p.ConfigLock, fn) }
	return withLock(func() error {
		path, mode := fileSpec(p, f)
		d, _, err := LoadDotted(path)
		if err != nil {
			return err
		}
		if err := mutate(d); err != nil {
			return err
		}
		data, err := d.Marshal()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		if f == FileSettings {
			// settings.json must exist 0600 from birth. WriteAtomic keeps an
			// existing file's permissions; create with 0600 first when new.
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				fh, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
				if err != nil {
					return err
				}
				_ = fh.Chmod(0o600)
				_ = fh.Close()
			}
		}
		return config.WriteAtomic(path, data, mode)
	})
}

// ReadPins returns the pinned desktop file names or folder:<name> entries in
// order. A missing file yields no pins.
func ReadPins(p Paths) ([]string, error) {
	data, err := os.ReadFile(p.Pins)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read pins: %w", err)
	}
	out := []string{}
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// WritePins replaces the pin file atomically.
func WritePins(p Paths, pins []string) error {
	if err := os.MkdirAll(filepath.Dir(p.Pins), 0o750); err != nil {
		return err
	}
	var b strings.Builder
	for _, pin := range pins {
		b.WriteString(pin)
		b.WriteByte('\n')
	}
	return config.WriteAtomic(p.Pins, []byte(b.String()), 0o644)
}

// ModifyPins loads, mutates and stores pins under the user config lock so
// concurrent UI changes cannot interleave.
func ModifyPins(p Paths, mutate func([]string) ([]string, error)) error {
	return withFileLock(p.ConfigLock, func() error {
		pins, err := ReadPins(p)
		if err != nil {
			return err
		}
		next, err := mutate(append([]string(nil), pins...))
		if err != nil {
			return err
		}
		return WritePins(p, next)
	})
}

// ValidPinEntry reports whether a pin line is syntactically acceptable: a
// desktop file name or folder:<name>.
func ValidPinEntry(s string) bool {
	if strings.HasPrefix(s, "folder:") {
		name, ok := ValidFolder(strings.TrimPrefix(s, "folder:"))
		return ok && name != ""
	}
	if !strings.HasSuffix(s, ".desktop") {
		return false
	}
	return ValidStem(strings.TrimSuffix(s, ".desktop"))
}
