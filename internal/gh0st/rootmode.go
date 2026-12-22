package gh0st

import (
	"os"
	"os/user"
	"strconv"
)

// IsRoot reports whether the process runs with effective uid 0. wisputer's
// default deployment is unprivileged (User=steve); optional root deployment is
// supported, in which case helper calls pass PKEXEC_UID explicitly so
// gh0st-helper still verifies the device password instead of taking its
// uid==0 shortcut.
func IsRoot() bool { return os.Geteuid() == 0 }

// DeviceUID resolves a login name to its numeric uid. Falls back to 1000 when
// the account cannot be looked up (e.g. in host unit tests).
func DeviceUID(name string) int {
	if name == "" {
		name = "steve"
	}
	if u, err := user.Lookup(name); err == nil {
		if n, err := strconv.Atoi(u.Uid); err == nil {
			return n
		}
	}
	return 1000
}
