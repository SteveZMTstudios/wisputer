package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"wisputer/internal/gh0st"
)

// --- logs --------------------------------------------------------------------

type logsView struct {
	data    *gh0st.LogBatch
	err     error
	loading bool
	source  string
	lines   int
	scroll  int
	hscroll int
	lastW   int
}

func newLogsView() *logsView { return &logsView{loading: true, source: "user", lines: 200} }
func (v *logsView) Title(m *Model) string {
	switch v.source {
	case "system":
		return m.T("系统日志", "System journal")
	case "dmesg":
		return m.T("内核日志", "Kernel log")
	}
	return m.T("用户日志", "User journal")
}
func (v *logsView) Right(m *Model) string {
	if v.data != nil {
		s := fmt.Sprintf("%d", len(v.data.Lines))
		if v.hscroll > 0 {
			s += fmt.Sprintf(" · x%d", v.hscroll)
		}
		return s
	}
	return v.source
}
func (v *logsView) Init(m *Model) tea.Cmd {
	return fetchLogsCmd(m.client, string(m.lang), v.source, v.lines)
}
func (v *logsView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *logsView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case logsMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
			v.scroll = maxInt(0, len(v.data.Lines)-6)
		}
		return true, nil
	}
	return false, nil
}
func (v *logsView) switchSource(m *Model) tea.Cmd {
	switch v.source {
	case "user":
		v.source = "system"
	case "system":
		v.source = "dmesg"
	default:
		v.source = "user"
	}
	v.hscroll = 0
	return v.Refresh(m)
}

func (v *logsView) maxLineWidth() int {
	if v.data == nil {
		return 0
	}
	maxW := 0
	for _, l := range v.data.Lines {
		if w := textWidth(l); w > maxW {
			maxW = w
		}
	}
	return maxW
}

// PanX pans the log lines horizontally by delta display cells. It reports
// whether the offset changed; at column zero a left press returns false so the
// caller can treat it as Back.
func (v *logsView) PanX(delta int) bool {
	if v.data == nil || v.lastW <= 1 {
		return false
	}
	maxX := v.maxLineWidth() - (v.lastW - 1)
	if maxX < 0 {
		maxX = 0
	}
	next := v.hscroll + delta
	if next < 0 {
		next = 0
	}
	if next > maxX {
		next = maxX
	}
	if next == v.hscroll {
		return false
	}
	v.hscroll = next
	return true
}
func (v *logsView) Body(m *Model, w, h int) []row {
	v.lastW = w
	if v.err != nil && v.data == nil {
		return errorRows(m, v.err, w)
	}
	if v.data == nil {
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	if v.data.Denied {
		msg := v.data.Message
		if v.source == "system" {
			msg = m.T("系统日志不可读。将设备用户加入 systemd-journal 组，或按 6 查看用户日志。", "System journal is unavailable. Add the device user to the systemd-journal group, or press 6 for the user journal.")
		}
		return emptyRows(msg, w, cYellow)
	}
	lines := v.data.Lines
	if len(lines) == 0 {
		msg := v.data.Message
		if msg == "" {
			msg = m.T("（没有日志）", "(no log lines)")
		}
		return emptyRows(msg, w, cGrey)
	}
	maxScroll := len(lines) - h
	if maxScroll < 0 {
		maxScroll = 0
	}
	if v.scroll > maxScroll {
		v.scroll = maxScroll
	}
	if v.scroll < 0 {
		v.scroll = 0
	}
	if maxX := v.maxLineWidth() - (w - 1); maxX > 0 {
		if v.hscroll > maxX {
			v.hscroll = maxX
		}
	} else {
		v.hscroll = 0
	}
	rows := make([]row, 0, h)
	end := v.scroll + h
	if end > len(lines) {
		end = len(lines)
	}
	for _, l := range lines[v.scroll:end] {
		rows = append(rows, textRow(" "+sliceWidth(l, v.hscroll, w-1), cWhite, cNone))
	}
	return rows
}
func (v *logsView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh|Ref"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("来源|源", "Source|Src"), act: func(m *Model) tea.Cmd { return v.switchSource(m) }},
		{slot: 3, label: m.T("右移|右", "Right|R"), act: func(m *Model) tea.Cmd { v.PanX(12); return nil }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("切换 用户 / 系统 / 内核日志", "Switch user / system / kernel log"), Hint: "s", Action: func(m *Model) tea.Cmd { return v.switchSource(m) }},
				{Label: m.T("向左滚动 (z / ←)", "Pan left (z / ←)"), Action: func(m *Model) tea.Cmd { v.PanX(-12); return nil }},
				{Label: m.T("向右滚动 (c / →)", "Pan right (c / →)"), Action: func(m *Model) tea.Cmd { v.PanX(12); return nil }},
				{Label: m.T("回到行首 (b)", "Back to line start (b)"), Hint: "b", Action: func(m *Model) tea.Cmd { v.hscroll = 0; return nil }},
				{Label: m.T("回到顶部 (g)", "Back to top (g)"), Hint: "g", Action: func(m *Model) tea.Cmd { v.scroll = 0; return nil }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *logsView) Typing() bool                  { return false }
func (v *logsView) Footer(m *Model) [][2]string   { return nil }
func (v *logsView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *logsView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case isUp(k):
		v.scroll--
		return true, nil
	case isDown(k):
		v.scroll++
		return true, nil
	case isPgUp(k):
		v.scroll -= 8
		return true, nil
	case isPgDn(k):
		v.scroll += 8
		return true, nil
	case k == "home":
		v.scroll = 0
		return true, nil
	case k == "end":
		v.scroll = 1 << 30
		return true, nil
	case k == "s":
		return true, v.switchSource(m)
	case k == "z" || k == "Z":
		v.PanX(-4)
		return true, nil
	case k == "c" || k == "C":
		v.PanX(4)
		return true, nil
	case k == "b":
		v.hscroll = 0
		return true, nil
	case k == "g":
		v.scroll = 0
		return true, nil
	case k == "r":
		return true, v.Refresh(m)
	}
	return false, nil
}
