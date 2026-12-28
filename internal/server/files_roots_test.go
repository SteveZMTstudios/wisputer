package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"wisputer/internal/gh0st"
)

// TestFileRootWriteResolution covers the writable-root rules behind the file
// manager: the home and writable volumes accept writes, read-only system roots
// never do, and every resolver refuses paths outside those roots.
func TestFileRootWriteResolution(t *testing.T) {
	home := t.TempDir()
	vol := t.TempDir()
	ro := t.TempDir()
	s := &Server{P: gh0st.Paths{Home: home}}
	s.fileRoots = []allowedRoot{
		{Path: home, Writable: true},
		{Path: vol, Writable: true},
		{Path: ro, Writable: false},
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}

	// Writable volume directories and new children resolve.
	if got, err := s.resolveWriteFile(vol); err != nil || real(got) != real(vol) {
		t.Fatalf("resolveWriteFile(volume) = %q, %v", got, err)
	}
	newDir := filepath.Join(vol, "new folder")
	if got, err := s.resolveWriteFile(newDir); err != nil || real(got) != real(newDir) {
		t.Fatalf("resolveWriteFile(new volume child) = %q, %v", got, err)
	}
	// The read-only troubleshooting root is readable but never writable.
	if got, writable, err := s.resolveReadFile(filepath.Join(ro, "hosts")); err != nil || writable || real(got) != real(filepath.Join(ro, "hosts")) {
		t.Fatalf("resolveReadFile(read-only) = %q writable=%v err=%v", got, writable, err)
	}
	if _, err := s.resolveWriteFile(filepath.Join(ro, "hosts")); err == nil {
		t.Fatal("resolveWriteFile accepted a read-only root")
	}
	if _, err := s.resolveWriteEntry(filepath.Join(ro, "hosts")); err == nil {
		t.Fatal("resolveWriteEntry accepted a read-only root")
	}
	// Entries may be deleted/renamed on a writable volume, but never the root.
	if got, err := s.resolveWriteEntry(filepath.Join(vol, "file.txt")); err != nil || real(got) != real(filepath.Join(vol, "file.txt")) {
		t.Fatalf("resolveWriteEntry(volume child) = %q, %v", got, err)
	}
	if _, err := s.resolveWriteFile(filepath.Join(vol, "..", "escape")); err == nil {
		t.Fatal("resolveWriteFile accepted a traversal outside the roots")
	}
	// Copy sources may live in any allowed root (including read-only ones).
	if _, err := s.resolveReadEntry(filepath.Join(ro, "hosts")); err != nil {
		t.Fatalf("resolveReadEntry(read-only) = %v", err)
	}
	// Writes must not follow a final symlink out of a writable root.
	if runtime.GOOS != "windows" {
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(vol, "link")
		if err := os.Symlink(filepath.Join(outside, "secret"), link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, err := s.resolveWriteFile(link); err == nil {
			t.Fatal("resolveWriteFile followed a symlink outside the writable roots")
		}
		// The entry resolver keeps the link path so delete/rename acts on the
		// link itself rather than its target.
		if got, err := s.resolveWriteEntry(link); err != nil || real(got) != real(link) {
			t.Fatalf("resolveWriteEntry(link) = %q, %v", got, err)
		}
		if got, err := s.resolveReadEntry(link); err != nil || real(got) != real(link) {
			t.Fatalf("resolveReadEntry(link) = %q, %v", got, err)
		}
	}
}
