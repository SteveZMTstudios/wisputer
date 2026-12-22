package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"wisputer/internal/i18n"
)

// --- root navigation ---------------------------------------------------------

type sectionKind int

const (
	secOverview sectionKind = iota
	secProcesses
	secApps
	secStore
	secPackages
	secLogs
	secAbout
)

var sections = []sectionKind{secOverview, secProcesses, secApps, secStore, secPackages, secLogs, secAbout}

type rootView struct {
	sel int
	top int
}

func (v *rootView) label(m *Model, s sectionKind) (string, string) {
	switch s {
	case secOverview:
		return m.T("仪表盘", "Dashboard"), m.T("系统、CPU、内存、存储、网络", "system, CPU, memory, disks, network")
	case secProcesses:
		return m.T("进程", "Processes"), m.T("任务管理器：CPU/内存占用、排序、过滤、详情、本人进程信号", "task manager: CPU/MEM, sort, filter, details, signals for own processes")
	case secApps:
		return m.T("应用", "Apps"), m.T("运行状态与用户设置：置顶、文件夹、后台、权限", "running state and user settings: pins, folder, background, permissions")
	case secStore:
		return m.T("M5 Store", "M5 Store"), m.T("只读浏览 M5 应用目录（安装与更新在设备 Store 完成）", "read-only M5 catalog (install and updates happen in the device Store)")
	case secPackages:
		return m.T("软件包与更新", "Packages & Updates"), m.T("已安装软件包与更新状态的只读视图", "read-only installed packages and update state")
	case secLogs:
		return m.T("日志", "Logs"), m.T("Gh0st 用户日志 / 系统日志", "Gh0st user journal / system journal")
	default:
		return m.T("关于", "About"), m.T("版本、监听地址、TLS 证书、语言与 Web 面板", "version, listen address, TLS certificate, language, web panel")
	}
}

func (v *rootView) Title(m *Model) string { return "wisputer" }
func (v *rootView) Right(m *Model) string { return m.T("主菜单", "main menu") }
func (v *rootView) Body(m *Model, w, h int) []row {
	var rows []row
	if v.sel < v.top {
		v.top = v.sel
	}
	if h > 0 && v.sel >= v.top+h {
		v.top = v.sel - h + 1
	}
	if v.top > len(sections)-h {
		v.top = maxInt(0, len(sections)-h)
	}
	if v.top < 0 {
		v.top = 0
	}
	for i := v.top; i < len(sections) && len(rows) < h; i++ {
		s := sections[i]
		label, desc := v.label(m, s)
		bg := cNone
		if i == v.sel {
			bg = bgSel
		}
		r := row{bg: bg}
		cur := " "
		if i == v.sel {
			cur = glyphCursor
		}
		r.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
		r.add(pad(label, 18, false), style{fg: cWhite, bg: bg, bold: i == v.sel})
		r.add(clip(desc, w-21), style{fg: cGrey, bg: bg})
		rows = append(rows, r)
	}
	return rows
}
func (v *rootView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("打开|开", "Open"), style: "main", act: func(m *Model) tea.Cmd { return v.open(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, "wisputer", v.menu(m))) }},
	}
}
func (v *rootView) Typing() bool                                 { return false }
func (v *rootView) Footer(m *Model) [][2]string                  { return nil }
func (v *rootView) Init(m *Model) tea.Cmd                        { return nil }
func (v *rootView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *rootView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *rootView) Back(m *Model) (bool, tea.Cmd)                { return false, nil }
func (v *rootView) open(m *Model) tea.Cmd {
	if v.sel < 0 || v.sel >= len(sections) {
		return nil
	}
	switch sections[v.sel] {
	case secOverview:
		return m.push(newOverviewView())
	case secProcesses:
		return m.push(newProcessesView())
	case secApps:
		return m.push(newAppsView())
	case secStore:
		return m.push(newStoreView())
	case secPackages:
		return m.push(newPackagesView())
	case secLogs:
		return m.push(newLogsView())
	default:
		return m.push(newAboutView())
	}
}
func (v *rootView) menu(m *Model) []menuItem {
	return []menuItem{
		{Label: m.T("打开所选", "Open selected"), Hint: "", Action: func(m *Model) tea.Cmd { return v.open(m) }},
		{Label: m.T("进程 / 任务管理器", "Processes / Task manager"), Action: func(m *Model) tea.Cmd { return m.push(newProcessesView()) }},
		{Label: m.T("Web 面板状态与开关", "Web panel status & switch"), Hint: "w", Action: func(m *Model) tea.Cmd { return m.push(newAboutView()) }},
		{Label: m.T("切换语言 (中文/English)", "Switch language (中文/English)"), Hint: "l", Action: func(m *Model) tea.Cmd { return m.toggleLang() }},
		{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
		{Label: m.T("退出", "Quit"), Hint: "q", Action: func(m *Model) tea.Cmd { m.quitting = true; return tea.Quit }},
	}
}
func (v *rootView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case isUp(k):
		v.sel--
		if v.sel < 0 {
			v.sel = len(sections) - 1
		}
		return true, nil
	case isDown(k):
		v.sel = (v.sel + 1) % len(sections)
		return true, nil
	case isOK(k):
		return true, v.open(m)
	case k == "l" || k == "L":
		return true, m.toggleLang()
	}
	return false, nil
}

