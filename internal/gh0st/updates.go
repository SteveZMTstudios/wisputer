package gh0st

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"wisputer/internal/i18n"
)

// UpdatePackage is one line of /var/lib/gh0st/update/state "pkg\t...".
type UpdatePackage struct {
	Name    string `json:"name"`
	From    string `json:"from"`
	To      string `json:"to"`
	Size    int64  `json:"size"`
	Group   string `json:"group"`   // gh0st, security, system
	Restart string `json:"restart"` // -, shell, device
	Summary string `json:"summary"`
}

// UnusedPackage is one "unused\t..." line.
type UnusedPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Size    int64  `json:"size"`
	Summary string `json:"summary"`
}

// UpdateState mirrors gh0st_core::update::State (the fields wisputer shows).
type UpdateState struct {
	Checked        int64           `json:"checked"`
	Outcome        string          `json:"outcome"`
	Why            string          `json:"why"`
	Channel        string          `json:"channel"`
	Held           int             `json:"held"`
	Grow           int64           `json:"grow"`
	Installed      int64           `json:"installed"`
	InstalledCount int             `json:"installed_count"`
	Restart        string          `json:"restart"`
	Skipped        []string        `json:"skipped,omitempty"`
	Packages       []UpdatePackage `json:"packages"`
	Unused         []UnusedPackage `json:"unused"`
}

// NeedsRestart reports whether the state asks for a device or shell restart.
func (s UpdateState) NeedsRestart() bool { return s.Restart == "device" || s.Restart == "shell" }

// ParseUpdateState parses the update engine state file.
func ParseUpdateState(text string) UpdateState {
	s := UpdateState{Packages: []UpdatePackage{}, Unused: []UnusedPackage{}}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, "pkg\t") {
			f := strings.Split(line, "\t")
			if len(f) >= 8 {
				size, _ := strconv.ParseInt(f[4], 10, 64)
				s.Packages = append(s.Packages, UpdatePackage{
					Name: f[1], From: f[2], To: f[3], Size: size, Group: f[5], Restart: f[6],
					Summary: strings.Join(f[7:], " "),
				})
			}
			continue
		}
		if strings.HasPrefix(line, "unused\t") {
			f := strings.Split(line, "\t")
			if len(f) >= 5 {
				size, _ := strconv.ParseInt(f[3], 10, 64)
				s.Unused = append(s.Unused, UnusedPackage{
					Name: f[1], Version: f[2], Size: size, Summary: strings.Join(f[4:], " "),
				})
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "checked":
			s.Checked, _ = strconv.ParseInt(v, 10, 64)
		case "outcome":
			s.Outcome = v
		case "why":
			s.Why = v
		case "channel":
			s.Channel = v
		case "held":
			s.Held, _ = strconv.Atoi(v)
		case "grow":
			s.Grow, _ = strconv.ParseInt(v, 10, 64)
		case "installed":
			s.Installed, _ = strconv.ParseInt(v, 10, 64)
		case "installed_count":
			s.InstalledCount, _ = strconv.Atoi(v)
		case "restart":
			if v == "" {
				v = "-"
			}
			s.Restart = v
		case "skipped":
			s.Skipped = strings.Fields(v)
		}
	}
	return s
}

// LoadUpdateState reads /var/lib/gh0st/update/state; missing yields a zero state.
func LoadUpdateState(p Paths) UpdateState {
	data, err := os.ReadFile(filepath.Join(p.UpdateDir, "state"))
	if err != nil {
		return UpdateState{Packages: []UpdatePackage{}, Unused: []UnusedPackage{}, Restart: "-"}
	}
	s := ParseUpdateState(string(data))
	if s.Restart == "" {
		s.Restart = "-"
	}
	return s
}

// UpdateProgress reads the update engine progress line, if any.
func UpdateProgress(p Paths) *Progress {
	data, err := os.ReadFile(filepath.Join(p.UpdateRun, "progress"))
	if err != nil {
		return nil
	}
	return ParseProgress(string(data))
}

// UpdateOutcomeTextFor maps the update engine's outcome words to explanations.
func UpdateOutcomeTextFor(word, why string, lang i18n.Lang) string {
	tr := i18n.New(lang)
	var msg string
	switch word {
	case "", "none":
		msg = tr.T("从未检查", "never checked")
	case "ok":
		msg = tr.T("正常", "ok")
	case "offline":
		msg = tr.T("网络离线", "network is offline")
	case "clock":
		msg = tr.T("时钟不正确", "the clock is wrong")
	case "space":
		msg = tr.T("磁盘空间不足", "not enough disk space")
	case "battery":
		msg = tr.T("电量低于 30% 且未充电", "battery is less than 30% and not charging")
	case "battery-kernel", "batterykernel":
		msg = tr.T("内核更新需要至少 30% 电量或连接充电器", "kernel update needs 30% battery or charger")
	case "locked":
		msg = tr.T("另一个更新或安装任务正在运行", "another update or install is running")
	default:
		msg = word
	}
	if why != "" {
		msg += ": " + why
	}
	return msg
}

// UpdateOutcomeText returns the English update outcome explanation.
func UpdateOutcomeText(word, why string) string { return UpdateOutcomeTextFor(word, why, i18n.EN) }
