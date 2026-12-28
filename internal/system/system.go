// Package system reads host health from procfs, sysfs and systemctl. All
// parsers are pure functions; the Collector wires them to real paths.
package system

import (
	"context"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/runner"
)

// DiskStat is one filesystem usage sample.
type DiskStat struct {
	Total uint64
	Free  uint64
	Avail uint64
}

// Collector gathers system information. Zero roots default to the live host.
type Collector struct {
	Runner runner.Runner
	Paths  gh0st.Paths

	Proc string
	Sys  string
	Etc  string

	Statfs func(path string) (DiskStat, error)

	mu           sync.Mutex
	defaultsOnce sync.Once
	prevCPU      cpuTimes
	prevCores    []cpuTimes
	prevNet      map[string]netCounters
	prevNetAt    time.Time
	prevAt       time.Time
	version      string
	versionAt    time.Time
	hostname     string
	caps         HostCapabilities
	capsAt       time.Time
	capsReady    bool
	ports        []ListeningPort
	portsAt      time.Time
	portsReady   bool

	procMu     sync.Mutex
	procPrev   map[int]uint64
	procPrevAt time.Time
}

// Overview is the dashboard payload.
type Overview struct {
	System    SystemInfo      `json:"system"`
	CPU       CPUInfo         `json:"cpu"`
	Memory    MemInfo         `json:"memory"`
	Disks     []DiskUsage     `json:"disks"`
	Temps     []Thermal       `json:"temps,omitempty"`
	Batteries []Battery       `json:"batteries,omitempty"`
	Network   NetworkInfo     `json:"network"`
	Services  []ServiceStatus `json:"services"`
	Collected int64           `json:"collected"`
}

type SystemInfo struct {
	Hostname     string  `json:"hostname"`
	OS           string  `json:"os"`
	Kernel       string  `json:"kernel"`
	Arch         string  `json:"arch"`
	Gh0stVersion string  `json:"gh0st_version,omitempty"`
	UptimeSec    float64 `json:"uptime_sec"`
	Now          int64   `json:"now"`
}

type CPUInfo struct {
	Model        string    `json:"model"`
	Cores        int       `json:"cores"`
	UsagePercent float64   `json:"usage_percent"`
	PerCore      []float64 `json:"per_core"`
	Load1        float64   `json:"load1"`
	Load5        float64   `json:"load5"`
	Load15       float64   `json:"load15"`
	Governor     string    `json:"governor,omitempty"`
	FreqMHz      []int     `json:"freq_mhz,omitempty"`
}

type MemInfo struct {
	TotalKB     uint64  `json:"total_kb"`
	UsedKB      uint64  `json:"used_kb"`
	AvailableKB uint64  `json:"available_kb"`
	FreeKB      uint64  `json:"free_kb"`
	BuffersKB   uint64  `json:"buffers_kb"`
	CachedKB    uint64  `json:"cached_kb"`
	SwapTotalKB uint64  `json:"swap_total_kb"`
	SwapFreeKB  uint64  `json:"swap_free_kb"`
	UsedPercent float64 `json:"used_percent"`
}

type DiskUsage struct {
	Mount       string  `json:"mount"`
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Avail       uint64  `json:"avail"`
	UsedPercent float64 `json:"used_percent"`
}

type Thermal struct {
	Zone    string  `json:"zone"`
	Celsius float64 `json:"celsius"`
}

type Battery struct {
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	Capacity int     `json:"capacity"`
	VoltageV float64 `json:"voltage_v,omitempty"`
	CurrentA float64 `json:"current_a,omitempty"`
	PowerW   float64 `json:"power_w,omitempty"`
}

type NetIface struct {
	Name     string   `json:"name"`
	MAC      string   `json:"mac,omitempty"`
	Up       bool     `json:"up"`
	MTU      int      `json:"mtu"`
	Addrs    []string `json:"addrs,omitempty"`
	RxBytes  uint64   `json:"rx_bytes"`
	TxBytes  uint64   `json:"tx_bytes"`
	RxRate   float64  `json:"rx_rate"`
	TxRate   float64  `json:"tx_rate"`
	Wireless bool     `json:"wireless,omitempty"`
}

type WifiLink struct {
	Name      string  `json:"name"`
	Quality   float64 `json:"quality"`
	SignalDBm float64 `json:"signal_dbm"`
}

