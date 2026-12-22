package gh0st

import (
	"path/filepath"
	"testing"
)

// The TUI runs inside the Gh0st app sandbox, which mounts a tmpfs over
// /run/user/1000. The control socket must stay in the user's state directory
// so both the daemon and the sandboxed TUI resolve the same path.
func TestSocketPathUnderStateDir(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	t.Setenv("WISPUTER_STATE_DIR", state)
	p := DefaultPaths()
	want := filepath.Join(state, "run", "ctl.sock")
	if got := p.SocketPath(); got != want {
		t.Fatalf("SocketPath() = %q, want %q", got, want)
	}
	if p.RuntimeDir != filepath.Join(state, "run") {
		t.Fatalf("RuntimeDir = %q, want under state dir", p.RuntimeDir)
	}
}
