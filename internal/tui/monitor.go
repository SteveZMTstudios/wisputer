package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wisputer/internal/system"
)

// --- process fetch commands -------------------------------------------------

type procsMsg struct {
	data *system.ProcessSnapshot
	err  error
}

type procsTickMsg struct{}

func fetchProcsCmd(c *Client, lang string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var out system.ProcessSnapshot
		err := c.Get(ctx, "/api/procs", lang, &out)
		return procsMsg{data: &out, err: err}
	}
}

func procsTickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return procsTickMsg{} })
}

// --- processes (htop-like task manager) -------------------------------------

type procSortDef struct {
	key  string
	zh   string
	en   string
	chip string
}

var procSorts = []procSortDef{
	{"cpu", "CPU", "CPU", "CPU"},
	{"mem", "内存", "MEM", "内存|MEM"},
	{"pid", "PID", "PID", "PID"},
	{"name", "名称", "NAME", "名称|NAME"},
	{"user", "用户", "USER", "用户|USER"},
	{"state", "状态", "STATE", "状态|ST"},
}

type processesView struct {
	data    *system.ProcessSnapshot
	err     error
	loading bool
	sel     int
	top     int
	sortIdx int
	filter  filterState
}

func newProcessesView() *processesView { return &processesView{loading: true} }

func (v *processesView) sortDef() procSortDef {
	if v.sortIdx < 0 || v.sortIdx >= len(procSorts) {
		return procSorts[0]
	}
	return procSorts[v.sortIdx]
}

func (v *processesView) sortShort(m *Model) string {
	def := v.sortDef()
	if m.lang == "zh" {
		return def.zh
	}
	return def.en
}

func (v *processesView) rows() []system.ProcessInfo {
	if v.data == nil {
		return nil
	}
	out := make([]system.ProcessInfo, 0, len(v.data.Processes))
	for _, p := range v.data.Processes {
		if !matchesQuery([]string{strconv.Itoa(p.PID), p.User, p.Name, p.Command, p.State}, v.filter.text) {
			continue
		}
		out = append(out, p)
	}
	sortProcesses(out, v.sortDef().key)
	return out
}

func sortProcesses(rows []system.ProcessInfo, key string) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			if !procLess(rows[j], rows[j-1], key) {
				break
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

func procLess(a, b system.ProcessInfo, key string) bool {
	switch key {
	case "mem":
		if a.RSSKB != b.RSSKB {
			return a.RSSKB > b.RSSKB
		}
	case "pid":
		if a.PID != b.PID {
			return a.PID < b.PID
		}
	case "name":
		if !strings.EqualFold(a.Name, b.Name) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	case "user":
		if a.User != b.User {
			return a.User < b.User
		}
	case "state":
		if a.State != b.State {
			return a.State < b.State
		}
	default:
		if a.CPUPercent != b.CPUPercent {
			return a.CPUPercent > b.CPUPercent
		}
	}
	if a.RSSKB != b.RSSKB {
		return a.RSSKB > b.RSSKB
	}
	return a.PID < b.PID
}

func (v *processesView) current() (system.ProcessInfo, bool) {
	rows := v.rows()
	if v.sel < 0 || v.sel >= len(rows) {
		return system.ProcessInfo{}, false
	}
	return rows[v.sel], true
}

func (v *processesView) Title(m *Model) string {
	return m.T("进程 / 任务管理器", "Processes / Task manager")
}
func (v *processesView) Right(m *Model) string {
	if v.data == nil {
		return "procs"
	}
	return fmt.Sprintf("%s · %d", v.sortShort(m), len(v.rows()))
}
func (v *processesView) Init(m *Model) tea.Cmd {
	cmd := fetchProcsCmd(m.client, string(m.lang))
	if m.live {
		return tea.Batch(cmd, procsTickCmd())
	}
	return cmd
}
func (v *processesView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *processesView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case procsMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			oldPID := 0
			if p, ok := v.current(); ok {
				oldPID = p.PID
			}
			v.data = msg.data
			rows := v.rows()
			if oldPID != 0 {
				found := false
				for i, p := range rows {
					if p.PID == oldPID {
						v.sel = i
						found = true
						break
					}
				}
				if !found && v.sel >= len(rows) {
					v.sel = maxInt(0, len(rows)-1)
				}
			}
			if v.sel >= len(rows) {
				v.sel = maxInt(0, len(rows)-1)
			}
		}
		if m.live {
			return true, procsTickCmd()
		}
		return true, nil
	case procsTickMsg:
		if m.live {
			return true, fetchProcsCmd(m.client, string(m.lang))
		}
		return true, nil
	}
	return false, nil
}

