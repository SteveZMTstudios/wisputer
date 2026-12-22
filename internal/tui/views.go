package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wisputer/internal/gh0st"
)

// --- data messages & fetch commands -----------------------------------------

type sysMsg struct {
	data *apiSystem
	err  error
}
type appsMsg struct {
	data *apiApps
	err  error
}
type storeMsg struct {
	data *apiStore
	err  error
}
type packagesMsg struct {
	data *apiPackages
	err  error
}
type logsMsg struct {
	data *gh0st.LogBatch
	err  error
}

func fetchSystemCmd(c *Client, lang string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var out apiSystem
		err := c.Get(ctx, "/api/system", lang, &out)
		return sysMsg{data: &out, err: err}
	}
}

func fetchAppsCmd(c *Client, lang string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var out apiApps
		err := c.Get(ctx, "/api/apps", lang, &out)
		return appsMsg{data: &out, err: err}
	}
}

func fetchStoreCmd(c *Client, lang string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var out apiStore
		err := c.Get(ctx, "/api/store", lang, &out)
		return storeMsg{data: &out, err: err}
	}
}

func fetchPackagesCmd(c *Client, lang, query string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var out apiPackages
		path := "/api/packages"
		if query != "" {
			path += "?q=" + query
		}
		err := c.Get(ctx, path, lang, &out)
		return packagesMsg{data: &out, err: err}
	}
}

func fetchLogsCmd(c *Client, lang, source string, lines int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var out gh0st.LogBatch
		err := c.Get(ctx, logsPath(source, lines), lang, &out)
		return logsMsg{data: &out, err: err}
	}
}

func errText(m *Model, err error) string {
	if err == nil {
		return ""
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Error()
	}
	if strings.Contains(err.Error(), "no such file") || strings.Contains(err.Error(), "connection refused") ||
		strings.Contains(err.Error(), "dial unix") {
		return m.T("无法连接 wisputer daemon（本地 socket 不可用）：", "Cannot reach the wisputer daemon (local socket unavailable): ") + err.Error()
	}
	return err.Error()
}

// filterState is a Peers-style "/" filter line.
type filterState struct {
	active bool
	text   string
}

type appRow struct {
	App  gh0st.App
	St   gh0st.AppState
	Icon bool
}

type storeRow struct {
	App       gh0st.StoreApp
	Installed string
	HasUpdate bool
}

// --- shared row builders -----------------------------------------------------

func kvRows(m *Model, pairs [][2]string, w int, labelW int) []row {
	if labelW <= 0 {
		labelW = 10
	}
	var rows []row
	for _, p := range pairs {
		label := pad(p[0], labelW, false)
		valW := w - labelW - 2
		if valW < 6 {
			valW = 6
		}
		lines := wrapText(p[1], valW)
		if len(lines) == 0 {
			lines = []string{""}
		}
		for i, l := range lines {
			r := row{bg: cNone}
			if i == 0 {
				r.add(" "+label, style{fg: cGrey, bg: cNone})
			} else {
				r.add(" "+pad("", labelW, false), style{fg: cGrey, bg: cNone})
			}
			r.add(" "+l, style{fg: cWhite, bg: cNone})
			rows = append(rows, r)
		}
	}
	return rows
}

func errorRows(m *Model, err error, w int) []row {
	rows := []row{{bg: cNone}}
	for _, l := range wrapText(errText(m, err), w-2) {
		rows = append(rows, textRow(" "+l, cRed, cNone))
	}
	return rows
}

func mkRow(text string, s style) row {
	r := row{bg: cNone}
	r.add(text, s)
	return r
}

func humanBytes(v any) string {
	var n float64
	switch x := v.(type) {
	case int64:
		n = float64(x)
	case int:
		n = float64(x)
	case uint64:
		n = float64(x)
	case float64:
		n = x
	default:
		return "0 B"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	var out string
	if i == 0 || n >= 100 {
		out = fmt.Sprintf("%.0f %s", n+0.5, units[i])
	} else {
		out = fmt.Sprintf("%.1f %s", n, units[i])
	}
	if neg {
		return "-" + out
	}
	return out
}

func filterStateKey(f *filterState, m *Model, k string, sel, top *int, n int) (bool, tea.Cmd) {
	switch {
	case k == "esc" || k == "left" || k == "z" || (k == "backspace" && f.text == ""):
		f.active, f.text = false, ""
	case k == "enter":
		f.active = false
	case k == "backspace":
		f.text = dropLastRune(f.text)
		*sel, *top = 0, 0
	case isUp(k):
		*sel = moveSel(*sel, -1, n)
	case isDown(k):
		*sel = moveSel(*sel, 1, n)
	case len(k) > 0 && k[0] >= 0x20 && !strings.HasPrefix(k, "ctrl+"):
		f.text += k
		*sel, *top = 0, 0
	}
	return true, nil
}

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
		tag := ""
		if n.Name == o.Network.DefaultDev {
			tag = m.T(" · 默认", " · default")
		}
		pairs = append(pairs, [2]string{"Net " + n.Name, strings.Join(n.Addrs, ", ") + tag})
	}
	if o.Network.Gateway != "" {
		pairs = append(pairs, [2]string{m.T("网关", "Gateway"), o.Network.Gateway})
	}
	if !d.Gh0stOS {
		pairs = append(pairs, [2]string{m.T("平台", "Platform"), m.T("原厂 Cardputer Zero 系统（APPLaunch）", "Stock Cardputer Zero system (APPLaunch)")})
	}
	return pairs
}

