//go:build unix

package gh0st

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// fakeSysInfo keeps a real FileInfo but replaces Sys() with a synthetic
// syscall.Stat_t, mirroring what os.Stat/os.Lstat return on Unix.
type fakeSysInfo struct {
	os.FileInfo
	sys any
}

func (f fakeSysInfo) Sys() any { return f.sys }

func TestOwnerUIDReadsSyscallStat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "list")
	if err := os.WriteFile(p, []byte("zero-ssh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	// The real os.FileInfo must be understood (this is the regression that
	// made root-owned /etc/gh0st lists look untrusted on the device).
	if uid, _ := OwnerUID(fi); uid == ^uint32(0) {
		t.Fatalf("OwnerUID did not understand real os.Lstat Sys() type %T", fi.Sys())
	}
	fake := fakeSysInfo{FileInfo: fi, sys: &syscall.Stat_t{Uid: 0, Mode: uint32(fi.Mode())}}
	if uid, perm := OwnerUID(fake); uid != 0 || perm != 0o644 {
		t.Errorf("OwnerUID(fake) = %d, %o; want 0, 644", uid, perm)
	}
}

func TestRootOnlyAcceptsRootOwnedFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "list")
	if err := os.WriteFile(p, []byte("zero-ssh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Lstat(p)
	if os.Geteuid() == 0 {
		if !rootOnly(p) {
			t.Errorf("root-owned 0644 file rejected by rootOnly")
		}
	}
	// Simulate a root-owned regular file via fake Sys().
	rootFile := fakeSysInfo{FileInfo: fi, sys: &syscall.Stat_t{Uid: 0, Mode: uint32(fi.Mode())}}
	if uid, _ := OwnerUID(rootFile); uid != 0 {
		t.Errorf("fake root file uid = %d", uid)
	}
	// Group-writable files are never root-only (permissions come from the
	// real FileInfo mode, ownership from Sys()).
	wp := filepath.Join(dir, "writable")
	if err := os.WriteFile(wp, []byte("x"), 0o664); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(wp, 0o664)
	wfi, _ := os.Lstat(wp)
	writable := fakeSysInfo{FileInfo: wfi, sys: &syscall.Stat_t{Uid: 0, Mode: uint32(wfi.Mode())}}
	if _, perm := OwnerUID(writable); perm&0o022 == 0 {
		t.Errorf("expected write bits to be detected, perm=%o", perm)
	}
	// Sanity: forged ownership changes are detected (uid 1000).
	userFile := fakeSysInfo{FileInfo: fi, sys: &syscall.Stat_t{Uid: 1000, Mode: uint32(fi.Mode())}}
	if uid, _ := OwnerUID(userFile); uid != 1000 {
		t.Errorf("user file uid = %d", uid)
	}
}
