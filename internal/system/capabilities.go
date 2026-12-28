package system

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

// HostCapabilities reports optional hardware and OS features available on the
// current host so the UI can hide inapplicable navigation items gracefully.
type HostCapabilities struct {
	HasLauncher  bool `json:"has_launcher"`
	IsGh0stOS    bool `json:"is_gh0st_os"`
	HasCamera    bool `json:"has_camera"`
	HasAudio     bool `json:"has_audio"`
	HasVdesk     bool `json:"has_vdesk"`
	HasBattery   bool `json:"has_battery"`
	HasTailscale bool `json:"has_tailscale"`
}

// MountedVolume describes a real external or data mount visible to the panel.
type MountedVolume struct {
	Source   string `json:"source,omitempty"`
	Mount    string `json:"mount"`
	Label    string `json:"label"`
	FSType   string `json:"fs_type"`
	Writable bool   `json:"writable"`
	Total    uint64 `json:"total,omitempty"`
	Avail    uint64 `json:"avail,omitempty"`
}

// UnmountedVolume describes a removable partition that is present but not
// mounted, so the Files page can show it with a mount action.
type UnmountedVolume struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Label  string `json:"label"`
	Model  string `json:"model,omitempty"`
	FSType string `json:"fs_type"`
	Size   uint64 `json:"size,omitempty"`
}

