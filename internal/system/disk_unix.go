//go:build unix

package system

import "golang.org/x/sys/unix"

func statfs(path string) (DiskStat, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return DiskStat{}, err
	}
	bsize := uint64(st.Bsize)
	return DiskStat{
		Total: st.Blocks * bsize,
		Free:  st.Bfree * bsize,
		Avail: st.Bavail * bsize,
	}, nil
}

// Statfs exposes the platform statfs implementation to other packages.
func Statfs(path string) (DiskStat, error) { return statfs(path) }
