package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
)

// --- overview ----------------------------------------------------------------

type overviewView struct {
	data    *apiSystem
	err     error
	loading bool
	scroll  int
}

func newOverviewView() *overviewView          { return &overviewView{loading: true} }
func (v *overviewView) Title(m *Model) string { return m.T("仪表盘", "Dashboard") }
func (v *overviewView) Right(m *Model) string {
	if v.data != nil {
		return v.data.Hostname
	}
	return "overview"
}
func (v *overviewView) Init(m *Model) tea.Cmd { return fetchSystemCmd(m.client, string(m.lang)) }
func (v *overviewView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *overviewView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case sysMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
		}
		return true, nil
	}
	return false, nil
}
func (v *overviewView) pairs(m *Model) [][2]string {
	d := v.data
	if d == nil {
		return nil
	}
	o := d.Overview
	pairs := [][2]string{
		{m.T("主机", "Host"), fmt.Sprintf("%s · %s", o.System.Hostname, defaultStr(o.System.OS, "-"))},
		{m.T("内核", "Kernel"), fmt.Sprintf("%s · %s · up %s", defaultStr(o.System.Kernel, "-"), o.System.Arch, humanUptimeTUI(o.System.UptimeSec))},
		{"Gh0st OS", defaultStr(o.System.Gh0stVersion, "-")},
		{"CPU", fmt.Sprintf("%.1f%% · %d %s · load %.2f %.2f %.2f", o.CPU.UsagePercent, o.CPU.Cores, m.T("核", "cores"), o.CPU.Load1, o.CPU.Load5, o.CPU.Load15)},
		{m.T("内存", "Memory"), fmt.Sprintf("%s / %s (%.1f%%) · swap %s / %s", humanBytes(o.Memory.UsedKB*1024), humanBytes(o.Memory.TotalKB*1024), o.Memory.UsedPercent, humanBytes((o.Memory.SwapTotalKB-o.Memory.SwapFreeKB)*1024), humanBytes(o.Memory.SwapTotalKB*1024))},
	}
	for _, dk := range o.Disks {
		pairs = append(pairs, [2]string{m.T("存储 ", "Disk ") + dk.Mount, fmt.Sprintf("%s / %s (%.1f%%) · %s %s", humanBytes(dk.Used), humanBytes(dk.Total), dk.UsedPercent, m.T("可用", "avail"), humanBytes(dk.Avail))})
	}
	for _, t := range o.Temps {
		pairs = append(pairs, [2]string{m.T("温度 ", "Temp "), fmt.Sprintf("%s %.1f°C", t.Zone, t.Celsius)})
	}
	for _, b := range o.Batteries {
		pairs = append(pairs, [2]string{m.T("电池", "Battery"), fmt.Sprintf("%d%% · %s%s", b.Capacity, b.Status, powerSuffix(b.PowerW))})
	}
	for _, n := range o.Network.Ifaces {
		if !n.Up {
			continue
		}
		var addrs []string
		for _, a := range n.Addrs {
			addrs = append(addrs, a)
		}
		tag := ""
		if n.Name == o.Network.DefaultDev {
			tag = m.T(" · 默认", " · default")
		}
		pairs = append(pairs, [2]string{"Net " + n.Name, strings.Join(addrs, ", ") + tag})
	}
	if o.Network.Gateway != "" {
		pairs = append(pairs, [2]string{m.T("网关", "Gateway"), o.Network.Gateway})
	}
	if len(o.Services) > 0 {
		var svc []string
		for _, s := range o.Services {
			mark := "○"
			if s.Active == "active" {
				mark = "●"
			}
			name := strings.TrimSuffix(strings.TrimSuffix(s.Name, ".service"), ".timer")
			svc = append(svc, mark+" "+name)
		}
		pairs = append(pairs, [2]string{m.T("服务", "Services"), strings.Join(svc, "  ")})
	}
	if !d.Gh0stOS {
		pairs = append(pairs, [2]string{m.T("平台", "Platform"), m.T("原厂 Cardputer Zero 系统（APPLaunch）", "Stock Cardputer Zero system (APPLaunch)")})
	}
	if d.Gh0stOS {
		upd := fmt.Sprintf("%s · %s · %d %s", d.UpdateText, d.Update.Channel, len(d.Update.Packages), m.T("个更新", "updates"))
		pairs = append(pairs, [2]string{m.T("更新", "Updates"), upd})
		if d.Progress != nil {
			pct := "-"
			if d.Progress.Percent != nil {
				pct = fmt.Sprintf("%d%%", *d.Progress.Percent)
			}
			pairs = append(pairs, [2]string{m.T("进度", "Progress"), fmt.Sprintf("%s %s %s", d.Progress.Phase, d.Progress.Item, pct)})
		}
	}
	return pairs
}

func powerSuffix(w float64) string {
	if w == 0 {
		return ""
	}
	return fmt.Sprintf(" · %.2f W", w)
}

func (v *overviewView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	rows := kvRows(m, v.pairs(m), w, 10)
	if v.scroll > len(rows)-h {
		v.scroll = maxInt(0, len(rows)-h)
	}
	if v.scroll < 0 {
		v.scroll = 0
	}
	if v.scroll > len(rows) {
		v.scroll = len(rows)
	}
	end := v.scroll + h
	if end > len(rows) {
		end = len(rows)
	}
	out := append([]row(nil), rows[v.scroll:end]...)
	if v.err != nil {
		out = append(out, errorRows(m, v.err, w)...)
	}
	return out
}
func (v *overviewView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, m.T("仪表盘", "Dashboard"), []menuItem{
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("应用", "Apps"), Action: func(m *Model) tea.Cmd { return m.push(newAppsView()) }},
				{Label: m.T("日志", "Logs"), Action: func(m *Model) tea.Cmd { return m.push(newLogsView()) }},
				{Label: m.T("关于", "About"), Action: func(m *Model) tea.Cmd { return m.push(newAboutView()) }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *overviewView) Typing() bool                  { return false }
func (v *overviewView) Footer(m *Model) [][2]string   { return nil }
func (v *overviewView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *overviewView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case isUp(k):
		v.scroll--
	case isDown(k):
		v.scroll++
	case isPgUp(k):
		v.scroll -= 8
	case isPgDn(k):
		v.scroll += 8
	case k == "r":
		return true, v.Refresh(m)
	default:
		return false, nil
	}
	return true, nil
}
