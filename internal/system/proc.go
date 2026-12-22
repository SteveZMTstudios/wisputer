package system

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Signal numbers used by the process manager (Linux arm64/x86-64).
const (
	SignalHup  = 1
	SignalInt  = 2
	SignalKill = 9
	SignalTerm = 15
	SignalCont = 18
	SignalStop = 19
)

// ProcessInfo is one task-manager row read from procfs.
type ProcessInfo struct {
	PID        int     `json:"pid"`
	PPID       int     `json:"ppid"`
	UID        int     `json:"uid"`
	User       string  `json:"user"`
	State      string  `json:"state"`
	Nice       int     `json:"nice"`
	Threads    int     `json:"threads"`
	CPUPercent float64 `json:"cpu_percent"`
	MemPercent float64 `json:"mem_percent"`
	RSSKB      int64   `json:"rss_kb"`
	Command    string  `json:"command"`
	Name       string  `json:"name"`
	Started    int64   `json:"started,omitempty"`
}

// ProcessSnapshot is the task-manager payload.
type ProcessSnapshot struct {
	Processes  []ProcessInfo `json:"processes"`
	Total      int           `json:"total"`
	Running    int           `json:"running"`
	Sleeping   int           `json:"sleeping"`
	Stopped    int           `json:"stopped"`
	Zombies    int           `json:"zombies"`
	Threads    int           `json:"threads"`
	Load1      float64       `json:"load1"`
	Load5      float64       `json:"load5"`
	Load15     float64       `json:"load15"`
	MemTotalKB uint64        `json:"mem_total_kb"`
	MemUsedKB  uint64        `json:"mem_used_kb"`
	MemPercent float64       `json:"mem_percent"`
	Collected  int64         `json:"collected"`
}

const procClockTicks = 100.0

// Processes reads /proc into a task-manager snapshot. CPU percentages are
// deltas from the previous call when one is available, falling back to the
// process lifetime average on the first sample.
func (c *Collector) Processes() ProcessSnapshot {
	c.defaults()
	now := time.Now()
	snap := ProcessSnapshot{Collected: now.Unix(), Processes: []ProcessInfo{}}
	uptime := readUptime(filepath.Join(c.Proc, "uptime"))
	if b, err := os.ReadFile(filepath.Join(c.Proc, "loadavg")); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 3 {
			snap.Load1, _ = strconv.ParseFloat(f[0], 64)
			snap.Load5, _ = strconv.ParseFloat(f[1], 64)
			snap.Load15, _ = strconv.ParseFloat(f[2], 64)
		}
	}
	mem := parseMeminfoText(readFileString(filepath.Join(c.Proc, "meminfo")))
	snap.MemTotalKB = mem["MemTotal"]
	avail := mem["MemAvailable"]
	if avail == 0 {
		avail = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	if snap.MemTotalKB > 0 {
		if avail > snap.MemTotalKB {
			avail = snap.MemTotalKB
		}
		snap.MemUsedKB = snap.MemTotalKB - avail
		snap.MemPercent = round1(float64(snap.MemUsedKB) / float64(snap.MemTotalKB) * 100)
	}

	entries, err := os.ReadDir(c.Proc)
	if err != nil {
		return snap
	}
	users := loadUsers(c.Etc)
	boot := now.Add(-time.Duration(uptime * float64(time.Second)))
	procs := make([]ProcessInfo, 0, 64)
	ticks := make(map[int]uint64, 64)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		info, ok := readProcess(c.Proc, pid, users)
		if !ok {
			continue
		}
		if uptime > 0 && len(info.raw) > 0 {
			// Started is derived from starttime (field 22) and boot time.
			startTicks, _ := strconv.ParseUint(info.raw[19], 10, 64)
			info.ProcessInfo.Started = boot.Unix() + int64(startTicks/procClockTicks)
		}
		procs = append(procs, info.ProcessInfo)
		ticks[pid] = info.ticks
	}

	c.procMu.Lock()
	prev := c.procPrev
	prevAt := c.procPrevAt
	dt := now.Sub(prevAt).Seconds()
	for i := range procs {
		p := &procs[i]
		t := float64(ticks[p.PID])
		switch {
		case prev != nil && dt > 0.05:
			if pt, ok := prev[p.PID]; ok && t >= float64(pt) {
				p.CPUPercent = (t - float64(pt)) / (dt * procClockTicks) * 100
			} else {
				p.CPUPercent = lifetimeCPU(t, uptime)
			}
		default:
			p.CPUPercent = lifetimeCPU(t, uptime)
		}
		p.CPUPercent = round1(math.Max(0, p.CPUPercent))
		if snap.MemTotalKB > 0 {
			p.MemPercent = round1(float64(p.RSSKB) / float64(snap.MemTotalKB) * 100)
		}
	}
	c.procPrev = ticks
	c.procPrevAt = now
	c.procMu.Unlock()

	// Sorting in the collector keeps API consumers and default views stable.
	sort.Slice(procs, func(i, j int) bool {
		if procs[i].CPUPercent != procs[j].CPUPercent {
			return procs[i].CPUPercent > procs[j].CPUPercent
		}
		if procs[i].RSSKB != procs[j].RSSKB {
			return procs[i].RSSKB > procs[j].RSSKB
		}
		return procs[i].PID < procs[j].PID
	})
	for _, p := range procs {
		snap.Total++
		snap.Threads += p.Threads
		switch p.State {
		case "R":
			snap.Running++
		case "S", "D", "I":
			snap.Sleeping++
		case "T", "t":
			snap.Stopped++
		case "Z":
			snap.Zombies++
		}
	}
	snap.Processes = procs
	return snap
}