type NetworkInfo struct {
	Ifaces     []NetIface `json:"ifaces"`
	DefaultDev string     `json:"default_dev,omitempty"`
	Gateway    string     `json:"gateway,omitempty"`
	DNS        []string   `json:"dns,omitempty"`
	Wifi       []WifiLink `json:"wifi,omitempty"`
}

type ServiceStatus struct {
	Name    string `json:"name"`
	Scope   string `json:"scope"` // system or user
	Load    string `json:"load,omitempty"`
	Active  string `json:"active"`
	Sub     string `json:"sub"`
	PID     int    `json:"pid,omitempty"`
	Memory  int64  `json:"memory_bytes,omitempty"`
	Purpose string `json:"purpose,omitempty"`
}

var serviceCatalog = []struct {
	unit, scope, purpose string
}{
	{"gh0st.service", "user", "Gh0st OS shell"},
	{"wisputer.service", "system", "wisputer daemon"},
	{"gh0st-store.service", "system", "M5 Store engine"},
	{"gh0st-update-daily.timer", "system", "daily update check"},
	{"ssh.service", "system", "OpenSSH server"},
	{"tailscaled.service", "system", "Tailscale"},
	{"zerodesk-cp0.service", "system", "ZeroDesk (if installed)"},
}

func (c *Collector) defaults() {
	c.defaultsOnce.Do(func() {
		if c.Runner == nil {
			c.Runner = runner.OS{}
		}
		if c.Proc == "" {
			c.Proc = "/proc"
		}
		if c.Sys == "" {
			c.Sys = "/sys"
		}
		if c.Etc == "" {
			c.Etc = "/etc"
		}
		if c.Statfs == nil {
			c.Statfs = statfs
		}
	})
}

// Collect gathers one dashboard snapshot. Missing files are skipped rather
// than failing the whole snapshot.
func (c *Collector) Collect(ctx context.Context) Overview {
	c.defaults()
	now := time.Now()
	ov := Overview{Collected: now.Unix(), Disks: []DiskUsage{}}
	ov.System = c.systemInfo(ctx)
	ov.CPU = c.cpuInfo(now)
	ov.Memory = c.memoryInfo()
	for _, m := range []string{"/", "/boot/firmware"} {
		if st, err := c.Statfs(m); err == nil && st.Total > 0 {
			used := st.Total - st.Free
			// df-style usage: used / (used + avail).
			denom := used + st.Avail
			pct := 0.0
			if denom > 0 {
				pct = math.Round(float64(used)/float64(denom)*1000) / 10
			}
			ov.Disks = append(ov.Disks, DiskUsage{Mount: m, Total: st.Total, Used: used, Avail: st.Avail, UsedPercent: pct})
		}
	}
	ov.Temps = c.temps()
	ov.Batteries = c.batteries()
	ov.Network = c.network(now)
	ov.Services = c.services(ctx)
	return ov
}

func (c *Collector) systemInfo(ctx context.Context) SystemInfo {
	s := SystemInfo{Arch: runtime.GOARCH, Now: time.Now().Unix()}
	if h, err := os.Hostname(); err == nil {
		s.Hostname = h
	}
	if b, err := os.ReadFile(filepath.Join(c.Etc, "os-release")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "PRETTY_NAME=") {
				s.OS = strings.Trim(strings.TrimPrefix(l, "PRETTY_NAME="), `"`)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(c.Proc, "sys/kernel/osrelease")); err == nil {
		s.Kernel = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(filepath.Join(c.Proc, "uptime")); err == nil {
		f := strings.Fields(string(b))
		if len(f) > 0 {
			s.UptimeSec, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	c.mu.Lock()
	cached := c.version
	fresh := time.Since(c.versionAt) < 60*time.Second
	c.mu.Unlock()
	if cached == "" && !fresh {
		cached = c.gh0stVersion(ctx)
	}
	s.Gh0stVersion = cached
	return s
}

func (c *Collector) gh0stVersion(ctx context.Context) string {
	bin := c.Paths.Gh0stBin
	if bin == "" {
		bin = "/usr/bin/gh0st"
	}
	res := c.Runner.Run(ctx, runner.Request{Path: bin, Args: []string{"--version"}, Timeout: 2 * time.Second})
	if res.ExitCode != 0 {
		return ""
	}
	v := strings.TrimSpace(string(res.Stdout))
	if i := strings.IndexByte(v, '\n'); i >= 0 {
		v = v[:i]
	}
	c.mu.Lock()
	c.version, c.versionAt = v, time.Now()
	c.mu.Unlock()
	return v
}

type cpuTimes struct{ busy, total uint64 }

func readCPUTimes(path string) (all cpuTimes, cores []cpuTimes, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return cpuTimes{}, nil, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		var vals []uint64
		for _, x := range f[1:] {
			n, _ := strconv.ParseUint(x, 10, 64)
			vals = append(vals, n)
		}
		// user nice system idle iowait irq softirq steal
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4]
		}
		var total uint64
		for _, v := range vals {
			total += v
		}
		cts := cpuTimes{busy: total - idle, total: total}
		if f[0] == "cpu" {
			all, ok = cts, true
		} else {
			cores = append(cores, cts)
		}
	}
	return all, cores, ok
}

