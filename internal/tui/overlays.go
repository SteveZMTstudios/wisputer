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
	secServices
	secApps
	secStore
	secPackages
	secLogs
	secAbout
)

var sections = []sectionKind{secOverview, secProcesses, secServices, secApps, secStore, secPackages, secLogs, secAbout}

type rootView struct {
	sel int
	top int
}

func (v *rootView) label(m *Model, s sectionKind) (string, string) {
	switch s {
	case secOverview:
		return m.T("仪表盘", "Dashboard"), m.T("系统、CPU、内存、存储、网络、服务", "system, CPU, memory, disks, network, services")
	case secProcesses:
		return m.T("进程", "Processes"), m.T("任务管理器：CPU/内存占用、排序、过滤、查看详情、发送信号", "task manager: CPU/MEM, sort, filter, details, signals")
	case secServices:
		return m.T("系统服务", "Services"), m.T("systemd 服务/套接字/定时器：启动、停止、重启、重载、开机启用", "systemd units: start, stop, restart, reload, startup type")
	case secApps:
		return m.T("应用", "Apps"), m.T("运行状态、隔离与权限、置顶/文件夹/后台", "state, isolation & permissions, pin/folder/background")
	case secStore:
		return m.T("M5 Store", "M5 Store"), m.T("浏览、安装、卸载、更新 M5 应用", "browse, install, remove, update M5 apps")
	case secPackages:
		return m.T("软件包与更新", "Packages & Updates"), m.T("系统更新、已安装软件包、移除", "system updates, installed packages, removal")
	case secLogs:
		return m.T("日志", "Logs"), m.T("Gh0st 用户日志 / 系统日志", "Gh0st user journal / system journal")
	default:
		return m.T("关于", "About"), m.T("版本、监听地址、语言", "version, listen address, language")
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
	case secServices:
		return m.push(newServicesView())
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
		{Label: m.T("系统服务控制", "System service control"), Action: func(m *Model) tea.Cmd { return m.push(newServicesView()) }},
		{Label: m.T("Web 面板状态与开关", "Web panel status & switch"), Hint: "w", Action: func(m *Model) tea.Cmd { return m.push(newAboutView()) }},
		{Label: m.T("配对浏览器", "Pair browser"), Hint: "p", Action: func(m *Model) tea.Cmd { return (&aboutView{}).pairBrowser(m) }},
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
	case k == "p":
		return true, (&aboutView{}).pairBrowser(m)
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
	lines [][2]string
	sel   int
}

func newHelpView() *helpView {
	// localized in Body via markers: first element is zh, second en, third key label
	return &helpView{}
}

var helpEntries = [][3]string{
	{"4 / Z / Esc", "返回；在输入框中清空或退出", "Back; clears or closes an input"},
	{"5 6 7", "执行底部动作条中的操作", "Run the action on the bottom bar"},
	{"8 (≡)", "打开页面菜单", "Open the page menu"},
	{"F / X (↑/↓)", "上下移动；PgUp/PgDn 翻页", "Move; PgUp/PgDn page"},
	{"Enter", "打开或确认", "Open or confirm"},
	{"/", "过滤列表；空过滤时按 Backspace 返回", "Filter the list; Backspace returns when empty"},
	{"?", "打开帮助", "Open help"},
	{"q", "返回；在主菜单退出", "Back; quit from the main menu"},
	{"", "", ""},
	{"", "应用：Enter 查看详情；5 启动，6 停止，7 置顶，8 打开设置菜单。", "Apps: Enter opens details; 5 starts, 6 stops, 7 pins, 8 opens the menu."},
	{"", "部分操作需要设备密码。", "Some actions require the device password."},
	{"", "Store：5 刷新目录，7 更新全部，8 打开菜单；Enter 查看详情并安装、卸载或更新。", "Store: 5 refreshes the catalog, 7 updates all, 8 opens the menu; Enter opens details to install, remove, or update."},
	{"", "软件包：5 移除所选，6 检查系统更新，7 安装系统更新，8 打开菜单。", "Packages: 5 removes selected, 6 checks updates, 7 installs updates, 8 opens the menu."},
	{"", "日志：F/X 或 PgUp/PgDn 滚动；z/c 或 ←/→ 横向滚动；6 切换用户或系统日志。", "Logs: F/X or PgUp/PgDn scroll; z/c or ←/→ pan; 6 switches user or system journal."},
	{"", "进程：F/X 移动，/ 过滤，s 切换排序，k 打开信号菜单，Enter 查看详情，r 刷新。", "Processes: F/X move, / filters, s changes sort, k opens signals, Enter shows details, r refreshes."},
	{"", "服务：F/X 移动，s 切换范围，a 打开操作菜单，Enter 查看详情，r 刷新。", "Services: F/X move, s changes scope, a opens actions, Enter shows details, r refreshes."},
	{"", "关于页：7 开关 Web 面板，p 生成配对码，c 续期 Tailscale 证书，m 管理浏览器会话。", "About: 7 toggles the web panel, p creates a pairing code, c renews the Tailscale certificate, m manages sessions."},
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
	// Wrap long lines; keys shorter than width.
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
	// done is called after the view is popped (and before onSubmit runs); it
	// lets passwordView submit a pendingAction.
	done func(m *Model) tea.Cmd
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
	case isTypingBackKey(k):
		return true, m.pop()
	case k == "backspace":
		if v.value == "" {
			return true, m.pop()
		}
		v.value = dropLastRune(v.value)
		return true, nil
	}
	if len(k) == 1 && k[0] >= 0x20 {
		if runeCount(v.value) < 128 {
			v.value += k
		}
		return true, nil
	}
	if len(k) > 1 && k[0] >= 0x20 && !strings.HasPrefix(k, "ctrl+") {
		// UTF-8 runes arrive as a single multi-byte key string in bubbletea.
		if runeCount(v.value) < 128 {
			v.value += k
		}
		return true, nil
	}
	return false, nil
}