func powerSuffix(w float64) string {
	if w == 0 {
		return ""
	}
	return fmt.Sprintf(" · %.2f W", w)
}

func defaultStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func humanUptimeTUI(sec float64) string {
	s := int64(sec)
	d := s / 86400
	h := (s % 86400) / 3600
	mi := (s % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("%dd %dh %dm", d, h, mi)
	}
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, mi)
	}
	return fmt.Sprintf("%dm", mi)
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
				{Label: m.T("进程", "Processes"), Action: func(m *Model) tea.Cmd { return m.push(newProcessesView()) }},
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

// --- apps --------------------------------------------------------------------

type appsView struct {
	data    *apiApps
	err     error
	loading bool
	sel     int
	top     int
	filter  filterState
}

func newAppsView() *appsView              { return &appsView{loading: true} }
func (v *appsView) Title(m *Model) string { return m.T("应用", "Apps") }
func (v *appsView) Right(m *Model) string {
	if v.data != nil {
		return fmt.Sprintf("%d", len(v.filtered()))
	}
	return "apps"
}
func (v *appsView) Init(m *Model) tea.Cmd { return fetchAppsCmd(m.client, string(m.lang)) }
func (v *appsView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *appsView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if am, ok := msg.(appsMsg); ok {
		v.loading = false
		v.err = am.err
		if am.err == nil {
			v.data = am.data
			if n := len(v.filtered()); v.sel >= n {
				v.sel = maxInt(0, n-1)
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *appsView) filtered() []appRow {
	if v.data == nil {
		return nil
	}
	var out []appRow
	for _, a := range v.data.Snapshot.Apps {
		if a.NoDisplay && !a.Ours {
			continue
		}
		if !matchesQuery([]string{a.Name, a.Stem, a.Comment, a.Exec}, v.filter.text) {
			continue
		}
		out = append(out, appRow{App: a, St: v.data.Snapshot.States[a.Stem]})
	}
	return out
}
func (v *appsView) current() (appRow, bool) {
	list := v.filtered()
	if v.sel < 0 || v.sel >= len(list) {
		return appRow{}, false
	}
	return list[v.sel], true
}
func (v *appsView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	var rows []row
	gh0stOS := v.data.Snapshot.Gh0stOS
	head := m.T("Gh0st OS 应用（只读状态与用户设置）", "Gh0st OS apps (read-only state and user settings)")
	if !gh0stOS {
		head = m.T("原厂 Cardputer Zero 系统（APPLaunch）· 只读", "Stock Cardputer Zero system (APPLaunch) · read-only")
	}
	rows = append(rows, textRow(" "+clip(head, w-2), cGrey, cNone))
	if v.filter.active || v.filter.text != "" {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(v.filtered()), w, m.tr))
	}
	list := v.filtered()
	listH := h - len(rows)
	if listH < 1 {
		listH = 1
	}
	if len(list) == 0 {
		rows = append(rows, emptyRows(m.T("没有匹配的应用", "No matching apps"), w, cGrey)...)
		return rows
	}
	v.sel = moveSel(v.sel, 0, len(list))
	v.top = clampScroll(v.sel, v.top, listH, len(list))
	for i := v.top; i < len(list) && len(rows) < h; i++ {
		a := list[i]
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
		name := a.App.Name
		if a.St.Pinned {
			name = "* " + name
		}
		stateW := 8
		nameW := w - 2 - stateW - 2
		if nameW < 6 {
			nameW = 6
		}
		r.add(pad(a.App.Name, nameW, false), style{fg: cWhite, bg: bg, bold: sel})
		if gh0stOS {
			stTxt, stCol := m.stateText(a.St.Running)
			r.add(" "+pad(stTxt, stateW, false), style{fg: stCol, bg: bg})
		} else {
			r.add(" "+pad("-", stateW, false), style{fg: cGrey, bg: bg})
		}
		rows = append(rows, r)
	}
	return rows
}
func (v *appsView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("打开|开", "Open"), act: func(m *Model) tea.Cmd { return v.openDetail(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("打开详情", "Open details"), Hint: "Enter", Action: func(m *Model) tea.Cmd { return v.openDetail(m) }},
				{Label: m.T("重载 Gh0st shell 配置", "Reload Gh0st shell config"), Action: func(m *Model) tea.Cmd {
					return m.runAction(&pendingAction{Path: "/api/apps/reload", Body: map[string]any{}})
				}},
				{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *appsView) openDetail(m *Model) tea.Cmd {
	a, ok := v.current()
	if !ok {
		return nil
	}
	return m.push(newAppDetailView(a.App.Stem))
}
func (v *appsView) Typing() bool { return v.filter.active }
func (v *appsView) Footer(m *Model) [][2]string {
	return [][2]string{{"Enter", m.T("完成", "done")}, {"4", m.T("返回", "back")}}
}
func (v *appsView) Back(m *Model) (bool, tea.Cmd) {
	if v.filter.active || v.filter.text != "" {
		v.filter.active, v.filter.text = false, ""
		v.sel, v.top = 0, 0
		return true, nil
	}
	return false, nil
}
func (v *appsView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if v.filter.active {
		return filterStateKey(&v.filter, m, k, &v.sel, &v.top, len(v.filtered()))
	}
	switch {
	case isUp(k):
		v.sel = moveSel(v.sel, -1, len(v.filtered()))
		return true, nil
	case isDown(k):
		v.sel = moveSel(v.sel, 1, len(v.filtered()))
		return true, nil
	case isPgUp(k):
		v.sel = moveSel(v.sel, -6, len(v.filtered()))
		return true, nil
	case isPgDn(k):
		v.sel = moveSel(v.sel, 6, len(v.filtered()))
		return true, nil
	case k == "/":
		v.filter.active = true
		return true, nil
	case k == "r":
		return true, v.Refresh(m)
	case isOK(k):
		return true, v.openDetail(m)
	}
	return false, nil
}

// appDetailView shows read-only runtime state and user-level settings only.
type appDetailView struct {
	stem    string
	data    *apiApps
	err     error
	loading bool
	scroll  int
}

func newAppDetailView(stem string) *appDetailView {
	return &appDetailView{stem: stem, loading: true}
}
func (v *appDetailView) Title(m *Model) string {
	if a, ok := v.app(); ok {
		return a.App.Name
	}
	return v.stem
}
func (v *appDetailView) Right(m *Model) string { return m.T("应用", "app") }
func (v *appDetailView) Init(m *Model) tea.Cmd { return fetchAppsCmd(m.client, string(m.lang)) }
func (v *appDetailView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *appDetailView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if am, ok := msg.(appsMsg); ok {
		v.loading = false
		v.err = am.err
		if am.err == nil {
			v.data = am.data
		}
		return true, nil
	}
	return false, nil
}
func (v *appDetailView) app() (appRow, bool) {
	if v.data == nil {
		return appRow{}, false
	}
	for _, a := range v.data.Snapshot.Apps {
		if a.Stem == v.stem {
			return appRow{App: a, St: v.data.Snapshot.States[a.Stem]}, true
		}
	}
	return appRow{}, false
}
func (v *appDetailView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	a, ok := v.app()
	if !ok {
		return emptyRows(m.T("找不到该应用", "App not found"), w, cYellow)
	}
	gh0stOS := v.data.Snapshot.Gh0stOS
	pairs := [][2]string{
		{m.T("文件", "Desktop file"), a.App.File},
		{m.T("启动命令", "Exec"), defaultStr(a.App.Exec, "-")},
		{m.T("说明", "Comment"), defaultStr(a.App.Comment, "-")},
	}
	if gh0stOS {
		stTxt, _ := m.stateText(a.St.Running)
		pairs = append(pairs,
			[2]string{m.T("运行状态", "Running state"), stTxt},
			[2]string{m.T("置顶", "Pinned"), m.onOffLabel(a.St.Pinned)},
			[2]string{m.T("主屏文件夹", "Home folder"), defaultStr(a.St.Folder, "-")},
			[2]string{m.T("后台运行", "Background"), m.onOffLabel(a.St.Background)},
			[2]string{m.T("网络", "Network"), m.onOffLabel(a.St.Grants.Network)},
			[2]string{m.T("相机", "Camera"), m.onOffLabel(a.St.Grants.Camera)},
			[2]string{m.T("麦克风", "Microphone"), m.onOffLabel(a.St.Grants.Mic)},
		)
		if !a.App.Ours && v.data.Snapshot.InputMethods {
			pairs = append(pairs, [2]string{m.T("输入法", "Input methods"), m.onOffLabel(a.St.Grants.Input)})
		}
		if !a.App.Ours {
			pairs = append(pairs, [2]string{m.T("直接键盘", "Direct keyboard"), m.onOffLabel(a.St.Grants.Keyboard)})
		}
	}
	rows := kvRows(m, pairs, w, 12)
	rows = append(rows, row{bg: cNone})
	note := m.T("只读状态与用户配置。修改仅写入 ~/.config/gh0st 下的用户文件并通知 shell 重新加载；隔离、Root、安装与系统服务由 Gh0st OS 系统认证管理。",
		"Read-only runtime state and user configuration. Changes only write user files under ~/.config/gh0st and signal the shell to reload; isolation, root, installation and system services belong to Gh0st OS authorization.")
	if !gh0stOS {
		note = m.T("原厂 Cardputer Zero 系统（APPLaunch）只读详情。", "Read-only details for the stock Cardputer Zero system (APPLaunch).")
	}
	for _, l := range wrapText(note, w-2) {
		rows = append(rows, textRow(" "+l, cGrey, cNone))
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
func (v *appDetailView) appEntry() (appRow, bool) { return v.app() }
func (v *appDetailView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("设置|设", "Set"), act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }},
	}
}
func (v *appDetailView) menu(m *Model) []menuItem {
	e, ok := v.app()
	if !ok || v.data == nil || !v.data.Snapshot.Gh0stOS {
		return []menuItem{{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
			{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }}}
	}
	stem := e.App.Stem
	path := "/api/apps/" + stem + "/action"
	onOff := func(on bool) string {
		if on {
			return m.T("开 → 关", "on → off")
		}
		return m.T("关 → 开", "off → on")
	}
	pinAct, pinLabel := "pin", m.T("置顶", "Pin")
	if e.St.Pinned {
		pinAct, pinLabel = "unpin", m.T("取消置顶", "Unpin")
	}
	items := []menuItem{
		{Label: pinLabel, Hint: "p", Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": pinAct}})
		}},
		{Label: m.T("设置主屏文件夹", "Set home folder"), Action: func(m *Model) tea.Cmd {
			iv := &inputView{title: m.T("主屏文件夹", "Home folder"), prompt: m.T("为应用设置主屏文件夹；留空表示移出文件夹。最长 32 个字符。", "Home folder for this app; leave empty for none. Max 32 characters."), value: e.St.Folder}
			iv.onSubmit = func(m *Model, val string) tea.Cmd {
				return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "folder", "value": val}})
			}
			return m.push(iv)
		}},
	}
	toggle := func(leaf, label string, on bool) {
		val := "on"
		if on {
			val = "off"
		}
		items = append(items, menuItem{Label: label + ": " + onOff(on), Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": leaf, "value": val}})
		}})
	}
	toggle("background", m.T("后台运行", "Run in background"), e.St.Background)
	toggle("network", m.T("网络", "Network"), e.St.Grants.Network)
	toggle("camera", m.T("相机", "Camera"), e.St.Grants.Camera)
	toggle("mic", m.T("麦克风", "Microphone"), e.St.Grants.Mic)
	if !e.App.Ours && v.data.Snapshot.InputMethods {
		toggle("input", m.T("输入法", "Input methods"), e.St.Grants.Input)
	}
	if !e.App.Ours {
		toggle("keyboard", m.T("直接键盘", "Direct keyboard"), e.St.Grants.Keyboard)
	}
	items = append(items,
		menuItem{Label: m.T("重载 Gh0st shell 配置", "Reload Gh0st shell config"), Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/apps/reload", Body: map[string]any{}})
		}},
		menuItem{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	)
	return items
}
func (v *appDetailView) Typing() bool                  { return false }
func (v *appDetailView) Footer(m *Model) [][2]string   { return nil }
func (v *appDetailView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *appDetailView) Keys(m *Model, k string) (bool, tea.Cmd) {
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
	case k == "p":
		if e, ok := v.app(); ok && v.data != nil && v.data.Snapshot.Gh0stOS {
			act := "pin"
			if e.St.Pinned {
				act = "unpin"
			}
			return true, m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": act}})
		}
	default:
		return false, nil
	}
	return true, nil
}