func (m *Model) toggleLang() tea.Cmd {
	if m.lang == i18n.ZH {
		m.lang = i18n.EN
	} else {
		m.lang = i18n.ZH
	}
	m.tr = i18n.New(m.lang)
	if m.client == nil {
		return nil
	}
	return savePrefsCmd(m.client, m.lang)
}

// --- menu overlay ------------------------------------------------------------

type menuView struct {
	title string
	items []menuItem
	sel   int
}

func newMenuView(m *Model, title string, items []menuItem) *menuView {
	return &menuView{title: title, items: items}
}

func (v *menuView) Title(m *Model) string { return v.title }
func (v *menuView) Right(m *Model) string { return m.T("菜单", "menu") }
func (v *menuView) Body(m *Model, w, h int) []row {
	var rows []row
	rows = append(rows, row{bg: cNone})
	top := clampScroll(v.sel, 0, maxInt(h-1, 1), len(v.items))
	for i := top; i < len(v.items) && len(rows) < h; i++ {
		it := v.items[i]
		bg := cNone
		if i == v.sel {
			bg = bgSel
		}
		cur := " "
		if i == v.sel {
			cur = glyphCursor
		}
		r := row{bg: bg}
		r.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
		hintW := textWidth(it.Hint)
		labelW := w - 3 - hintW - 1
		if labelW < 4 {
			labelW = 4
		}
		r.add(pad(it.Label, labelW, false), style{fg: cWhite, bg: bg, bold: i == v.sel})
		if it.Hint != "" {
			r.add(" "+it.Hint, style{fg: cGrey, bg: bg})
		}
		rows = append(rows, r)
	}
	if len(v.items) == 0 {
		rows = append(rows, textRow(" "+m.T("没有可用动作", "No actions available"), cGrey, cNone))
	}
	return rows
}
func (v *menuView) Chips(m *Model) []chip                        { return nil }
func (v *menuView) Typing() bool                                 { return false }
func (v *menuView) Footer(m *Model) [][2]string                  { return nil }
func (v *menuView) Init(m *Model) tea.Cmd                        { return nil }
func (v *menuView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *menuView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *menuView) Back(m *Model) (bool, tea.Cmd)                { return true, m.pop() }
func (v *menuView) run(m *Model, i int) tea.Cmd {
	if i < 0 || i >= len(v.items) {
		return nil
	}
	act := v.items[i].Action
	m.popSilent()
	if act != nil {
		return act(m)
	}
	return nil
}
func (v *menuView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case isUp(k):
		if len(v.items) > 0 {
			v.sel = (v.sel - 1 + len(v.items)) % len(v.items)
		}
		return true, nil
	case isDown(k):
		if len(v.items) > 0 {
			v.sel = (v.sel + 1) % len(v.items)
		}
		return true, nil
	case isOK(k):
		return true, v.run(m, v.sel)
	}
	for i, it := range v.items {
		if it.Hint != "" && it.Hint == k {
			return true, v.run(m, i)
		}
	}
	return false, nil
}