func pctDelta(prev, cur cpuTimes) float64 {
	dt := cur.total - prev.total
	if dt == 0 || cur.total < prev.total {
		return 0
	}
	db := cur.busy - prev.busy
	if cur.busy < prev.busy {
		return 0
	}
	return math.Round(float64(db)/float64(dt)*1000) / 10
}

func (c *Collector) cpuInfo(now time.Time) CPUInfo {
	info := CPUInfo{PerCore: []float64{}}
	cpuinfo, _ := os.ReadFile(filepath.Join(c.Proc, "cpuinfo"))
	for _, l := range strings.Split(string(cpuinfo), "\n") {
		if strings.HasPrefix(l, "Model") || strings.HasPrefix(l, "Hardware") {
			if _, v, ok := strings.Cut(l, ":"); ok {
				info.Model = strings.TrimSpace(v)
				if info.Model != "" && strings.HasPrefix(l, "Model") {
					break
				}
			}
		} else if strings.HasPrefix(l, "processor") {
			info.Cores++
		}
	}
	if b, err := os.ReadFile(filepath.Join(c.Proc, "loadavg")); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 3 {
			info.Load1, _ = strconv.ParseFloat(f[0], 64)
			info.Load5, _ = strconv.ParseFloat(f[1], 64)
			info.Load15, _ = strconv.ParseFloat(f[2], 64)
		}
	}
	all, cores, ok := readCPUTimes(filepath.Join(c.Proc, "stat"))
	if ok {
		c.mu.Lock()
		if c.prevCPU.total > 0 && now.Sub(c.prevAt) < 30*time.Second && len(c.prevCores) == len(cores) {
			info.UsagePercent = pctDelta(c.prevCPU, all)
			for i := range cores {
				info.PerCore = append(info.PerCore, pctDelta(c.prevCores[i], cores[i]))
			}
			c.prevCPU, c.prevCores, c.prevAt = all, cores, now
			c.mu.Unlock()
		} else {
			c.prevCPU, c.prevCores, c.prevAt = all, cores, now
			c.mu.Unlock()
			// First sample: take a short second reading for a real number.
			time.Sleep(70 * time.Millisecond)
			all2, cores2, ok2 := readCPUTimes(filepath.Join(c.Proc, "stat"))
			if ok2 {
				info.UsagePercent = pctDelta(all, all2)
				for i := range cores2 {
					if i < len(cores) {
						info.PerCore = append(info.PerCore, pctDelta(cores[i], cores2[i]))
					}
				}
				c.mu.Lock()
				c.prevCPU, c.prevCores, c.prevAt = all2, cores2, time.Now()
				c.mu.Unlock()
			}
		}
	}
	if len(info.PerCore) == 0 && info.Cores > 0 {
		info.PerCore = make([]float64, info.Cores)
	}
	if info.Cores == 0 {
		info.Cores = len(info.PerCore)
	}
	cpuDir := filepath.Join(c.Sys, "devices/system/cpu/cpu0/cpufreq")
	if b, err := os.ReadFile(filepath.Join(cpuDir, "scaling_governor")); err == nil {
		info.Governor = strings.TrimSpace(string(b))
	}
	for i := 0; i < 16; i++ {
		b, err := os.ReadFile(filepath.Join(c.Sys, "devices/system/cpu", "cpu"+strconv.Itoa(i), "cpufreq/scaling_cur_freq"))
		if err != nil {
			if i == 0 {
				b, err = os.ReadFile(filepath.Join(cpuDir, "scaling_cur_freq"))
			}
			if err != nil {
				break
			}
		}
		kHz, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			break
		}
		info.FreqMHz = append(info.FreqMHz, kHz/1000)
	}
	return info
}