// --- store (read-only) -------------------------------------------------------

type storeView struct {
	data    *apiStore
	err     error
	loading bool
	sel     int
	top     int
	filter  filterState
}

func newStoreView() *storeView { return &storeView{loading: true} }
func (v *storeView) Title(m *Model) string {
	return m.T("M5 Store（只读）", "M5 Store (read-only)")
}
func (v *storeView) Right(m *Model) string {
	if v.data != nil {
		return fmt.Sprintf("%d", len(v.filtered()))
	}
	return "store"
}
func (v *storeView) Init(m *Model) tea.Cmd { return fetchStoreCmd(m.client, string(m.lang)) }
func (v *storeView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *storeView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if sm, ok := msg.(storeMsg); ok {
		v.loading = false
		v.err = sm.err
		if sm.err == nil {
			v.data = sm.data
			if n := len(v.filtered()); v.sel >= n {
				v.sel = maxInt(0, n-1)
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *storeView) filtered() []storeRow {
	if v.data == nil || v.data.View.Catalog == nil {
		return nil
	}
	out := make([]storeRow, 0, len(v.data.View.Catalog.Apps))
	for _, a := range v.data.View.Catalog.Apps {
		if !matchesQuery([]string{a.Title, a.Package, a.Summary, a.Author, a.Category}, v.filter.text) {
			continue
		}
		inst := v.data.View.Installed[a.Package]
		hasUpd := false
		for _, u := range v.data.View.Updates {
			if u == a.Package {
				hasUpd = true
			}
		}
		out = append(out, storeRow{App: a, Installed: inst, HasUpdate: hasUpd})
	}
	return out
}
func (v *storeView) current() (storeRow, bool) {
	list := v.filtered()
	if v.sel < 0 || v.sel >= len(list) {
		return storeRow{}, false
	}
	return list[v.sel], true
}
func (v *storeView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	var rows []row
	head := m.T("只读目录 · 安装、卸载与更新在设备 M5 Store 中完成", "Read-only catalog · install, remove and update in the device M5 Store")
	if !v.data.Gh0stOS {
		head = m.T("原厂 Cardputer Zero 系统使用设备上的 App Store", "Stock Cardputer Zero system uses the device App Store")
	}
	rows = append(rows, mkRow(" "+clip(head, w-2), style{fg: cGrey, bg: cNone}))
	if v.filter.active || v.filter.text != "" {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(v.filtered()), w, m.tr))
	}
	list := v.filtered()
	if len(list) == 0 {
		rows = append(rows, emptyRows(m.T("没有匹配的应用（尚未同步目录时在设备 Store 刷新）", "No matching apps (refresh the catalog in the device Store if empty)"), w, cGrey)...)
		return rows
	}
	listH := h - len(rows)
	if listH < 1 {
		listH = 1
	}
	v.sel = moveSel(v.sel, 0, len(list))
	v.top = clampScroll(v.sel, v.top, listH, len(list))
	for i := v.top; i < len(list) && len(rows) < h; i++ {
		r := list[i]
		sel := i == v.sel
		bg := cNone
		if sel {
			bg = bgSel
		}
		cur := " "
		if sel {
			cur = glyphCursor
		}
		row := row{bg: bg}
		row.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
		name := r.App.Title
		state := "-"
		if r.Installed != "" {
			state = "v" + r.Installed
			if r.HasUpdate {
				state += " ↑"
			}
		}
		stateW := 10
		nameW := w - 2 - stateW - 2
		if nameW < 8 {
			nameW = 8
		}
		row.add(pad(name, nameW, false), style{fg: cWhite, bg: bg, bold: sel})
		row.add(" "+pad(state, stateW, false), style{fg: cGrey, bg: bg})
		rows = append(rows, row)
	}
	return rows
}
func (v *storeView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("详情|详", "Info"), act: func(m *Model) tea.Cmd { return v.openDetail(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("打开详情", "Open details"), Hint: "Enter", Action: func(m *Model) tea.Cmd { return v.openDetail(m) }},
				{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *storeView) openDetail(m *Model) tea.Cmd {
	r, ok := v.current()
	if !ok {
		return nil
	}
	return m.push(newStoreDetailView(r.App.Package))
}
func (v *storeView) Typing() bool { return v.filter.active }
func (v *storeView) Footer(m *Model) [][2]string {
	return [][2]string{{"Enter", m.T("完成", "done")}, {"4", m.T("返回", "back")}}
}
func (v *storeView) Back(m *Model) (bool, tea.Cmd) {
	if v.filter.active || v.filter.text != "" {
		v.filter.active, v.filter.text = false, ""
		v.sel, v.top = 0, 0
		return true, nil
	}
	return false, nil
}
func (v *storeView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if v.filter.active {
		return filterStateKey(&v.filter, m, k, &v.sel, &v.top, len(v.filtered()))
	}
	switch {
	case isUp(k):
		v.sel = moveSel(v.sel, -1, len(v.filtered()))
		return true, nil
	case isDown(k):
		v.sel = moveSel(v.sel, 1, len(v.filtered()))
		return true, nil
	case isPgUp(k):
		v.sel = moveSel(v.sel, -6, len(v.filtered()))
		return true, nil
	case isPgDn(k):
		v.sel = moveSel(v.sel, 6, len(v.filtered()))
		return true, nil
	case k == "/":
		v.filter.active = true
		return true, nil
	case k == "r":
		return true, v.Refresh(m)
	case isOK(k):
		return true, v.openDetail(m)
	}
	return false, nil
}

type storeDetailView struct {
	pkg     string
	mirror  string
	data    *apiStore
	err     error
	loading bool
	scroll  int
}

func newStoreDetailView(pkg string) *storeDetailView {
	return &storeDetailView{pkg: pkg, loading: true}
}
func (v *storeDetailView) entry() (gh0st.StoreApp, bool) {
	if v.data == nil || v.data.View.Catalog == nil {
		return gh0st.StoreApp{}, false
	}
	return v.data.View.Catalog.Find(v.pkg)
}
func (v *storeDetailView) Title(m *Model) string {
	if a, ok := v.entry(); ok {
		return a.Title
	}
	return v.pkg
}
func (v *storeDetailView) Right(m *Model) string { return m.T("Store", "Store") }
func (v *storeDetailView) Init(m *Model) tea.Cmd { return fetchStoreCmd(m.client, string(m.lang)) }
func (v *storeDetailView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *storeDetailView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if sm, ok := msg.(storeMsg); ok {
		v.loading = false
		v.err = sm.err
		if sm.err == nil {
			v.data = sm.data
		}
		return true, nil
	}
	return false, nil
}
func (v *storeDetailView) installedApp() (gh0st.App, gh0st.AppState, bool) {
	if v.data == nil || v.data.Snapshot.Gh0stOS != true {
		return gh0st.App{}, gh0st.AppState{}, false
	}
	a, ok := v.entry()
	if !ok || v.data.View.Installed[a.Package] == "" {
		return gh0st.App{}, gh0st.AppState{}, false
	}
	return gh0st.FindStoreApp(v.data.Snapshot, a.Package, a.Desktop)
}
func (v *storeDetailView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	a, ok := v.entry()
	if !ok {
		return emptyRows(m.T("目录中没有该应用", "App not in the catalog"), w, cYellow)
	}
	installed := v.data.View.Installed[a.Package]
	update := "-"
	if installed != "" && gh0st.NewerDebVersion(a.Version, installed) {
		update = m.T("可更新到 ", "update to ") + a.Version
	}
	pairs := [][2]string{
		{"Package", a.Package},
		{m.T("版本", "Version"), a.Version},
		{m.T("已安装", "Installed"), defaultStr(installed, "-")},
		{m.T("更新", "Update"), update},
		{m.T("分类", "Category"), defaultStr(a.Category, "-")},
		{m.T("作者", "Author"), defaultStr(a.Author, "-")},
		{m.T("说明", "Summary"), defaultStr(a.Summary, "-")},
	}
	if about := v.data.View.About[a.Package]; about.Description != "" {
		pairs = append(pairs, [2]string{m.T("详情", "About"), about.Description})
	}
	rows := kvRows(m, pairs, w, 12)
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(m.T("只读视图：安装、卸载与更新由设备上的 M5 Store 完成（由 Gh0st OS 系统认证处理），wisputer 不收集密码也不调用 helper。",
		"Read-only view: install, remove and update are performed by the device M5 Store (handled by Gh0st OS authorization); wisputer collects no password and calls no privileged helper."), w-2) {
		rows = append(rows, textRow(" "+l, cGrey, cNone))
	}
	if !v.data.Gh0stOS {
		rows = append(rows, errorRows(m, errors.New(m.T("原厂 Cardputer Zero 系统使用设备上的 App Store。", "Stock Cardputer Zero uses the device App Store.")), w)...)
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
func (v *storeDetailView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("设置|设", "Set"), act: func(m *Model) tea.Cmd { return v.openSettings(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("应用设置（用户配置）", "App settings (user config)"), Action: func(m *Model) tea.Cmd { return v.openSettings(m) }},
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *storeDetailView) openSettings(m *Model) tea.Cmd {
	if a, _, ok := v.installedApp(); ok {
		return m.push(newAppDetailView(a.Stem))
	}
	return m.setFlash(m.T("应用未安装或没有对应的启动器条目", "App is not installed or has no launcher entry"), cYellow)
}
func (v *storeDetailView) Typing() bool                  { return false }
func (v *storeDetailView) Footer(m *Model) [][2]string   { return nil }
func (v *storeDetailView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *storeDetailView) Keys(m *Model, k string) (bool, tea.Cmd) {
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

// --- packages (read-only) ----------------------------------------------------

type packagesView struct {
	data    *apiPackages
	err     error
	loading bool
	sel     int
	top     int
	filter  filterState
}

func newPackagesView() *packagesView { return &packagesView{loading: true} }
func (v *packagesView) Title(m *Model) string {
	return m.T("软件包与更新（只读）", "Packages & Updates (read-only)")
}
func (v *packagesView) Right(m *Model) string {
	if v.data == nil {
		return "packages"
	}
	return fmt.Sprintf("%d / %d", len(v.filtered()), v.data.TotalInstalled)
}
func (v *packagesView) Init(m *Model) tea.Cmd { return fetchPackagesCmd(m.client, string(m.lang), "") }
func (v *packagesView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *packagesView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if pm, ok := msg.(packagesMsg); ok {
		v.loading = false
		v.err = pm.err
		if pm.err == nil {
			v.data = pm.data
			if n := len(v.filtered()); v.sel >= n {
				v.sel = maxInt(0, n-1)
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *packagesView) filtered() []apiPackage {
	if v.data == nil {
		return nil
	}
	var out []apiPackage
	for _, p := range v.data.Packages {
		if !matchesQuery([]string{p.Name, p.Version, p.Summary}, v.filter.text) {
			continue
		}
		out = append(out, p)
	}
	return out
}
func (v *packagesView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	var rows []row
	head := m.Tf("只读软件包列表 · 系统更新只读状态: %s · %d 个可更新", "Read-only package list · update state: %s · %d available",
		v.data.UpdateText, len(v.data.Update.Packages))
	if !v.data.Gh0stOS {
		head = m.T("只读软件包列表 · 原厂系统更新在设备设置中完成", "Read-only package list · stock updates are done in device Settings")
	}
	rows = append(rows, mkRow(" "+clip(head, w-2), style{fg: cGrey, bg: cNone}))
	if v.filter.active || v.filter.text != "" {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(v.filtered()), w, m.tr))
	}
	list := v.filtered()
	if len(list) == 0 {
		rows = append(rows, emptyRows(m.T("没有匹配的软件包", "No matching packages"), w, cGrey)...)
		return rows
	}
	listH := h - len(rows)
	if listH < 1 {
		listH = 1
	}
	v.sel = moveSel(v.sel, 0, len(list))
	v.top = clampScroll(v.sel, v.top, listH, len(list))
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
		nameW := 20
		if w < 56 {
			nameW = 18
		}
		verW := 11
		r.add(pad(p.Name, nameW, false), style{fg: cWhite, bg: bg, bold: sel})
		r.add(" "+pad(p.Version, verW, false), style{fg: cGrey, bg: bg})
		rem := w - 2 - nameW - verW - 2
		if rem > 0 {
			sum := p.Summary
			if p.Protected {
				sum += " [" + m.T("受保护", "protected") + "]"
			}
			r.add(" "+clip(sum, rem), style{fg: cGrey, bg: bg})
		}
		rows = append(rows, r)
	}
	return rows
}
func (v *packagesView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("过滤|滤", "Find"), act: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *packagesView) Typing() bool { return v.filter.active }
func (v *packagesView) Footer(m *Model) [][2]string {
	return [][2]string{{"Enter", m.T("完成", "done")}, {"4", m.T("返回", "back")}}
}
func (v *packagesView) Back(m *Model) (bool, tea.Cmd) {
	if v.filter.active || v.filter.text != "" {
		v.filter.active, v.filter.text = false, ""
		v.sel, v.top = 0, 0
		return true, nil
	}
	return false, nil
}
func (v *packagesView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if v.filter.active {
		return filterStateKey(&v.filter, m, k, &v.sel, &v.top, len(v.filtered()))
	}
	switch {
	case isUp(k):
		v.sel = moveSel(v.sel, -1, len(v.filtered()))
		return true, nil
	case isDown(k):
		v.sel = moveSel(v.sel, 1, len(v.filtered()))
		return true, nil
	case isPgUp(k):
		v.sel = moveSel(v.sel, -6, len(v.filtered()))
		return true, nil
	case isPgDn(k):
		v.sel = moveSel(v.sel, 6, len(v.filtered()))
		return true, nil
	case k == "/":
		v.filter.active = true
		return true, nil
	case k == "r":
		return true, v.Refresh(m)
	}
	return false, nil
}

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
	if v.source == "system" {
		return m.T("系统日志", "System journal")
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
	if lm, ok := msg.(logsMsg); ok {
		v.loading = false
		v.err = lm.err
		if lm.err == nil {
			v.data = lm.data
			v.scroll = maxInt(0, len(v.data.Lines)-6)
		}
		return true, nil
	}
	return false, nil
}
func (v *logsView) switchSource(m *Model) tea.Cmd {
	if v.source == "user" {
		v.source = "system"
	} else {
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
		msg := m.T("无法读取该日志：", "Cannot read this journal: ") + v.data.Message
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
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("来源|源", "Source|Src"), act: func(m *Model) tea.Cmd { return v.switchSource(m) }},
		{slot: 3, label: m.T("右移|右", "Right|R"), act: func(m *Model) tea.Cmd { v.PanX(12); return nil }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("切换 用户 / 系统 日志", "Switch user / system journal"), Hint: "s", Action: func(m *Model) tea.Cmd { return v.switchSource(m) }},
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

// --- about -------------------------------------------------------------------

type aboutView struct {
	data    *apiSystem
	err     error
	loading bool
	scroll  int
}

func newAboutView() *aboutView             { return &aboutView{loading: true} }
func (v *aboutView) Title(m *Model) string { return m.T("关于 wisputer", "About wisputer") }
func (v *aboutView) Right(m *Model) string { return "about" }
func (v *aboutView) Init(m *Model) tea.Cmd { return fetchSystemCmd(m.client, string(m.lang)) }
func (v *aboutView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *aboutView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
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
func (v *aboutView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	d := v.data
	tls := m.T("关闭（HTTP 明文，仅限受信局域网）", "off (plain HTTP; trusted LAN only)")
	if d.TLS {
		tls = m.T("开启 (HTTPS)", "on (HTTPS)")
	}
	lang := "中文"
	if m.lang != "zh" {
		lang = "English"
	}
	platform := m.T("原厂 Cardputer Zero 系统（APPLaunch）", "Stock Cardputer Zero system (APPLaunch)")
	if d.Gh0stOS {
		platform = "Gh0st OS"
	}
	pairs := [][2]string{
		{"wisputer", d.Version},
		{m.T("主机", "Host"), d.Hostname},
		{m.T("平台", "Platform"), platform},
		{m.T("Web 面板", "Web panel"), v.webStateText(m)},
		{m.T("监听", "Listen"), d.Listen},
		{"TLS", tls},
	}
	if d.TLS {
		cert := m.T("已启用", "enabled")
		if d.TLSCert != nil {
			if d.TLSCert.Error != "" {
				cert = m.T("证书不可读: ", "certificate unreadable: ") + d.TLSCert.Error
			} else {
				exp := time.Unix(d.TLSCert.NotAfter, 0).Format("2006-01-02 15:04")
				fp := d.TLSCert.Fingerprint
				if len(fp) > 12 {
					fp = fp[:12] + "…"
				}
				cert = m.T("有效至 ", "valid until ") + exp + " · " + fp
			}
		}
		source := m.T("自有证书", "own certificate")
		if d.TLSTailscale {
			source = m.T("Tailscale · 按 c 续期", "Tailscale · press c to renew")
		}
		pairs = append(pairs, [2]string{m.T("TLS 证书", "TLS cert"), cert + " · " + source})
	}
	pairs = append(pairs, [2]string{m.T("界面语言", "Language"), lang + " · " + m.T("按 l 切换", "press l to switch")})
	rows := kvRows(m, pairs, w, 12)
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(m.T("TUI 通过本机 Unix socket 连接 daemon，不依赖 Web 面板。按 7 或 w 开关 Web 面板；按 c 续期 Tailscale 证书；按 l 切换语言。wisputer 不请求设备密码，也不使用提权命令或补丁。",
		"The TUI talks to the daemon over the local Unix socket and does not depend on the web panel. Press 7 or w to switch the web panel; press c to renew the Tailscale certificate; press l to change language. wisputer requests no device password and uses no privilege-escalation commands or patches."), w-2) {
		rows = append(rows, textRow(" "+l, cGrey, cNone))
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
func (v *aboutView) webStateText(m *Model) string {
	if v.data == nil {
		return "-"
	}
	d := v.data
	if d.Web.Running {
		return m.T("运行中", "running") + " · " + d.Web.Scheme + "://" + d.Web.Listen
	}
	if d.Web.Error != "" {
		return m.T("启动失败: ", "failed: ") + d.Web.Error
	}
	if !d.Web.Enabled {
		return m.T("已关闭（按 7 开启）", "off (press 7 to turn on)")
	}
	return m.T("已停止（按 7 开启）", "stopped (press 7 to turn on)")
}
func (v *aboutView) webToggleLabel(m *Model) string {
	if v.data == nil {
		return m.T("Web 面板", "Web")
	}
	if v.data.Web.Running {
		return m.T("关闭 Web|Web 关", "Web off|Web")
	}
	if v.data.Web.Error != "" {
		return m.T("重试 Web|Web 重试", "Web retry|Web")
	}
	return m.T("开启 Web|Web 开", "Web on|Web")
}
func (v *aboutView) toggleWeb(m *Model) tea.Cmd {
	wantOn := true
	if v.data != nil && v.data.Web.Running {
		wantOn = false
	}
	if !wantOn {
		return m.push(newConfirmView(m.T("关闭 Web 面板？", "Turn off the web panel?"),
			m.T("浏览器访问会停止，本地 socket 与 TUI 继续运行。之后可在本页按 7 重新开启，或运行 wisputer web on。",
				"Browser access stops; the local socket and TUI keep running. Press 7 on this page or run wisputer web on to enable it again."),
			func(m *Model) tea.Cmd {
				return m.runAction(&pendingAction{Path: "/api/web/toggle", Body: map[string]any{"enabled": false}})
			}))
	}
	return m.runAction(&pendingAction{Path: "/api/web/toggle", Body: map[string]any{"enabled": true}})
}
func (v *aboutView) renewCert(m *Model) tea.Cmd {
	if v.data == nil || !v.data.TLS || !v.data.TLSTailscale {
		return m.setFlash(m.T("仅启用 Tailscale 证书时可续期", "Renewal is available only with a Tailscale certificate"), cYellow)
	}
	return m.push(newConfirmView(m.T("立即续期 TLS 证书？", "Renew the TLS certificate now?"),
		m.T("调用 tailscale cert 为设备 MagicDNS 名称获取新证书并原子替换现有文件。守护进程在下次 TLS 握手读取新证书，无需重启。",
			"Calls tailscale cert for the device's MagicDNS name and atomically replaces the certificate files. The daemon reads them on the next TLS handshake without a restart."),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/cert/refresh", Body: map[string]any{}})
		}))
}
func (v *aboutView) menu(m *Model) []menuItem {
	items := []menuItem{
		{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{Label: v.webToggleLabel(m) + m.T("（Web 面板开关）", " (web panel switch)"), Hint: "w", Action: func(m *Model) tea.Cmd { return v.toggleWeb(m) }},
	}
	if v.data != nil && v.data.TLS && v.data.TLSTailscale {
		items = append(items, menuItem{Label: m.T("续期 TLS 证书 (Tailscale)", "Renew TLS certificate (Tailscale)"), Hint: "c", Action: func(m *Model) tea.Cmd { return v.renewCert(m) }})
	}
	items = append(items,
		menuItem{Label: m.T("切换语言 (中文/English)", "Switch language (中文/English)"), Hint: "l", Action: func(m *Model) tea.Cmd { return m.toggleLang() }},
		menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	)
	return items
}
func (v *aboutView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("语言", "Language|Lang"), act: func(m *Model) tea.Cmd { return m.toggleLang() }},
		{slot: 3, label: v.webToggleLabel(m), act: func(m *Model) tea.Cmd { return v.toggleWeb(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, m.T("关于 wisputer", "About wisputer"), v.menu(m)))
		}},
	}
}
func (v *aboutView) Typing() bool                  { return false }
func (v *aboutView) Footer(m *Model) [][2]string   { return nil }
func (v *aboutView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *aboutView) Keys(m *Model, k string) (bool, tea.Cmd) {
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
	}
	switch k {
	case "r":
		return true, v.Refresh(m)
	case "w":
		return true, v.toggleWeb(m)
	case "c":
		return true, v.renewCert(m)
	case "l", "L":
		return true, m.toggleLang()
	}
	return false, nil
}

func (m *Model) onOffLabel(on bool) string {
	if on {
		return m.T("开", "on")
	}
	return m.T("关", "off")
}