func lifetimeCPU(ticks float64, uptime float64) float64 {
	if uptime <= 0 {
		return 0
	}
	return ticks / procClockTicks / uptime * 100
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func readUptime(path string) float64 {
	f := strings.Fields(readFileString(path))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

func readFileString(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

type procRead struct {
	ProcessInfo
	// raw holds the stat fields after comm; index 19 is starttime.
	raw   []string
	ticks uint64
}

func readProcess(procRoot string, pid int, users map[int]string) (procRead, bool) {
	dir := filepath.Join(procRoot, strconv.Itoa(pid))
	stat, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return procRead{}, false
	}
	name, fields, ok := parseProcStat(string(stat))
	if !ok {
		return procRead{}, false
	}
	out := procRead{ProcessInfo: ProcessInfo{PID: pid, Name: name, State: fields[0], UID: -1}, raw: fields}
	out.PPID, _ = strconv.Atoi(fields[1])
	u, _ := strconv.ParseUint(fields[11], 10, 64)
	s, _ := strconv.ParseUint(fields[12], 10, 64)
	out.ticks = u + s
	out.Nice, _ = strconv.Atoi(fields[16])
	out.Threads, _ = strconv.Atoi(fields[17])
	rssPages, _ := strconv.ParseInt(fields[21], 10, 64)
	if rssPages > 0 {
		out.RSSKB = rssPages * int64(os.Getpagesize()) / 1024
	}

	status := readFileString(filepath.Join(dir, "status"))
	uid, rssKB, threads := parseProcStatus(status)
	if uid >= 0 {
		out.UID = uid
	}
	if rssKB > 0 {
		out.RSSKB = rssKB
	}
	if threads > 0 {
		out.Threads = threads
	}
	out.User = users[out.UID]
	if out.User == "" {
		if out.UID >= 0 {
			out.User = strconv.Itoa(out.UID)
		} else {
			out.User = "?"
		}
	}

	cmd := readFileString(filepath.Join(dir, "cmdline"))
	if cmd != "" {
		parts := strings.Split(strings.TrimRight(cmd, "\x00"), "\x00")
		for i, part := range parts {
			parts[i] = cleanProcText(part, 300)
		}
		out.Command = cleanProcText(strings.Join(parts, " "), 512)
	}
	if out.Command == "" {
		out.Command = "[" + name + "]"
	}
	return out, true
}

// parseProcStat splits `/proc/<pid>/stat`; comm may contain spaces and
// parentheses, so the closing parenthesis is found from the right.
func parseProcStat(line string) (string, []string, bool) {
	open := strings.IndexByte(line, '(')
	closeIdx := strings.LastIndexByte(line, ')')
	if open < 0 || closeIdx <= open || closeIdx+2 >= len(line) {
		return "", nil, false
	}
	comm := line[open+1 : closeIdx]
	fields := strings.Fields(line[closeIdx+2:])
	if len(fields) < 22 {
		return "", nil, false
	}
	return comm, fields, true
}

func parseProcStatus(s string) (uid int, rssKB int64, threads int) {
	uid = -1
	for _, line := range strings.Split(s, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(val)
		switch key {
		case "Uid":
			if len(f) >= 2 {
				if n, err := strconv.Atoi(f[1]); err == nil {
					uid = n
				}
			} else if len(f) == 1 {
				if n, err := strconv.Atoi(f[0]); err == nil {
					uid = n
				}
			}
		case "VmRSS":
			if len(f) >= 1 {
				if n, err := strconv.ParseInt(f[0], 10, 64); err == nil {
					rssKB = n
				}
			}
		case "Threads":
			if len(f) >= 1 {
				threads, _ = strconv.Atoi(f[0])
			}
		}
	}
	return uid, rssKB, threads
}

func parseMeminfoText(text string) map[string]uint64 {
	out := map[string]uint64{}
	for _, line := range strings.Split(text, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(val)
		if len(f) == 0 {
			continue
		}
		n, _ := strconv.ParseUint(f[0], 10, 64)
		out[key] = n
	}
	return out
}

func loadUsers(etc string) map[int]string {
	users := map[int]string{}
	b, err := os.ReadFile(filepath.Join(etc, "passwd"))
	if err != nil {
		return users
	}
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.Split(line, ":")
		if len(parts) < 3 || parts[0] == "" {
			continue
		}
		uid, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}
		users[uid] = parts[0]
	}
	return users
}

func cleanProcText(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		if b.Len() >= max {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// CurrentUID returns the daemon's effective UID (-1 on Windows).
func CurrentUID() int { return os.Geteuid() }

// FormatProcessState returns a short localized-ish label for a proc state.
func FormatProcessState(state string) string {
	switch state {
	case "R":
		return "running"
	case "S":
		return "sleeping"
	case "D":
		return "disk-sleep"
	case "T", "t":
		return "stopped"
	case "Z":
		return "zombie"
	case "I":
		return "idle"
	default:
		return fmt.Sprintf("state %q", state)
	}
}
