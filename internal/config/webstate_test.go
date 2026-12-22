package config

import (
	"path/filepath"
	"testing"
)

func TestWebStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "web.json")
	if !ReadWebState(path) {
		t.Fatalf("missing state should default to enabled")
	}
	if err := WriteWebState(path, false); err != nil {
		t.Fatal(err)
	}
	if ReadWebState(path) {
		t.Fatalf("disabled state was not persisted")
	}
	if err := WriteWebState(path, true); err != nil {
		t.Fatal(err)
	}
	if !ReadWebState(path) {
		t.Fatalf("enabled state was not persisted")
	}
}