func procStateColor(state string) int {
	switch state {
	case "R":
		return cGreen
	case "D", "T", "t":
		return cYellow
	case "Z":
		return cRed
	default:
		return cGrey
	}
}

func procStateLabel(state string) string {
	switch state {
	case "R", "S", "D", "T", "t", "Z", "I":
		if state == "t" {
			return "T"
		}
		return state
	default:
		return clip(state, 1)
	}
}

func (v *processesView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	var rows []row
	summary := fmt.Sprintf("%s %d · %s %d · %s %d · %s %.2f %.2f %.2f · %s %s/%s",
		m.T("进程", "tasks"), v.data.Total, m.T("运行", "run"), v.data.Running,
		m.T("线程", "thr"), v.data.Threads,
		m.T("负载", "load"), v.data.Load1, v.data.Load5, v.data.Load15,
		m.T("内存", "mem"), humanBytes(v.data.MemUsedKB*1024), humanBytes(v.data.MemTotalKB*1024))
	rows = append(rows, textRow(" "+clip(summary, w-2), cGrey, cNone))
	if v.filter.active || v.filter.text != "" {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(v.rows()), w, m.tr))
	}
	header := "   " + pad("PID", 6, false) + "  " + pad(m.T("用户", "USER"), 7, false) +
		" " + pad("CPU%", 5, false) + " " + pad("MEM%", 5, false) + " " + pad("RSS", 6, false) + " S " + m.T("命令", "COMMAND")
	rows = append(rows, textRow(clip(header, w), cGrey, cNone))
	list := v.rows()
	listH := h - len(rows)
	if listH < 1 {
		listH = 1
	}
	if len(list) == 0 {
		rows = append(rows, emptyRows(m.T("没有匹配的进程", "No matching processes"), w, cGrey)...)
		return rows
	}
	v.sel = moveSel(v.sel, 0, len(list))
	v.top = clampScroll(v.sel, v.top, listH, len(list))
	cmdW := w - 37
	if cmdW < 4 {
		cmdW = 4
	}
	for i := v.top; i < len(list) && len(rows) < h; i++ {
		p := list[i]
		sel := i == v.sel
		bg := cNone
		if sel {
			bg = bgSel
		}
		cur := " "
		if sel {
			cur = glyphCursor
		}
		r := row{bg: bg}
		r.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
		r.add(pad(strconv.Itoa(p.PID), 6, false), style{fg: cWhite, bg: bg, bold: sel})
		r.add("  "+pad(p.User, 7, false), style{fg: cGrey, bg: bg})
		cpuCol := cWhite
		if p.CPUPercent >= 50 {
			cpuCol = cYellow
		}
		if p.CPUPercent >= 80 {
			cpuCol = cRed
		}
		r.add(" "+pad(fmt.Sprintf("%.1f", p.CPUPercent), 5, false), style{fg: cpuCol, bg: bg})
		r.add(" "+pad(fmt.Sprintf("%.1f", p.MemPercent), 5, false), style{fg: cWhite, bg: bg})
		r.add(" "+pad(humanBytes(p.RSSKB*1024), 6, false), style{fg: cGrey, bg: bg})
		r.add(" "+procStateLabel(p.State), style{fg: procStateColor(p.State), bg: bg, bold: true})
		r.add(" "+clip(p.Command, cmdW), style{fg: cWhite, bg: bg, bold: sel})
		rows = append(rows, r)
	}
	return rows
}

func (v *processesView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh|Ref"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: v.sortDef().chip, act: func(m *Model) tea.Cmd { return v.cycleSort(m) }},
		{slot: 3, label: m.T("信号|Kill", "Signal|Sig"), style: "danger", act: func(m *Model) tea.Cmd { return v.signalMenu(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }},
	}
}

func (v *processesView) cycleSort(m *Model) tea.Cmd {
	oldPID := 0
	if p, ok := v.current(); ok {
		oldPID = p.PID
	}
	v.sortIdx = (v.sortIdx + 1) % len(procSorts)
	if oldPID != 0 {
		for i, p := range v.rows() {
			if p.PID == oldPID {
				v.sel = i
				break
			}
		}
	}
	v.top = clampScroll(v.sel, v.top, 8, len(v.rows()))
	return m.setFlash(m.T("排序: ", "Sort: ")+v.sortShort(m), cGreen)
}

