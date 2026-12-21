//go:build unix

package config

import (
	"os"
	"syscall"
)

// adoptOwner copies path's owner (and group) onto target when the process runs
// as root, so files written into /home/steve stay writable by the device user.
// When path does not exist yet, the parent directory's owner is used.
func adoptOwner(target, path string) {
	if os.Geteuid() != 0 {
		return
	}
	var uid, gid int
	if fi, err := os.Stat(path); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(st.Uid), int(st.Gid)
		}
	} else if fi, err := os.Stat(parentDir(path)); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(st.Uid), int(st.Gid)
		}
	}
	_ = os.Chown(target, uid, gid)
}

func parentDir(p string) string {
	i := len(p) - 1
	for i >= 0 && p[i] != '/' && p[i] != '\\' {
		i--
	}
	if i <= 0 {
		return "/"
	}
	return p[:i]
}