// --- help --------------------------------------------------------------------

type helpView struct {
	sel int
}

func newHelpView() *helpView { return &helpView{} }

var helpEntries = [][3]string{
	{"4 / z / ←", "返回（过滤/编辑时清空或退出输入）", "Back (clears a filter or leaves an input)"},
	{"5 6 7", "底部动作条上写的动作", "The actions on the bottom action bar"},
	{"8 (≡)", "菜单：该页全部动作及字母键", "Menu: every action of the page with its letter"},
	{"f / x (↑/↓)", "上下移动；PgUp/PgDn 翻页", "Move up / down; PgUp/PgDn page"},
	{"Enter", "打开 / 确认", "Open / confirm"},
	{"/", "过滤列表（空过滤时 Del/BS 返回）", "Filter the list (Del/BS on an empty filter goes back)"},
	{"?", "本帮助", "This help"},
	{"q", "返回；在主菜单退出", "Back; quits from the main menu"},
	{"l", "切换界面语言（中文 / English）", "Switch interface language (中文 / English)"},
	{"b / g", "日志：回到行首 / 顶部", "Logs: back to line start / top"},
	{"", "", ""},
	{"", "应用：Enter 进入详情；5 置顶/取消置顶，6 打开设置菜单（权限、文件夹、后台）。只修改用户自己的配置文件，不请求密码。", "Apps: Enter opens details; 5 pin/unpin, 6 opens the settings menu (permissions, folder, background). Only the user's config files are written; no password is requested."},
	{"", "Store 与软件包为只读视图。安装、卸载、系统更新与 systemd 服务控制由 Gh0st OS 的系统认证与设备应用完成；wisputer 不收集密码，也不使用提权命令。", "Store and packages are read-only. Installation, removal, system updates and systemd service control belong to Gh0st OS system authorization and device apps; wisputer collects no passwords and uses no privilege-escalation commands."},
	{"", "日志：f/x 或 PgUp/PgDn 上下滚动；z/c 或 ←/→ 左右滚动（b 回到行首，7 右移）；6 切换用户/系统日志。", "Logs: f/x or PgUp/PgDn scroll; z/c or ←/→ pan sideways (b resets, 7 pans right); 6 switches user/system journal."},
	{"", "进程 / 任务管理器：f/x 移动；/ 过滤；s 切换排序（CPU/内存/PID/名称/用户/状态）；k 打开信号菜单；Enter 查看详情；r 刷新。只能向运行用户自己的进程发送信号，PID 1 与 wisputer 守护进程被拒绝。", "Processes / Task manager: f/x move; / filters; s cycles sort (CPU/MEM/PID/NAME/USER/STATE); k opens the signal menu; Enter shows details; r refreshes. Only the current user's own processes can be signalled; PID 1 and the wisputer daemon are refused."},
	{"", "关于页：按 7 或 w 开关 Web 面板；按 c 续期 Tailscale 证书；按 l 切换语言。", "About page: press 7 or w to switch the web panel; press c to renew the Tailscale certificate; press l to change language."},
	{"", "TUI 通过本机 Unix socket 访问 wisputer daemon；没有密码提示，也不修改系统文件。", "The TUI talks to the wisputer daemon over a local Unix socket; there are no password prompts and no system file changes."},
}

