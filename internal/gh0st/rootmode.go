package gh0st

import (
	"errors"
	"fmt"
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

// DeviceUID resolves a login name to its numeric uid. It refuses root and
// missing accounts instead of guessing an identity.
func DeviceUID(name string) (int, error) {
	if name == "" {
		return 0, errors.New("device user is empty")
	}
	u, err := user.Lookup(name)
	if err != nil {
		return 0, fmt.Errorf("device user %q not found", name)
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || uid < 0 {
		return 0, fmt.Errorf("device user %q has invalid uid %q", name, u.Uid)
	}
	if uid == 0 {
		return 0, fmt.Errorf("device user %q must not be root", name)
	}
	return uid, nil
}
