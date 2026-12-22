package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WebStateFile is the durable on/off state for the browser-facing listener.
type WebStateFile struct {
	Enabled *bool `json:"enabled"`
}

// ReadWebState loads the web listener state. A missing or malformed file means
// "enabled", matching the daemon default.
func ReadWebState(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	var st WebStateFile
	if json.Unmarshal(data, &st) != nil || st.Enabled == nil {
		return true
	}
	return *st.Enabled
}

// WriteWebState atomically persists the web listener state.
func WriteWebState(path string, enabled bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(WebStateFile{Enabled: &enabled})
	if err != nil {
		return err
	}
	return WriteAtomic(path, append(data, '\n'), 0o600)
}