func parseMeminfo(text string) map[string]uint64 {
	out := map[string]uint64{}
	for _, l := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n, _ := strconv.ParseUint(f[0], 10, 64)
		out[k] = n
	}
	return out
}

func (c *Collector) memoryInfo() MemInfo {
	b, _ := os.ReadFile(filepath.Join(c.Proc, "meminfo"))
	m := parseMeminfo(string(b))
	mi := MemInfo{
		TotalKB: m["MemTotal"], AvailableKB: m["MemAvailable"], FreeKB: m["MemFree"],
		BuffersKB: m["Buffers"], CachedKB: m["Cached"], SwapTotalKB: m["SwapTotal"], SwapFreeKB: m["SwapFree"],
	}
	if mi.AvailableKB == 0 {
		mi.AvailableKB = mi.FreeKB + mi.BuffersKB + mi.CachedKB
	}
	if mi.TotalKB > 0 {
		used := mi.TotalKB - minU64(mi.AvailableKB, mi.TotalKB)
		mi.UsedKB = used
		mi.UsedPercent = math.Round(float64(used)/float64(mi.TotalKB)*1000) / 10
	}
	return mi
}

func minU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

func (c *Collector) temps() []Thermal {
	var out []Thermal
	dir := filepath.Join(c.Sys, "class/thermal")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), "thermal_zone") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "temp"))
		if err != nil {
			continue
		}
		milli, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || milli < -50000 || milli > 200000 {
			continue
		}
		zone := e.Name()
		if typ, err := os.ReadFile(filepath.Join(dir, e.Name(), "type")); err == nil && len(strings.TrimSpace(string(typ))) > 0 {
			zone = strings.TrimSpace(string(typ))
		}
		out = append(out, Thermal{Zone: zone, Celsius: float64(milli) / 1000})
	}
	return out
}

func (c *Collector) batteries() []Battery {
	var out []Battery
	dir := filepath.Join(c.Sys, "class/power_supply")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		typ, _ := os.ReadFile(filepath.Join(p, "type"))
		if strings.TrimSpace(string(typ)) != "Battery" {
			continue
		}
		bat := Battery{Name: e.Name()}
		if b, err := os.ReadFile(filepath.Join(p, "status")); err == nil {
			bat.Status = strings.TrimSpace(string(b))
		}
		if b, err := os.ReadFile(filepath.Join(p, "capacity")); err == nil {
			bat.Capacity, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if b, err := os.ReadFile(filepath.Join(p, "voltage_now")); err == nil {
			if n, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil {
				bat.VoltageV = n / 1e6
			}
		}
		if b, err := os.ReadFile(filepath.Join(p, "current_now")); err == nil {
			if n, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil {
				bat.CurrentA = n / 1e6
			}
		}
		bat.PowerW = math.Round(bat.VoltageV*bat.CurrentA*1000) / 1000
		out = append(out, bat)
	}
	return out
}

type netCounters struct{ rx, tx uint64 }

func (c *Collector) network(now time.Time) NetworkInfo {
	ni := NetworkInfo{Ifaces: []NetIface{}, DNS: []string{}}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, in := range ifaces {
			x := NetIface{Name: in.Name, MAC: in.HardwareAddr.String(), Up: in.Flags&net.FlagUp != 0, MTU: in.MTU}
			if addrs, err := in.Addrs(); err == nil {
				for _, a := range addrs {
					x.Addrs = append(x.Addrs, a.String())
				}
			}
			readNetCounters(c.Sys, &x)
			if _, err := os.Stat(filepath.Join(c.Sys, "class/net", in.Name, "wireless")); err == nil {
				x.Wireless = true
			}
			ni.Ifaces = append(ni.Ifaces, x)
		}
	}
	c.mu.Lock()
	if c.prevNet != nil {
		if dt := now.Sub(c.prevNetAt).Seconds(); dt > 0.05 && dt < 30 {
			for i := range ni.Ifaces {
				if p, ok := c.prevNet[ni.Ifaces[i].Name]; ok {
					if ni.Ifaces[i].RxBytes >= p.rx {
						ni.Ifaces[i].RxRate = float64(ni.Ifaces[i].RxBytes-p.rx) / dt
					}
					if ni.Ifaces[i].TxBytes >= p.tx {
						ni.Ifaces[i].TxRate = float64(ni.Ifaces[i].TxBytes-p.tx) / dt
					}
				}
			}
		}
	}
	cur := make(map[string]netCounters, len(ni.Ifaces))
	for _, x := range ni.Ifaces {
		cur[x.Name] = netCounters{x.RxBytes, x.TxBytes}
	}
	c.prevNet, c.prevNetAt = cur, now
	c.mu.Unlock()
	ni.DefaultDev, ni.Gateway = defaultRoute(filepath.Join(c.Proc, "net/route"))
	if b, err := os.ReadFile(filepath.Join(c.Etc, "resolv.conf")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 && f[0] == "nameserver" {
				ni.DNS = append(ni.DNS, f[1])
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(c.Proc, "net/wireless")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(strings.ReplaceAll(l, ":", " "))
			if len(f) >= 4 && f[0] != "Inter-" && f[0] != "face" {
				q, _ := strconv.ParseFloat(f[1], 64)
				lvl, _ := strconv.ParseFloat(f[2], 64)
				ni.Wifi = append(ni.Wifi, WifiLink{Name: f[0], Quality: q, SignalDBm: lvl})
			}
		}
	}
	return ni
}