func (v *helpView) Title(m *Model) string { return m.T("帮助", "Help") }
func (v *helpView) Right(m *Model) string { return m.T("按键说明", "keys") }
func (v *helpView) Body(m *Model, w, h int) []row {
	var all []string
	for _, e := range helpEntries {
		if e[0] == "" && e[1] == "" {
			all = append(all, "")
			continue
		}
		if m.lang == i18n.ZH {
			if e[0] != "" {
				all = append(all, " "+pad(e[0], 14, false)+e[1])
			} else {
				all = append(all, " "+e[1])
			}
		} else {
			if e[0] != "" {
				all = append(all, " "+pad(e[0], 14, false)+e[2])
			} else {
				all = append(all, " "+e[2])
			}
		}
	}
	var wrapped []string
	for _, l := range all {
		ws := wrapText(l, w-1)
		wrapped = append(wrapped, ws...)
	}
	maxTop := len(wrapped) - h
	if maxTop < 0 {
		maxTop = 0
	}
	top := v.sel
	if top > maxTop {
		top = maxTop
	}
	if top < 0 {
		top = 0
	}
	rows := make([]row, 0, h)
	for i := top; i < len(wrapped) && len(rows) < h; i++ {
		rows = append(rows, textRow(clip(wrapped[i], w), cWhite, cNone))
	}
	return rows
}
func (v *helpView) Chips(m *Model) []chip                        { return nil }
func (v *helpView) Typing() bool                                 { return false }
func (v *helpView) Footer(m *Model) [][2]string                  { return nil }
func (v *helpView) Init(m *Model) tea.Cmd                        { return nil }
func (v *helpView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *helpView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *helpView) Back(m *Model) (bool, tea.Cmd)                { return true, m.pop() }
func (v *helpView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case isUp(k):
		v.sel--
		if v.sel < 0 {
			v.sel = 0
		}
	case isDown(k):
		v.sel++
	case isPgUp(k):
		v.sel -= 8
		if v.sel < 0 {
			v.sel = 0
		}
	case isPgDn(k):
		v.sel += 8
	case k == "home":
		v.sel = 0
	default:
		return false, nil
	}
	return true, nil
}

// --- confirm -----------------------------------------------------------------

type confirmView struct {
	title string
	msg   string
	onYes func(m *Model) tea.Cmd
}

func newConfirmView(title, msg string, onYes func(m *Model) tea.Cmd) *confirmView {
	return &confirmView{title: title, msg: msg, onYes: onYes}
}
func (v *confirmView) Title(m *Model) string { return v.title }
func (v *confirmView) Right(m *Model) string { return m.T("确认", "confirm") }
func (v *confirmView) Body(m *Model, w, h int) []row {
	rows := []row{{bg: cNone}}
	for _, l := range wrapText(v.msg, w-2) {
		rows = append(rows, textRow(" "+l, cWhite, cNone))
	}
	return rows
}
func (v *confirmView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("否", "No"), act: func(m *Model) tea.Cmd { m.popSilent(); return nil }},
		{slot: 3, label: m.T("是", "Yes"), style: "main", act: func(m *Model) tea.Cmd { return v.yes(m) }},
	}
}
func (v *confirmView) yes(m *Model) tea.Cmd {
	m.popSilent()
	if v.onYes != nil {
		return v.onYes(m)
	}
	return nil
}
func (v *confirmView) Typing() bool                                 { return false }
func (v *confirmView) Footer(m *Model) [][2]string                  { return nil }
func (v *confirmView) Init(m *Model) tea.Cmd                        { return nil }
func (v *confirmView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *confirmView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *confirmView) Back(m *Model) (bool, tea.Cmd)                { return true, m.pop() }
func (v *confirmView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch k {
	case "y", "Y", "enter":
		return true, v.yes(m)
	case "n", "N", "esc", "q":
		return true, m.pop()
	}
	return false, nil
}

// --- notice ------------------------------------------------------------------

type noticeView struct {
	title string
	msg   string
}

