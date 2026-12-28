package gh0st

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// DpkgPackage is one stanza of /var/lib/dpkg/status.
type DpkgPackage struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	Architecture  string `json:"architecture"`
	Status        string `json:"status"`
	Section       string `json:"section"`
	Priority      string `json:"priority"`
	Essential     bool   `json:"essential"`
	Protected     bool   `json:"protected"`
	Description   string `json:"description"`
	Summary       string `json:"summary"`
	InstalledSize int64  `json:"installed_size_kb"`
	Installed     bool   `json:"installed"`
	automatic     bool
}

// ParseDpkgStatus parses a dpkg status stream. Unknown fields are ignored.
func ParseDpkgStatus(r io.Reader) (map[string]DpkgPackage, error) {
	out := map[string]DpkgPackage{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var cur DpkgPackage
	var lastKey string
	descLines := []string{}
	flush := func() {
		if cur.Name == "" {
			descLines = descLines[:0]
			return
		}
		// Status is "<want> <error> <state>", e.g. "install ok installed".
		// Only ok + installed counts (half-installed / reinstreq do not).
		sf := strings.Fields(cur.Status)
		cur.Installed = len(sf) == 3 && sf[1] == "ok" && sf[2] == "installed"
		cur.Description = strings.Join(descLines, "\n")
		if len(descLines) > 0 {
			cur.Summary = strings.SplitN(descLines[0], "\n", 2)[0]
		}
		out[cur.Name] = cur
		cur = DpkgPackage{}
		descLines = descLines[:0]
		lastKey = ""
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			val := strings.TrimSpace(line)
			if lastKey == "Description" {
				descLines = append(descLines, val)
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		lastKey = k
		switch k {
		case "Package":
			cur.Name = v
		case "Version":
			cur.Version = v
		case "Architecture":
			cur.Architecture = v
		case "Status":
			cur.Status = v
		case "Section":
			cur.Section = v
		case "Priority":
			cur.Priority = v
		case "Essential":
			cur.Essential = v == "yes"
		case "Protected":
			cur.Protected = v == "yes"
		case "Installed-Size":
			cur.InstalledSize, _ = strconv.ParseInt(v, 10, 64)
		case "Description":
			descLines = append(descLines, v)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	flush()
	return out, nil
}

// LoadDpkgStatus reads /var/lib/dpkg/status.
func LoadDpkgStatus(path string) (map[string]DpkgPackage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open dpkg status: %w", err)
	}
	defer f.Close()
	return ParseDpkgStatus(f)
}

// protectedExact lists packages wisputer must never install, upgrade, remove
// or let a .deb remove. The core gh0st*/kernel prefixes are always guarded in
// ProtectionReason; this list adds the boot-critical system packages.
var protectedExact = map[string]bool{
	"apt": true, "base-files": true, "base-passwd": true, "bash": true, "bsdutils": true,
	"bubblewrap": true, "coreutils": true, "dash": true, "debconf": true, "debianutils": true,
	"diffutils": true, "dpkg": true, "findutils": true, "grep": true, "gzip": true,
	"hostname": true, "init-system-helpers": true, "iproute2": true, "iptables": true,
	"libc-bin": true, "libc6": true, "libpam-modules": true, "libpam0g": true,
	"libpam-runtime": true, "login": true, "mount": true, "ncurses-base": true,
	"ncurses-bin": true, "network-manager": true, "nftables": true, "openssh-client": true,
	"openssh-server": true, "passwd": true, "perl-base": true, "pkexec": true,
	"policykit-1": true, "polkitd": true, "raspi-firmware": true, "sed": true, "sudo": true,
	"systemd": true, "systemd-sysv": true, "sysvinit-utils": true, "tailscale": true,
	"tar": true, "util-linux": true, "whiptail": true, "zlib1g": true,
}

var protectedPrefixes = []string{
	"gh0st", "linux-image-", "linux-headers-", "raspi-", "initramfs-tools", "dracut",
}

// ProtectionReason returns a short explanation when package name is protected
// and must not be changed through wisputer, or "" when it is allowed.
func ProtectionReason(name string) string {
	if name == "" {
		return "empty package name"
	}
	if name == "gh0st" || strings.HasPrefix(name, "gh0st-") {
		return "Gh0st OS package (updates go through the Gh0st update engine)"
	}
	for _, p := range protectedPrefixes {
		if strings.HasPrefix(name, p) {
			return "protected system/kernel package"
		}
	}
	if protectedExact[name] {
		return "protected system package"
	}
	return ""
}

// --- .deb control inspection ------------------------------------------------

// DebControl is the subset of a .deb control file wisputer inspects.
type DebControl struct {
	Package       string `json:"package"`
	Version       string `json:"version"`
	Architecture  string `json:"architecture"`
	Depends       string `json:"depends,omitempty"`
	PreDepends    string `json:"pre_depends,omitempty"`
	Conflicts     string `json:"conflicts,omitempty"`
	Breaks        string `json:"breaks,omitempty"`
	Replaces      string `json:"replaces,omitempty"`
	Maintainer    string `json:"maintainer,omitempty"`
	Description   string `json:"description,omitempty"`
	InstalledSize string `json:"installed_size,omitempty"`
	Essential     bool   `json:"essential"`
	Protected     bool   `json:"protected"`
}

// Fields requested from dpkg-deb -f. The order is fixed and contains only
// fields that dpkg-deb prints as single-line RFC822 fields.
var debControlFields = []string{
	"Package", "Version", "Architecture", "Depends", "Pre-Depends", "Conflicts", "Breaks",
	"Replaces", "Maintainer", "Description", "Installed-Size", "Essential", "Protected",
}

var debVersionRe = regexp.MustCompile(`^[A-Za-z0-9.+:~_-]+$`)

// ParseDebControl parses `dpkg-deb -f <deb> <fields...>` output.
func ParseDebControl(out string) DebControl {
	vals := map[string]string{}
	var last string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			if last != "" {
				vals[last] += "\n" + strings.TrimSpace(line)
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		last = k
		vals[k] = strings.TrimSpace(v)
	}
	return DebControl{
		Package: vals["Package"], Version: vals["Version"], Architecture: vals["Architecture"],
		Depends: vals["Depends"], PreDepends: vals["Pre-Depends"], Conflicts: vals["Conflicts"],
		Breaks: vals["Breaks"], Replaces: vals["Replaces"], Maintainer: vals["Maintainer"],
		Description: vals["Description"], InstalledSize: vals["Installed-Size"],
		Essential: strings.EqualFold(vals["Essential"], "yes"),
		Protected: strings.EqualFold(vals["Protected"], "yes"),
	}
}

// ValidateDebControl applies wisputer's upload policy. It returns an error
// explaining the first refusal.
func ValidateDebControl(c DebControl) error {
	if !ValidPackage(c.Package) {
		return errors.New("invalid package name in control file")
	}
	if c.Version == "" || len(c.Version) > 128 || !debVersionRe.MatchString(c.Version) {
		return errors.New("invalid version in control file")
	}
	if c.Architecture != "arm64" && c.Architecture != "amd64" && c.Architecture != "riscv64" && c.Architecture != "all" {
		return fmt.Errorf("unsupported architecture %q (need arm64, amd64, riscv64, or all)", c.Architecture)
	}
	if c.Essential || c.Protected {
		return errors.New("Essential/Protected packages cannot be installed or removed here")
	}
	if why := ProtectionReason(c.Package); why != "" {
		return fmt.Errorf("%s is protected: %s", c.Package, why)
	}
	return nil
}

// --- apt simulation parsing -------------------------------------------------

// AptPlan is the package changes an apt-get simulation reported.
type AptPlan struct {
	Install   []string `json:"install"`
	Upgrade   []string `json:"upgrade"`
	Remove    []string `json:"remove"`
	ConfCount int      `json:"conf_count"`
	Raw       string   `json:"-"`
}

// ParseAptSim parses `apt-get -s` stdout for Inst/Remv/Conf lines.
func ParseAptSim(out string) AptPlan {
	p := AptPlan{Install: []string{}, Upgrade: []string{}, Remove: []string{}, Raw: out}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "Inst":
			name := f[1]
			// "Inst pkg (ver ...)" is a new install; "Inst pkg [old] (new ...)"
			// is an upgrade (the old version is in square brackets before "(").
			pi := strings.Index(line, "(")
			bi := strings.Index(line, "[")
			if bi > 0 && (pi < 0 || bi < pi) {
				p.Upgrade = append(p.Upgrade, name)
			} else {
				p.Install = append(p.Install, name)
			}
		case "Remv", "Purg":
			p.Remove = append(p.Remove, f[1])
		case "Conf":
			p.ConfCount++
		}
	}
	return p
}

// CheckInstallPlan enforces the install policy on an apt simulation: nothing
// may be removed, and no protected package may be installed or changed.
func CheckInstallPlan(plan AptPlan) error {
	if len(plan.Remove) > 0 {
		return fmt.Errorf("refusing: this would remove or replace %s", strings.Join(plan.Remove, ", "))
	}
	for _, list := range [][]string{plan.Install, plan.Upgrade} {
		for _, name := range list {
			if why := ProtectionReason(name); why != "" {
				return fmt.Errorf("refusing: it would change %s (%s)", name, why)
			}
		}
	}
	return nil
}

// CheckRemovePlan enforces that removing one package only removes that exact
// package and nothing protected.
func CheckRemovePlan(plan AptPlan, name string) error {
	if len(plan.Remove) == 0 {
		return fmt.Errorf("apt reports %s is not installed", name)
	}
	var others []string
	for _, r := range plan.Remove {
		if r != name {
			others = append(others, r)
		}
	}
	if len(others) > 0 {
		return fmt.Errorf("refusing: removing %s would also remove %s", name, strings.Join(others, ", "))
	}
	if why := ProtectionReason(name); why != "" {
		return fmt.Errorf("refusing: %s (%s)", name, why)
	}
	return nil
}

// DpkgErrorText extracts a compact, safe error message from apt/dpkg output.
func AptErrorText(out []byte) string {
	lines := strings.Split(string(out), "\n")
	var picked []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "E:") || strings.HasPrefix(l, "dpkg:") || strings.Contains(l, "Unable to") ||
			strings.Contains(l, "unmet") || strings.Contains(l, "held broken") {
			picked = append(picked, l)
			if len(picked) == 3 {
				break
			}
		}
	}
	if len(picked) == 0 {
		return ""
	}
	return fmt.Sprintf("%s", strings.Join(picked, " | "))
}