func readNetCounters(sys string, x *NetIface) {
	base := filepath.Join(sys, "class/net", x.Name, "statistics")
	if b, err := os.ReadFile(filepath.Join(base, "rx_bytes")); err == nil {
		x.RxBytes, _ = strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	}
	if b, err := os.ReadFile(filepath.Join(base, "tx_bytes")); err == nil {
		x.TxBytes, _ = strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	}
}

func defaultRoute(path string) (dev, gw string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	for i, l := range strings.Split(string(b), "\n") {
		if i == 0 {
			continue
		}
		f := strings.Fields(l)
		if len(f) < 4 || f[1] != "00000000" {
			continue
		}
		flags, _ := strconv.ParseUint(f[3], 16, 32)
		if flags&1 == 0 { // RTF_UP
			continue
		}
		gwHex, _ := strconv.ParseUint(f[2], 16, 32)
		ip := net.IPv4(byte(gwHex), byte(gwHex>>8), byte(gwHex>>16), byte(gwHex>>24))
		return f[0], ip.String()
	}
	return "", ""
}

func (c *Collector) services(ctx context.Context) []ServiceStatus {
	c.defaults()
	out := make([]ServiceStatus, 0, len(serviceCatalog))
	// Collect per scope in a single systemctl call to keep forks low.
	byScope := map[string][]string{}
	for _, s := range serviceCatalog {
		byScope[s.scope] = append(byScope[s.scope], s.unit)
	}
	info := map[string]map[string]string{}
	for scope, units := range byScope {
		sc := c.Paths.Systemctl
		if sc == "" {
			sc = "/usr/bin/systemctl"
		}
		args := []string{"show", "--no-pager", "-p", "Id,LoadState,ActiveState,SubState,MainPID,MemoryCurrent"}
		if scope == "user" {
			args = append([]string{"--user"}, args...)
		}
		args = append(args, units...)
		res := c.Runner.Run(ctx, runner.Request{Path: sc, Args: args, Timeout: 4 * time.Second})
		if res.ExitCode != 0 && len(res.Stdout) == 0 {
			continue
		}
		for _, block := range strings.Split(string(res.Stdout), "\n\n") {
			m := map[string]string{}
			for _, l := range strings.Split(block, "\n") {
				k, v, ok := strings.Cut(l, "=")
				if ok {
					m[k] = v
				}
			}
			if id := m["Id"]; id != "" {
				info[id] = m
			}
		}
	}
	for _, s := range serviceCatalog {
		st := ServiceStatus{Name: s.unit, Scope: s.scope, Purpose: s.purpose, Active: "unknown", Load: "not-found"}
		if m, ok := info[s.unit]; ok {
			st.Load = m["LoadState"]
			st.Active = m["ActiveState"]
			st.Sub = m["SubState"]
			st.PID, _ = strconv.Atoi(m["MainPID"])
			if n, err := strconv.ParseInt(m["MemoryCurrent"], 10, 64); err == nil && n > 0 {
				st.Memory = n
			}
		}
		// Optional services are omitted when systemd does not know them.
		if st.Load == "not-found" && s.unit == "zerodesk-cp0.service" {
			continue
		}
		out = append(out, st)
	}
	return out
}