func newNoticeView(title, msg string) *noticeView { return &noticeView{title: title, msg: msg} }
func (v *noticeView) Title(m *Model) string       { return v.title }
func (v *noticeView) Right(m *Model) string       { return "" }
func (v *noticeView) Body(m *Model, w, h int) []row {
	rows := []row{{bg: cNone}}
	for _, l := range wrapText(v.msg, w-2) {
		rows = append(rows, textRow(" "+l, cYellow, cNone))
	}
	return rows
}
func (v *noticeView) Chips(m *Model) []chip {
	return []chip{{slot: 2, label: m.T("确定", "OK"), style: "main", act: func(m *Model) tea.Cmd { return m.pop() }}}
}
func (v *noticeView) Typing() bool                                 { return false }
func (v *noticeView) Footer(m *Model) [][2]string                  { return nil }
func (v *noticeView) Init(m *Model) tea.Cmd                        { return nil }
func (v *noticeView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *noticeView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *noticeView) Back(m *Model) (bool, tea.Cmd)                { return true, m.pop() }
func (v *noticeView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if isOK(k) || isBackKey(k) || k == "q" {
		return true, m.pop()
	}
	return false, nil
}

// --- single-line input -------------------------------------------------------

type inputView struct {
	title    string
	prompt   string
	value    string
	mask     bool
	errMsg   string
	onSubmit func(m *Model, value string) tea.Cmd
	done     func(m *Model) tea.Cmd
}

func (v *inputView) Title(m *Model) string { return v.title }
func (v *inputView) Right(m *Model) string { return m.T("输入", "input") }
func (v *inputView) Body(m *Model, w, h int) []row {
	var rows []row
	for _, l := range wrapText(v.prompt, w-2) {
		rows = append(rows, textRow(" "+l, cGrey, cNone))
	}
	rows = append(rows, row{bg: cNone})
	shown := v.value + "_"
	if v.mask {
		shown = strings.Repeat("*", runeCount(v.value)) + "_"
	}
	boxW := w - 4
	if boxW > 36 {
		boxW = 36
	}
	if boxW < 8 {
		boxW = 8
	}
	r := row{bg: bgSel}
	r.add(" "+pad(shown, boxW, false), style{fg: cWhite, bg: bgSel, bold: true})
	rows = append(rows, r)
	if v.errMsg != "" {
		rows = append(rows, row{bg: cNone})
		for _, l := range wrapText(v.errMsg, w-2) {
			rows = append(rows, textRow(" "+l, cRed, cNone))
		}
	}
	return rows
}
func (v *inputView) Chips(m *Model) []chip { return nil }
func (v *inputView) Typing() bool          { return true }
func (v *inputView) Footer(m *Model) [][2]string {
	return [][2]string{{"Enter", m.T("完成", "OK")}, {"Del", m.T("返回", "back")}}
}
func (v *inputView) Init(m *Model) tea.Cmd                        { return nil }
func (v *inputView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *inputView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *inputView) Back(m *Model) (bool, tea.Cmd)                { return true, m.pop() }
func (v *inputView) submit(m *Model) tea.Cmd {
	val := v.value
	m.popSilent()
	if v.done != nil {
		if cmd := v.done(m); cmd != nil {
			return cmd
		}
	}
	if v.onSubmit != nil {
		return v.onSubmit(m, val)
	}
	return nil
}
func (v *inputView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case k == "enter":
		return true, v.submit(m)
	case isBackKey(k):
		return true, m.pop()
	case k == "backspace":
		if v.value == "" {
			return true, m.pop()
		}
		v.value = dropLastRune(v.value)
		return true, nil
	}
	if (len(k) == 1 && k[0] >= 0x20) || (len(k) > 1 && k[0] >= 0x20 && !strings.HasPrefix(k, "ctrl+")) {
		if runeCount(v.value) < 128 {
			v.value += k
		}
		return true, nil
	}
	return false, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
