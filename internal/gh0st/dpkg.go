package gh0st

import (
	"bufio"
	"fmt"
	"io"
	"os"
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

// protectedExact lists boot-critical packages highlighted as protected in the
// read-only package view.
var protectedExact = map[string]bool{
	"apt": true, "base-files": true, "base-passwd": true, "bash": true, "bsdutils": true,
	"bubblewrap": true, "coreutils": true, "dash": true, "debconf": true, "debianutils": true,
	"diffutils": true, "dpkg": true, "findutils": true, "grep": true, "gzip": true,
	"hostname": true, "init-system-helpers": true, "iproute2": true, "iptables": true,
	"libc-bin": true, "libc6": true, "libpam-modules": true, "libpam0g": true,
	"libpam-runtime": true, "login": true, "mount": true, "ncurses-base": true,
	"ncurses-bin": true, "network-manager": true, "nftables": true, "openssh-client": true,
	"openssh-server": true, "passwd": true, "perl-base": true,
	"policykit-1": true, "polkitd": true, "raspi-firmware": true, "sed": true,
	"systemd": true, "systemd-sysv": true, "sysvinit-utils": true, "tailscale": true,
	"tar": true, "util-linux": true, "whiptail": true, "zlib1g": true,
}

var protectedPrefixes = []string{
	"gh0st", "linux-image-", "linux-headers-", "raspi-", "initramfs-tools", "dracut",
}

// ProtectionReason returns a short explanation when package name is protected
// in the read-only package view, or "" otherwise.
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