func (v *processesView) signalMenu(m *Model) tea.Cmd {
	p, ok := v.current()
	if !ok {
		return m.setFlash(m.T("没有可操作的进程", "No process selected"), cYellow)
	}
	return m.push(newMenuView(m, fmt.Sprintf("%s (%d)", p.Name, p.PID), procSignalItems(m, p)))
}

func (v *processesView) menu(m *Model) []menuItem {
	return []menuItem{
		{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{Label: m.T("切换排序", "Cycle sort"), Hint: "s", Action: func(m *Model) tea.Cmd { return v.cycleSort(m) }},
		{Label: m.T("向所选进程发送信号", "Send signal to selected process"), Hint: "k", Action: func(m *Model) tea.Cmd { return v.signalMenu(m) }},
		{Label: m.T("查看进程详情", "Process details"), Hint: "Enter", Action: func(m *Model) tea.Cmd { return v.openDetail(m) }},
		{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
		{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	}
}

func (v *processesView) openDetail(m *Model) tea.Cmd {
	p, ok := v.current()
	if !ok {
		return nil
	}
	return m.push(newProcDetailView(p))
}

func (v *processesView) Typing() bool { return v.filter.active }
func (v *processesView) Footer(m *Model) [][2]string {
	return [][2]string{{"Enter", m.T("完成", "done")}, {"4", m.T("返回", "back")}}
}
func (v *processesView) Back(m *Model) (bool, tea.Cmd) {
	if v.filter.active || v.filter.text != "" {
		v.filter.active, v.filter.text = false, ""
		v.sel, v.top = 0, 0
		return true, nil
	}
	return false, nil
}
func (v *processesView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if v.filter.active {
		return filterStateKey(&v.filter, m, k, &v.sel, &v.top, len(v.rows()))
	}
	switch {
	case isUp(k):
		v.sel = moveSel(v.sel, -1, len(v.rows()))
		return true, nil
	case isDown(k):
		v.sel = moveSel(v.sel, 1, len(v.rows()))
		return true, nil
	case isPgUp(k):
		v.sel = moveSel(v.sel, -8, len(v.rows()))
		return true, nil
	case isPgDn(k):
		v.sel = moveSel(v.sel, 8, len(v.rows()))
		return true, nil
	case k == "/":
		v.filter.active = true
		return true, nil
	case k == "s":
		return true, v.cycleSort(m)
	case k == "k":
		return true, v.signalMenu(m)
	case k == "r":
		return true, v.Refresh(m)
	case isOK(k):
		return true, v.openDetail(m)
	}
	return false, nil
}

func procSignalItems(m *Model, p system.ProcessInfo) []menuItem {
	defs := []struct {
		key, hint, name, zh, en string
	}{
		{"term", "t", "TERM", "结束（SIGTERM，允许清理）", "Terminate (SIGTERM, graceful)"},
		{"kill", "k", "KILL", "强制结束（SIGKILL）", "Force kill (SIGKILL)"},
		{"hup", "h", "HUP", "挂起重载（SIGHUP）", "Hang up / reload (SIGHUP)"},
		{"int", "i", "INT", "中断（SIGINT）", "Interrupt (SIGINT)"},
		{"stop", "s", "STOP", "暂停（SIGSTOP）", "Stop (SIGSTOP)"},
		{"cont", "o", "CONT", "继续（SIGCONT）", "Continue (SIGCONT)"},
	}
	items := make([]menuItem, 0, len(defs))
	for _, d := range defs {
		key, hint, sig, zh, en := d.key, d.hint, d.name, d.zh, d.en
		items = append(items, menuItem{
			Label: m.T(zh, en), Hint: hint,
			Action: func(m *Model) tea.Cmd { return procConfirmSignal(m, p, key, sig, zh, en) },
		})
	}
	return items
}

func procConfirmSignal(m *Model, p system.ProcessInfo, key, sig, zh, en string) tea.Cmd {
	text := m.Tf("向 PID %d（%s）发送 SIG%s（%s）？只能操作运行用户自己的进程；进程可能立即退出，未保存的数据可能丢失。",
		"PID %d (%s): send SIG%s (%s)? Only the current user's own processes can be signalled; the process may exit and unsaved work may be lost.",
		p.PID, p.Name, sig, m.T(zh, en))
	pa := &pendingAction{
		Path: fmt.Sprintf("/api/procs/%d/signal", p.PID),
		Body: map[string]any{"signal": key},
	}
	return m.push(newConfirmView(m.T("发送信号？", "Send signal?"), text, func(m *Model) tea.Cmd {
		return m.runAction(pa)
	}))
}

// --- process detail ---------------------------------------------------------

type procDetailView struct {
	pid     int
	proc    *system.ProcessInfo
	err     error
	loading bool
	scroll  int
}

func newProcDetailView(p system.ProcessInfo) *procDetailView {
	cp := p
	return &procDetailView{pid: p.PID, proc: &cp}
}
func (v *procDetailView) Title(m *Model) string { return fmt.Sprintf("PID %d", v.pid) }
func (v *procDetailView) Right(m *Model) string { return "process" }
func (v *procDetailView) Init(m *Model) tea.Cmd { return nil }
func (v *procDetailView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return fetchProcsCmd(m.client, string(m.lang))
}
func (v *procDetailView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if pm, ok := msg.(procsMsg); ok {
		v.loading = false
		v.err = pm.err
		if pm.err == nil && pm.data != nil {
			found := false
			for i := range pm.data.Processes {
				if pm.data.Processes[i].PID == v.pid {
					cp := pm.data.Processes[i]
					v.proc = &cp
					found = true
					break
				}
			}
			if !found {
				v.err = fmt.Errorf("%s", m.Tf("进程 %d 已退出", "process %d has exited", v.pid))
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *procDetailView) Body(m *Model, w, h int) []row {
	if v.proc == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	p := v.proc
	state := procStateLabel(p.State) + " · " + system.FormatProcessState(p.State)
	started := "-"
	if p.Started > 0 {
		started = time.Unix(p.Started, 0).Format("2006-01-02 15:04:05")
	}
	pairs := [][2]string{
		{"PID", strconv.Itoa(p.PID)},
		{m.T("父进程", "Parent PID"), strconv.Itoa(p.PPID)},
		{m.T("用户", "User"), fmt.Sprintf("%s (%d)", p.User, p.UID)},
		{m.T("状态", "State"), state},
		{"CPU / MEM", fmt.Sprintf("%.1f%% · %.1f%%", p.CPUPercent, p.MemPercent)},
		{"RSS", humanBytes(p.RSSKB * 1024)},
		{m.T("线程", "Threads"), strconv.Itoa(p.Threads)},
		{"Nice", strconv.Itoa(p.Nice)},
		{m.T("启动时间", "Started"), started},
		{m.T("名称", "Name"), p.Name},
		{m.T("命令行", "Command"), p.Command},
	}
	rows := kvRows(m, pairs, w, 10)
	if v.err != nil {
		rows = append(rows, row{bg: cNone})
		rows = append(rows, errorRows(m, v.err, w)...)
	}
	if v.scroll > len(rows)-h {
		v.scroll = maxInt(0, len(rows)-h)
	}
	if v.scroll < 0 {
		v.scroll = 0
	}
	end := v.scroll + h
	if end > len(rows) {
		end = len(rows)
	}
	return rows[v.scroll:end]
}
func (v *procDetailView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh|Ref"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("信号|Kill", "Signal|Sig"), style: "danger", act: func(m *Model) tea.Cmd { return v.signalMenu(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }},
	}
}
func (v *procDetailView) signalMenu(m *Model) tea.Cmd {
	if v.proc == nil {
		return nil
	}
	return m.push(newMenuView(m, fmt.Sprintf("%s (%d)", v.proc.Name, v.proc.PID), procSignalItems(m, *v.proc)))
}
func (v *procDetailView) menu(m *Model) []menuItem {
	return []menuItem{
		{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{Label: m.T("发送信号", "Send signal"), Hint: "k", Action: func(m *Model) tea.Cmd { return v.signalMenu(m) }},
		{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	}
}
func (v *procDetailView) Typing() bool                { return false }
func (v *procDetailView) Footer(m *Model) [][2]string { return nil }
func (v *procDetailView) Back(m *Model) (bool, tea.Cmd) {
	return false, nil
}
func (v *procDetailView) Keys(m *Model, k string) (bool, tea.Cmd) {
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
	case k == "k":
		return true, v.signalMenu(m)
	default:
		return false, nil
	}
	return true, nil
}