// ListeningPort describes a local TCP or UDP listening socket.
type ListeningPort struct {
	Proto   string `json:"proto"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Process string `json:"process,omitempty"`
}

// DetectCapabilities probes host features with a short cache (30s) to avoid
// repeating stat/LookPath calls on every HTML page render.
func (c *Collector) DetectCapabilities(ctx context.Context) HostCapabilities {
	c.defaults()
	c.mu.Lock()
	if c.capsReady && time.Since(c.capsAt) < 30*time.Second {
		caps := c.caps
		c.mu.Unlock()
		return caps
	}
	c.mu.Unlock()

	caps := probeCapabilities(ctx, c.Paths, c.Sys)

	c.mu.Lock()
	c.caps = caps
	c.capsAt = time.Now()
	c.capsReady = true
	c.mu.Unlock()
	return caps
}

func probeCapabilities(ctx context.Context, p gh0st.Paths, sysRoot string) HostCapabilities {
	_ = ctx
	caps := HostCapabilities{
		IsGh0stOS: p.IsGh0stOS(),
	}
	if p.Platform() != gh0st.PlatformLinux {
		caps.HasLauncher = true
	}

	// Camera: rpicam-vid or ffmpeg + /dev/video*
	if _, err := exec.LookPath("rpicam-vid"); err == nil {
		caps.HasCamera = true
	} else if _, err := exec.LookPath("ffmpeg"); err == nil {
		if fi, err := os.Stat("/dev/video0"); err == nil && !fi.IsDir() {
			caps.HasCamera = true
		}
	}

	// Audio: paplay or pw-play installed and PulseAudio/PipeWire reachable.
	for _, bin := range []string{"paplay", "pw-play"} {
		if _, err := exec.LookPath(bin); err == nil {
			caps.HasAudio = true
			break
		}
	}

	// Virtual desktop: wayvnc must be available (bundled on linux/arm64 or
	// installed on PATH) and either sway or an existing Wayland socket exists.
	hasWayvnc := runtime.GOOS == "linux" && runtime.GOARCH == "arm64"
	if !hasWayvnc {
		_, err := exec.LookPath("wayvnc")
		hasWayvnc = err == nil
	}
	if hasWayvnc {
		if _, err := exec.LookPath("sway"); err == nil {
			caps.HasVdesk = true
		} else if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
			if ents, err := os.ReadDir(rt); err == nil {
				for _, e := range ents {
					name := e.Name()
					if strings.HasPrefix(name, "wayland-") && !strings.HasSuffix(name, ".lock") {
						caps.HasVdesk = true
						break
					}
				}
			}
		}
	}

	// Battery in sysfs.
	if sysRoot == "" {
		sysRoot = "/sys"
	}
	if ents, err := os.ReadDir(filepath.Join(sysRoot, "class/power_supply")); err == nil {
		for _, e := range ents {
			t, _ := os.ReadFile(filepath.Join(sysRoot, "class/power_supply", e.Name(), "type"))
			if strings.EqualFold(strings.TrimSpace(string(t)), "Battery") {
				caps.HasBattery = true
				break
			}
		}
	}

	if _, err := exec.LookPath("tailscale"); err == nil {
		caps.HasTailscale = true
	}

	return caps
}

// ListMountedVolumes returns external or removable volumes under /media,
// /run/media, or /mnt, annotated with writeability and disk space.
func (c *Collector) ListMountedVolumes() []MountedVolume {
	c.defaults()
	data, err := os.ReadFile(filepath.Join(c.Proc, "mounts"))
	if err != nil {
		return nil
	}
	vols := ParseMountedVolumes(string(data))
	for i := range vols {
		if st, err := c.Statfs(vols[i].Mount); err == nil && st.Total > 0 {
			vols[i].Total = st.Total
			vols[i].Avail = st.Avail
		}
	}
	return vols
}

// ParseMountedVolumes extracts external mount points from /proc/mounts content.
func ParseMountedVolumes(content string) []MountedVolume {
	seen := map[string]bool{}
	var out []MountedVolume
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			continue
		}
		mount := unescapeMountPath(f[1])
		fsType := f[2]
		opts := f[3]
		if !isExternalMount(mount, fsType) || seen[mount] {
			continue
		}
		seen[mount] = true
		rw := false
		for _, o := range strings.Split(opts, ",") {
			if o == "rw" {
				rw = true
				break
			}
		}
		label := filepath.Base(mount)
		if label == "" || label == "." || label == "/" {
			label = mount
		}
		out = append(out, MountedVolume{
			Source:   f[0],
			Mount:    mount,
			Label:    label,
			FSType:   fsType,
			Writable: rw,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

// ListUnmountedVolumes returns removable partitions with a filesystem that are
// not mounted yet. It uses lsblk -J so labels, filesystem types and sizes come
// from one consistent source; hosts without util-linux simply get no entries.
func (c *Collector) ListUnmountedVolumes(ctx context.Context) []UnmountedVolume {
	c.defaults()
	bin := runner.DefaultPath("lsblk")
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	res := c.Runner.Run(rctx, runner.Request{
		Path:    bin,
		Args:    []string{"-J", "-b", "-o", "NAME,PATH,TYPE,FSTYPE,LABEL,SIZE,MOUNTPOINT,TRAN,MODEL,RM,HOTPLUG,PARTTYPE"},
		Timeout: 2 * time.Second,
	})
	if res.Err != nil || res.TimedOut || res.ExitCode != 0 || len(res.Stdout) == 0 {
		return nil
	}
	return ParseUnmountedVolumes(res.Stdout)
}

type lsblkNode struct {
	Name       string      `json:"name"`
	Path       string      `json:"path"`
	Type       string      `json:"type"`
	FSType     string      `json:"fstype"`
	Label      string      `json:"label"`
	Size       uint64      `json:"size"`
	Mountpoint string      `json:"mountpoint"`
	Tran       string      `json:"tran"`
	Model      string      `json:"model"`
	RM         bool        `json:"rm"`
	Hotplug    bool        `json:"hotplug"`
	PartType   string      `json:"parttype"`
	Children   []lsblkNode `json:"children"`
}

// ParseUnmountedVolumes extracts unmounted removable/USB data partitions from
// `lsblk -J`. EFI-style system partitions are skipped so they do not clutter
// the file manager shortcuts.
func ParseUnmountedVolumes(data []byte) []UnmountedVolume {
	var doc struct {
		Blockdevices []lsblkNode `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var out []UnmountedVolume
	seen := map[string]bool{}
	var walk func(n lsblkNode, parent lsblkNode)
	walk = func(n lsblkNode, parent lsblkNode) {
		tran := n.Tran
		if tran == "" {
			tran = parent.Tran
		}
		removable := n.RM || n.Hotplug || parent.RM || parent.Hotplug
		model := n.Model
		if model == "" {
			model = parent.Model
		}
		external := strings.EqualFold(tran, "usb") || removable
		if external && n.Type == "part" && n.FSType != "" && n.Mountpoint == "" && !isEFIPartition(n.Label, n.PartType) && !seen[n.Name] {
			seen[n.Name] = true
			label := strings.TrimSpace(n.Label)
			if label == "" {
				label = strings.TrimSpace(model)
			}
			if label == "" {
				label = n.Name
			}
			path := n.Path
			if path == "" {
				path = "/dev/" + n.Name
			}
			out = append(out, UnmountedVolume{
				Name:   n.Name,
				Path:   path,
				Label:  label,
				Model:  strings.TrimSpace(model),
				FSType: n.FSType,
				Size:   n.Size,
			})
		}
		for _, ch := range n.Children {
			walk(ch, n)
		}
	}
	for _, dev := range doc.Blockdevices {
		walk(dev, lsblkNode{})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func isEFIPartition(label, partType string) bool {
	if strings.EqualFold(partType, "c12a7328-f81f-11d2-ba4b-00a0c93ec93b") || strings.EqualFold(partType, "0xef") || partType == "ef" {
		return true
	}
	up := strings.ToUpper(strings.TrimSpace(label))
	return strings.Contains(up, "EFI")
}

func isExternalMount(mount, fsType string) bool {
	if !strings.HasPrefix(mount, "/media/") &&
		!strings.HasPrefix(mount, "/run/media/") &&
		!strings.HasPrefix(mount, "/mnt/") {
		return false
	}
	switch fsType {
	case "tmpfs", "devtmpfs", "proc", "sysfs", "cgroup", "cgroup2", "autofs", "debugfs", "tracefs", "fusectl":
		return false
	}
	return true
}

func unescapeMountPath(s string) string {
	s = strings.ReplaceAll(s, `\040`, " ")
	s = strings.ReplaceAll(s, `\011`, "\t")
	s = strings.ReplaceAll(s, `\012`, "\n")
	s = strings.ReplaceAll(s, `\134`, `\`)
	return s
}

// ListListeningPorts returns local TCP/UDP listening sockets. It prefers
// `ss -tulnpH` via Runner so process names are shown when permitted, falling
// back to parsing /proc/net/{tcp,tcp6,udp,udp6}. The dashboard polls every two
// seconds, so results are cached briefly to avoid spawning a process per poll.
func (c *Collector) ListListeningPorts(ctx context.Context) []ListeningPort {
	c.defaults()
	c.mu.Lock()
	if c.portsReady && time.Since(c.portsAt) < 5*time.Second {
		ports := append([]ListeningPort(nil), c.ports...)
		c.mu.Unlock()
		return ports
	}
	c.mu.Unlock()

	ports := c.listListeningPorts(ctx)

	c.mu.Lock()
	c.ports = ports
	c.portsAt = time.Now()
	c.portsReady = true
	c.mu.Unlock()
	return append([]ListeningPort(nil), ports...)
}

func (c *Collector) listListeningPorts(ctx context.Context) []ListeningPort {
	if p, err := exec.LookPath("ss"); err == nil {
		rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		res := c.Runner.Run(rctx, runner.Request{
			Path:    p,
			Args:    []string{"-tulnpH"},
			Timeout: 2 * time.Second,
		})
		cancel()
		if res.Err == nil && res.ExitCode == 0 && len(res.Stdout) > 0 {
			if ports := ParseSSListening(string(res.Stdout)); len(ports) > 0 {
				return ports
			}
		}
	}
	var out []ListeningPort
	seen := map[string]bool{}
	for _, spec := range []struct {
		file  string
		proto string
		state string
	}{
		{"net/tcp", "tcp", "0A"},
		{"net/tcp6", "tcp6", "0A"},
		{"net/udp", "udp", "07"},
		{"net/udp6", "udp6", "07"},
	} {
		if b, err := os.ReadFile(filepath.Join(c.Proc, spec.file)); err == nil {
			for _, lp := range ParseProcNetListening(string(b), spec.proto, spec.state) {
				key := lp.Proto + "|" + lp.Address + "|" + strconv.Itoa(lp.Port)
				if !seen[key] {
					seen[key] = true
					out = append(out, lp)
				}
			}
		}
	}
	sortListeningPorts(out)
	return out
}

// ParseSSListening parses `ss -tulnpH` output.
func ParseSSListening(content string) []ListeningPort {
	var out []ListeningPort
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 {
			continue
		}
		proto := strings.ToLower(f[0])
		state := strings.ToUpper(f[1])
		if strings.HasPrefix(proto, "tcp") && state != "LISTEN" {
			continue
		}
		if strings.HasPrefix(proto, "udp") && state != "UNCONN" {
			continue
		}
		addr, port := splitHostPortStr(f[4])
		if port <= 0 {
			continue
		}
		proc := ""
		if len(f) >= 7 {
			proc = parseSSProcess(strings.Join(f[6:], " "))
		}
		key := proto + "|" + addr + "|" + strconv.Itoa(port)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ListeningPort{
			Proto:   proto,
			Address: addr,
			Port:    port,
			Process: proc,
		})
	}
	sortListeningPorts(out)
	return out
}

func splitHostPortStr(s string) (string, int) {
	idx := strings.LastIndex(s, ":")
	if idx < 0 {
		return "", 0
	}
	host := strings.Trim(s[:idx], "[]")
	if host == "" {
		host = "*"
	}
	port, err := strconv.Atoi(s[idx+1:])
	if err != nil {
		return "", 0
	}
	return host, port
}

func parseSSProcess(s string) string {
	// Format: users:(("sshd",pid=123,fd=3))
	i := strings.Index(s, `("`)
	if i < 0 {
		return ""
	}
	rest := s[i+2:]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// ParseProcNetListening parses /proc/net/{tcp,tcp6,udp,udp6} content.
func ParseProcNetListening(content, proto, wantState string) []ListeningPort {
	var out []ListeningPort
	sc := bufio.NewScanner(strings.NewReader(content))
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		f := strings.Fields(sc.Text())
		if len(f) < 4 || strings.ToUpper(f[3]) != wantState {
			continue
		}
		addr, port := parseProcNetAddr(f[1])
		if port <= 0 {
			continue
		}
		out = append(out, ListeningPort{
			Proto:   proto,
			Address: addr,
			Port:    port,
		})
	}
	return out
}

func parseProcNetAddr(s string) (string, int) {
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return "", 0
	}
	port64, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		return "", 0
	}
	raw, err := hex.DecodeString(parts[0])
	if err != nil {
		return "", 0
	}
	switch len(raw) {
	case 4:
		ip := net.IPv4(raw[3], raw[2], raw[1], raw[0])
		return ip.String(), int(port64)
	case 16:
		ip := make(net.IP, 16)
		for word := 0; word < 4; word++ {
			base := word * 4
			ip[base+0] = raw[base+3]
			ip[base+1] = raw[base+2]
			ip[base+2] = raw[base+1]
			ip[base+3] = raw[base+0]
		}
		return ip.String(), int(port64)
	default:
		return "", 0
	}
}

func sortListeningPorts(ports []ListeningPort) {
	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		if ports[i].Proto != ports[j].Proto {
			return ports[i].Proto < ports[j].Proto
		}
		return ports[i].Address < ports[j].Address
	})
}