// --- password prompt ---------------------------------------------------------

type passwordView struct {
	pending *pendingAction
	errMsg  string
	value   string
}

func newPasswordView(pa *pendingAction, errMsg string) *passwordView {
	return &passwordView{pending: pa, errMsg: errMsg}
}
func (v *passwordView) Title(m *Model) string {
	return m.T("需要设备密码", "Device password required")
}
func (v *passwordView) Right(m *Model) string {
	if v.pending != nil {
		switch v.pending.Tool {
		case "sudo":
			return "sudo"
		case "account":
			return "unix_chkpwd"
		}
	}
	return "gh0st-helper"
}
func (v *passwordView) Body(m *Model, w, h int) []row {
	reason := m.T("此操作需要设备密码。", "This action requires the device password.")
	hint := m.T("由 gh0st-helper 校验。", "Checked by gh0st-helper.")
	if v.pending != nil && v.pending.Reason != "" {
		reason = v.pending.Reason
	}
	if v.pending != nil {
		switch v.pending.Tool {
		case "sudo":
			hint = m.T("由 sudo 校验。", "Checked by sudo.")
		case "account":
			hint = m.T("由 unix_chkpwd 校验；成功后吊销其他浏览器会话。", "Checked by unix_chkpwd; revokes other browser sessions on success.")
		}
	}
	var rows []row
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(reason, w-2) {
		rows = append(rows, textRow(" "+l, cWhite, cNone))
	}
	rows = append(rows, row{bg: cNone})
	boxW := w - 4
	if boxW > 36 {
		boxW = 36
	}
	shown := strings.Repeat("*", runeCount(v.value)) + "_"
	r := row{bg: bgSel}
	r.add(" "+pad(shown, boxW, false), style{fg: cWhite, bg: bgSel, bold: true})
	rows = append(rows, r)
	if v.errMsg != "" {
		rows = append(rows, row{bg: cNone})
		for _, l := range wrapText(v.errMsg, w-2) {
			rows = append(rows, textRow(" "+l, cRed, cNone))
		}
	}
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(hint, w-2) {
		rows = append(rows, textRow(" "+l, cGrey, cNone))
	}
	return rows
}
func (v *passwordView) Chips(m *Model) []chip { return nil }
func (v *passwordView) Typing() bool          { return true }
func (v *passwordView) Footer(m *Model) [][2]string {
	return [][2]string{{"Enter", m.T("完成", "OK")}, {"Del", m.T("返回", "back")}}
}
func (v *passwordView) Init(m *Model) tea.Cmd                        { return nil }
func (v *passwordView) Refresh(m *Model) tea.Cmd                     { return nil }
func (v *passwordView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) { return false, nil }
func (v *passwordView) Back(m *Model) (bool, tea.Cmd)                { return true, m.pop() }
func (v *passwordView) submit(m *Model) tea.Cmd {
	if v.value == "" {
		v.errMsg = m.T("输入密码", "Enter the password")
		return nil
	}
	pw := v.value
	v.value = ""
	pa := withPassword(v.pending, pw)
	m.popSilent()
	return m.runAction(pa)
}
func (v *passwordView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case k == "enter":
		return true, v.submit(m)
	case isTypingBackKey(k):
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
