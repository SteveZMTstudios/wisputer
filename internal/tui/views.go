package tui

import (
	"context"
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
	if ok := asAPI(err, &ae); ok {
		if ae.Code == "locked" && ae.RetryIn > 0 {
			return m.Tf("暂时锁定，%d 秒后重试：%s", "Locked for %d s: %s", ae.RetryIn, ae.Message)
		}
		return ae.Message
	}
	if strings.Contains(err.Error(), "no such file") || strings.Contains(err.Error(), "connection refused") ||
		strings.Contains(err.Error(), "dial unix") {
		return m.T("无法连接 wisputer daemon（本地 socket 不可用）：", "Cannot reach the wisputer daemon (local socket unavailable): ") + err.Error()
	}
	return err.Error()
}

func asAPI(err error, target **APIError) bool {
	for e := err; e != nil; {
		if ae, ok := e.(*APIError); ok {
			*target = ae
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := e.(unwrapper)
		if !ok {
			break
		}
		e = u.Unwrap()
	}
	return false
}

// --- shared row builders -----------------------------------------------------

// kvRows lays out label/value pairs (like the Peers details page) wrapped to w.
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

// --- helpers -----------------------------------------------------------------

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

// filterState is a Peers-style "/" filter line.
type filterState struct {
	active bool
	text   string
}

func (f *filterState) key(m *Model, k string, sel, top *int, count func() int) (handled bool, cmd tea.Cmd) {
	n := count()
	switch {
	case k == "esc" || k == "left" || (k == "backspace" && f.text == ""):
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

// --- apps list ---------------------------------------------------------------

type appEntry struct {
	App gh0st.App
	St  gh0st.AppState
}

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
	switch msg := msg.(type) {
	case appsMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
			if n := len(v.filtered()); v.sel >= n {
				v.sel = maxInt(0, n-1)
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *appsView) filtered() []appEntry {
	var out []appEntry
	if v.data == nil {
		return out
	}
	q := v.filter.text
	for _, a := range v.data.Snapshot.Apps {
		if a.NoDisplay && !a.Ours {
			continue
		}
		if !matchesQuery([]string{a.Name, a.Stem, a.Comment, a.Exec}, q) {
			continue
		}
		out = append(out, appEntry{App: a, St: v.data.Snapshot.States[a.Stem]})
	}
	return out
}
func (v *appsView) current() *appEntry {
	list := v.filtered()
	if v.sel < 0 || v.sel >= len(list) {
		return nil
	}
	return &list[v.sel]
}
func (v *appsView) ctl() bool     { return v.data != nil && v.data.CtlAvailable }
func (v *appsView) gh0stOS() bool { return v.data != nil && v.data.Gh0stOS }

func (v *appsView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	showFilter := v.filter.active || v.filter.text != ""
	bodyH := h
	if showFilter {
		bodyH--
	}
	if bodyH < 1 {
		bodyH = 1
	}
	list := v.filtered()
	var rows []row
	if len(list) == 0 {
		msg := m.T("没有应用", "No apps")
		if v.gh0stOS() && !v.ctl() {
			msg = m.T("没有应用（shell 控制补丁未安装）", "No apps (shell control patch not installed)")
		}
		rows = emptyRows(msg, w, cGrey)
	} else {
		v.sel = moveSel(v.sel, 0, len(list))
		v.top = clampScroll(v.sel, v.top, bodyH, len(list))
		nameW := 20
		stateW := 9
		if w < 55 {
			nameW = 18
			stateW = 8
		}
		if w > 70 {
			nameW = 26
		}
		flagW := w - 3 - nameW - 1 - stateW - 1
		if flagW < 4 {
			flagW = 4
		}
		for i := v.top; i < len(list) && len(rows) < bodyH; i++ {
			e := list[i]
			sel := i == v.sel
			bg := cNone
			if sel {
				bg = bgSel
			}
			r := row{bg: bg}
			cur := " "
			if sel {
				cur = glyphCursor
			}
			r.add(cur, style{fg: cLtBlue, bg: bg, bold: true})
			dot := glyphOff
			dotCol := cGrey
			stateWord, stateCol := m.stateText(e.St.Running)
			switch e.St.Running {
			case "running":
				dot, dotCol = glyphOn, cGreen
			case "paused":
				dot, dotCol = glyphOn, cYellow
			case "stopped":
				dot, dotCol = glyphOff, cGrey
			default:
				dot, dotCol = glyphOff, cGrey
			}
			r.add(dot, style{fg: dotCol, bg: bg})
			r.add(" "+pad(e.App.Name, nameW, false), style{fg: cWhite, bg: bg, bold: sel})
			if v.gh0stOS() {
				r.add(" "+pad(stateWord, stateW, false), style{fg: stateCol, bg: bg})
				var flagTxt string
				var flagCol = cGrey
				if e.St.Isolation == "unsandboxed" {
					flagTxt, flagCol = m.T("无沙箱", "unsandboxed"), cRed
				} else if e.St.Isolation == "built_in" {
					flagTxt, flagCol = m.T("内置", "built-in"), cLtBlue
				} else if e.St.Pinned {
					flagTxt, flagCol = m.T("置顶", "pinned"), cYellow
				} else if e.St.Background {
					flagTxt, flagCol = m.T("后台", "bg"), cGreen
				}
				r.add(" "+clip(flagTxt, flagW), style{fg: flagCol, bg: bg})
			} else {
				r.add(" "+clip(m.T("原厂 Cardputer Zero", "stock Cardputer Zero"), maxInt(w-3-nameW, 8)), style{fg: cGrey, bg: bg})
			}
			rows = append(rows, r)
		}
	}
	for len(rows) < bodyH {
		rows = append(rows, row{bg: cNone})
	}
	if showFilter {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(list), w, m.tr))
	}
	return rows
}

func (v *appsView) Chips(m *Model) []chip {
	menuChip := chip{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, m.T("应用", "Apps"), v.menu(m))) }}
	if !v.gh0stOS() {
		return []chip{
			{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
			menuChip,
		}
	}
	canCtl := v.ctl()
	openLabel := m.T("打开|开", "Open")
	stopLabel := m.T("停止", "Stop")
	openChip := chip{slot: 1, label: openLabel, style: "off"}
	stopChip := chip{slot: 2, label: stopLabel, style: "off"}
	pinLabel := m.T("置顶", "Pin")
	cur := v.current()
	if cur != nil {
		if cur.St.Pinned {
			pinLabel = m.T("取消置顶|取消", "Unpin|Unp")
		}
		if canCtl {
			openChip = chip{slot: 1, label: openLabel, style: "main", act: func(m *Model) tea.Cmd {
				if e := v.current(); e != nil {
					return m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": "open"}})
				}
				return nil
			}}
			stopChip = chip{slot: 2, label: stopLabel, style: "danger", act: func(m *Model) tea.Cmd {
				if e := v.current(); e != nil {
					return m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": "stop"}})
				}
				return nil
			}}
		} else {
			openChip.act = func(m *Model) tea.Cmd {
				return m.setFlash(m.T("需要 gh0st-shell 控制补丁", "needs the gh0st-shell control patch"), cYellow)
			}
			openChip.style = ""
		}
	}
	pinChip := chip{slot: 3, label: pinLabel, style: "off"}
	if cur != nil {
		pinChip.style = ""
		pinChip.act = func(m *Model) tea.Cmd { return v.togglePin(m) }
	}
	return []chip{openChip, stopChip, pinChip, menuChip}
}
func (v *appsView) togglePin(m *Model) tea.Cmd {
	e := v.current()
	if e == nil {
		return nil
	}
	act := "pin"
	if e.St.Pinned {
		act = "unpin"
	}
	return m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": act}})
}
func (v *appsView) menu(m *Model) []menuItem {
	items := []menuItem{}
	if e := v.current(); e != nil {
		items = append(items, menuItem{Label: m.T("详情", "Details"), Hint: "d", Action: func(m *Model) tea.Cmd { return m.push(newAppDetailView(e.App.Stem)) }})
		if v.gh0stOS() {
			items = append(items,
				menuItem{Label: m.T("打开 / 聚焦", "Open / focus"), Hint: "o", Action: func(m *Model) tea.Cmd {
					return m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": "open"}})
				}},
				menuItem{Label: m.T("停止", "Stop"), Hint: "t", Action: func(m *Model) tea.Cmd {
					return m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": "stop"}})
				}},
				menuItem{Label: m.T("置顶 / 取消置顶", "Pin / unpin"), Hint: "p", Action: func(m *Model) tea.Cmd { return v.togglePin(m) }},
			)
		}
	}
	items = append(items,
		menuItem{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
		menuItem{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
	)
	if v.gh0stOS() {
		items = append(items, menuItem{Label: m.T("重新加载 shell 配置 (SIGHUP)", "Reload shell config (SIGHUP)"), Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/apps/reload", Body: map[string]any{}})
		}})
	}
	items = append(items, menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }})
	return items
}
func (v *appsView) Typing() bool { return v.filter.active }
func (v *appsView) Footer(m *Model) [][2]string {
	keys := m.T("Enter 完成", "Enter done")
	if v.filter.text == "" {
		keys += m.T("  Del 返回", "  Del back")
	}
	return [][2]string{{keys, ""}}
}
func (v *appsView) Back(m *Model) (bool, tea.Cmd) {
	if v.filter.text != "" || v.filter.active {
		v.filter.active, v.filter.text = false, ""
		return true, nil
	}
	return false, nil
}
func (v *appsView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if v.filter.active {
		return v.filter.key(m, k, &v.sel, &v.top, func() int { return len(v.filtered()) })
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
	case isOK(k) || k == "d":
		if e := v.current(); e != nil {
			return true, m.push(newAppDetailView(e.App.Stem))
		}
		return true, nil
	case k == "o":
		if v.gh0stOS() {
			if e := v.current(); e != nil {
				return true, m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": "open"}})
			}
		}
	case k == "t":
		if v.gh0stOS() {
			if e := v.current(); e != nil {
				return true, m.runAction(&pendingAction{Path: "/api/apps/" + e.App.Stem + "/action", Body: map[string]any{"action": "stop"}})
			}
		}
	case k == "p":
		if v.gh0stOS() {
			return true, v.togglePin(m)
		}
	case k == "r":
		return true, v.Refresh(m)
	}
	return false, nil
}

// --- app detail --------------------------------------------------------------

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
func (v *appDetailView) app() (*appEntry, bool) {
	if v.data == nil {
		return nil, false
	}
	a, ok := gh0st.FindStem(v.data.Snapshot.Apps, v.stem)
	if !ok {
		return nil, false
	}
	return &appEntry{App: a, St: v.data.Snapshot.States[a.Stem]}, true
}
func (v *appDetailView) gh0stOS() bool { return v.data != nil && v.data.Gh0stOS }
func (v *appDetailView) Title(m *Model) string {
	if e, ok := v.app(); ok {
		return e.App.Name
	}
	return m.T("应用详情", "App details")
}
func (v *appDetailView) Right(m *Model) string {
	if v.data != nil {
		if v.data.CtlAvailable {
			return m.T("控制可用", "ctl on")
		}
		return m.T("无控制补丁", "ctl off")
	}
	return "app"
}
func (v *appDetailView) Init(m *Model) tea.Cmd { return fetchAppsCmd(m.client, string(m.lang)) }
func (v *appDetailView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *appDetailView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case appsMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
		}
		return true, nil
	}
	return false, nil
}
func (v *appDetailView) action(act string, extra map[string]any) *pendingAction {
	body := map[string]any{"action": act}
	for k, val := range extra {
		body[k] = val
	}
	return &pendingAction{Path: "/api/apps/" + v.stem + "/action", Body: body}
}
func (v *appDetailView) run(m *Model, act string, extra map[string]any) tea.Cmd {
	return m.runAction(v.action(act, extra))
}
func (v *appDetailView) confirmIsolationOff(m *Model) tea.Cmd {
	return m.push(newConfirmView(m.T("关闭沙箱隔离？", "Turn isolation off?"),
		m.T("关闭后该应用可以读取 ~/.ssh、其它应用数据与所有输入设备。修改会写入 /etc/gh0st/unsandboxed，并从该应用下次启动起生效。之后仍可在此重新开启（同样需要密码）。",
			"With isolation off this app can read ~/.ssh, other apps' data and every input device. The change is written to /etc/gh0st/unsandboxed and takes effect on the app's next start. You can re-enable it here later (also password-protected)."),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/apps/" + v.stem + "/action", Body: map[string]any{"action": "isolation", "value": "off"},
				Tool: "helper", Reason: m.T("关闭沙箱隔离需要设备密码（gh0st-helper 校验）。", "Turning isolation off requires the device password (checked by gh0st-helper).")})
		}))
}
func (v *appDetailView) toggleGrant(m *Model, leaf string, on bool) tea.Cmd {
	if leaf == "isolation" {
		if !on {
			return v.confirmIsolationOff(m)
		}
		return v.run(m, "isolation", map[string]any{"value": "on"})
	}
	val := "on"
	if on {
		val = "off"
	}
	return v.run(m, leaf, map[string]any{"value": val})
}
func (v *appDetailView) folderInput(m *Model, cur string) *inputView {
	iv := &inputView{title: m.T("主屏文件夹", "Home folder"), prompt: m.T("为应用设置主屏文件夹；留空表示移出文件夹。最长 32 个字符。", "Home folder for this app; leave empty for none. Max 32 characters."), value: cur}
	iv.onSubmit = func(m *Model, val string) tea.Cmd {
		return m.runAction(&pendingAction{Path: "/api/apps/" + v.stem + "/action", Body: map[string]any{"action": "folder", "value": val}})
	}
	return iv
}
func (v *appDetailView) menu(m *Model) []menuItem {
	e, ok := v.app()
	if !ok {
		return []menuItem{{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }}}
	}
	a, s := e.App, e.St
	if !v.gh0stOS() {
		return []menuItem{
			{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
			{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
		}
	}
	var items []menuItem
	onOff := func(on bool) string {
		if on {
			return "→ " + m.T("关", "off")
		}
		return "→ " + m.T("开", "on")
	}
	items = append(items,
		menuItem{Label: m.T("打开 / 聚焦", "Open / focus"), Hint: "o", Action: func(m *Model) tea.Cmd { return v.run(m, "open", nil) }},
		menuItem{Label: m.T("停止", "Stop"), Hint: "t", Action: func(m *Model) tea.Cmd { return v.run(m, "stop", nil) }},
		menuItem{Label: m.T("置顶 / 取消置顶", "Pin / unpin"), Hint: "p", Action: func(m *Model) tea.Cmd {
			act := "pin"
			if s.Pinned {
				act = "unpin"
			}
			return v.run(m, act, nil)
		}},
	)
	if !a.BuiltIn() {
		if s.Isolation == "unsandboxed" {
			items = append(items, menuItem{Label: m.T("重新开启沙箱隔离", "Re-enable sandbox isolation"), Hint: "i", Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "isolation", true) }})
		} else {
			items = append(items, menuItem{Label: m.T("关闭沙箱隔离（危险）", "Turn isolation off (dangerous)"), Hint: "i", Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "isolation", false) }})
		}
	}
	items = append(items,
		menuItem{Label: m.T("网络", "Network") + ": " + m.onOffLabel(s.Grants.Network) + " " + onOff(s.Grants.Network), Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "network", s.Grants.Network) }},
		menuItem{Label: m.T("相机", "Camera") + ": " + m.onOffLabel(s.Grants.Camera) + " " + onOff(s.Grants.Camera), Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "camera", s.Grants.Camera) }},
		menuItem{Label: m.T("麦克风", "Microphone") + ": " + m.onOffLabel(s.Grants.Mic) + " " + onOff(s.Grants.Mic), Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "mic", s.Grants.Mic) }},
	)
	if !a.Ours && v.data.Snapshot.InputMethods {
		items = append(items, menuItem{Label: m.T("输入法", "Input methods") + ": " + m.onOffLabel(s.Grants.Input) + " " + onOff(s.Grants.Input), Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "input", s.Grants.Input) }})
	}
	if !a.Ours {
		items = append(items, menuItem{Label: m.T("直接键盘", "Direct keyboard") + ": " + m.onOffLabel(s.Grants.Keyboard) + " " + onOff(s.Grants.Keyboard), Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "keyboard", s.Grants.Keyboard) }})
	}
	items = append(items, menuItem{Label: m.T("后台运行", "Run in background") + ": " + m.onOffLabel(s.Background) + " " + onOff(s.Background), Action: func(m *Model) tea.Cmd {
		val := "on"
		if s.Background {
			val = "off"
		}
		return v.run(m, "background", map[string]any{"value": val})
	}})
	items = append(items, menuItem{Label: m.T("设置文件夹", "Set folder"), Hint: "d", Action: func(m *Model) tea.Cmd { return m.push(v.folderInput(m, s.Folder)) }})
	if a.Asks("nettools") {
		items = append(items, menuItem{Label: m.T("网络工具", "Network tools") + ": " + m.onOffLabel(s.Grants.Nettools) + " " + onOff(s.Grants.Nettools), Action: func(m *Model) tea.Cmd { return v.toggleGrant(m, "nettools", s.Grants.Nettools) }})
	}
	if !a.Ours {
		next := map[string]string{"ask": "always", "always": "never", "never": "ask"}[s.RootAccess]
		items = append(items, menuItem{Label: m.T("Root 权限", "Root access") + ": " + s.RootAccess + " → " + next, Action: func(m *Model) tea.Cmd { return v.run(m, "root", map[string]any{"value": next}) }})
	}
	items = append(items,
		menuItem{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		menuItem{Label: m.T("重新加载 shell 配置", "Reload shell config"), Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/apps/reload", Body: map[string]any{}})
		}},
		menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	)
	return items
}

func (m *Model) onOffLabel(on bool) string {
	if on {
		return m.T("开", "on")
	}
	return m.T("关", "off")
}

func (v *appDetailView) pairs(m *Model) [][2]string {
	e, ok := v.app()
	if !ok {
		return nil
	}
	a, s := e.App, e.St
	src := "APPLaunch"
	if a.Ours {
		src = "Gh0st"
	}
	if !v.gh0stOS() {
		return [][2]string{
			{m.T("标识", "ID"), fmt.Sprintf("%s · %s", a.File, src)},
			{"Exec", a.Exec},
			{m.T("平台", "Platform"), m.T("原厂 Cardputer Zero 系统（APPLaunch）", "Stock Cardputer Zero system (APPLaunch)")},
			{m.T("说明", "Note"), m.T("隔离、Root 权限、权限访问与后台运行设置仅适用于 Gh0st OS。", "Isolation, root access, permissions and background settings apply only to Gh0st OS.")},
		}
	}
	iso := m.T("沙箱中", "sandboxed")
	switch s.Isolation {
	case "built_in":
		iso = m.T("内置（无沙箱）", "built-in (no sandbox)")
	case "unsandboxed":
		iso = m.T("已退出沙箱", "unsandboxed")
	}
	state, _ := m.stateText(s.Running)
	if s.MemoryBytes > 0 {
		state += " · " + humanBytes(s.MemoryBytes)
	}
	pairs := [][2]string{
		{m.T("标识", "ID"), fmt.Sprintf("%s · %s", a.File, src)},
		{m.T("运行", "State"), state},
		{m.T("隔离", "Isolation"), iso},
		{m.T("网络", "Network"), m.onOffLabel(s.Grants.Network)},
		{m.T("相机", "Camera"), m.onOffLabel(s.Grants.Camera)},
		{m.T("麦克风", "Microphone"), m.onOffLabel(s.Grants.Mic)},
	}
	if !a.Ours {
		pairs = append(pairs, [2]string{m.T("输入法", "Input methods"), m.onOffLabel(s.Grants.Input)}, [2]string{m.T("直接键盘", "Direct keyboard"), m.onOffLabel(s.Grants.Keyboard)})
	}
	if a.Asks("nettools") {
		pairs = append(pairs, [2]string{m.T("网络工具", "Network tools"), m.onOffLabel(s.Grants.Nettools)})
	}
	if !a.Ours {
		pairs = append(pairs, [2]string{m.T("Root 权限", "Root access"), s.RootAccess})
	}
	pairs = append(pairs,
		[2]string{m.T("后台", "Background"), m.onOffLabel(s.Background)},
		[2]string{m.T("文件夹", "Folder"), defaultStr(s.Folder, "-")},
		[2]string{m.T("置顶", "Pinned"), m.onOffLabel(s.Pinned)},
		[2]string{"Exec", a.Exec},
	)
	if len(a.Permissions) > 0 {
		pairs = append(pairs, [2]string{"Asks", strings.Join(a.Permissions, ", ")})
	}
	pairs = append(pairs, [2]string{m.T("说明", "Note"), m.T("隔离与权限修改在下次启动生效；helper 密码 5 分钟内复用。", "Isolation and permission changes apply on the next start; the helper password is reused for 5 minutes.")})
	return pairs
}
func (v *appDetailView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	if _, ok := v.app(); !ok {
		return emptyRows(m.T("找不到这个应用", "App not found"), w, cRed)
	}
	rows := kvRows(m, v.pairs(m), w, 16)
	if w < 56 {
		rows = kvRows(m, v.pairs(m), w, 12)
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
func (v *appDetailView) Chips(m *Model) []chip {
	e, ok := v.app()
	if !ok {
		return []chip{{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }}, {slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, m.T("应用", "App"), v.menu(m))) }}}
	}
	if !v.gh0stOS() {
		return []chip{{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }}, {slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, e.App.Name, v.menu(m))) }}}
	}
	ctl := v.data.CtlAvailable
	openStyle := "main"
	if !ctl {
		openStyle = "off"
	}
	pinLabel := m.T("置顶", "Pin")
	if e.St.Pinned {
		pinLabel = m.T("取消置顶|取消", "Unpin|Unp")
	}
	openChip := chip{slot: 1, label: m.T("打开|开", "Open"), style: openStyle, act: func(m *Model) tea.Cmd {
		if !ctl {
			return m.setFlash(m.T("需要 gh0st-shell 控制补丁", "needs the gh0st-shell control patch"), cYellow)
		}
		return v.run(m, "open", nil)
	}}
	stopChip := chip{slot: 2, label: m.T("停止", "Stop"), style: "danger", act: func(m *Model) tea.Cmd {
		if !ctl {
			return m.setFlash(m.T("需要 gh0st-shell 控制补丁", "needs the gh0st-shell control patch"), cYellow)
		}
		return v.run(m, "stop", nil)
	}}
	pinChip := chip{slot: 3, label: pinLabel, act: func(m *Model) tea.Cmd {
		act := "pin"
		if e.St.Pinned {
			act = "unpin"
		}
		return v.run(m, act, nil)
	}}
	menuChip := chip{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, e.App.Name, v.menu(m))) }}
	return []chip{openChip, stopChip, pinChip, menuChip}
}
func (v *appDetailView) Typing() bool                  { return false }
func (v *appDetailView) Footer(m *Model) [][2]string   { return nil }
func (v *appDetailView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *appDetailView) Keys(m *Model, k string) (bool, tea.Cmd) {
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
	if !v.gh0stOS() {
		switch {
		case k == "r":
			return true, v.Refresh(m)
		case isOK(k):
			return true, m.push(newMenuView(m, v.Title(m), v.menu(m)))
		}
		return false, nil
	}
	switch {
	case k == "o":
		return true, v.run(m, "open", nil)
	case k == "t":
		return true, v.run(m, "stop", nil)
	case k == "r":
		return true, v.Refresh(m)
	case k == "i":
		if e, ok := v.app(); ok && !e.App.BuiltIn() {
			return true, v.toggleGrant(m, "isolation", e.St.Isolation == "unsandboxed")
		}
	case k == "d": // f/x are reserved for list navigation (Peers convention)
		if e, ok := v.app(); ok {
			return true, m.push(v.folderInput(m, e.St.Folder))
		}
	case isOK(k):
		// Enter opens the action menu on the detail page (like Peers details).
		return true, m.push(newMenuView(m, v.Title(m), v.menu(m)))
	}
	return false, nil
}

// --- store list --------------------------------------------------------------

type storeView struct {
	data    *apiStore
	err     error
	loading bool
	sel     int
	top     int
	filter  filterState
	mirror  string
}

func newStoreView() *storeView             { return &storeView{loading: true} }
func (v *storeView) Title(m *Model) string { return "M5 Store" }
func (v *storeView) Right(m *Model) string {
	if v.data != nil && v.data.View.Catalog != nil {
		return fmt.Sprintf("%s · %d", v.mirrorLabel(m), len(v.filtered()))
	}
	return v.mirrorLabel(m)
}
func (v *storeView) mirrorLabel(m *Model) string {
	mir := v.mirror
	if mir == "" {
		mir = "auto"
	}
	return mir
}
func (v *storeView) Init(m *Model) tea.Cmd { return fetchStoreCmd(m.client, string(m.lang)) }
func (v *storeView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *storeView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case storeMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
			if v.mirror == "" {
				v.mirror = msg.data.Mirror
			}
			if n := len(v.filtered()); v.sel >= n {
				v.sel = maxInt(0, n-1)
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *storeView) filtered() []gh0st.StoreApp {
	if v.data == nil || v.data.View.Catalog == nil {
		return nil
	}
	var out []gh0st.StoreApp
	for _, a := range v.data.View.Catalog.Apps {
		if matchesQuery([]string{a.Title, a.Package, a.Summary, a.Author, a.Share, a.Category}, v.filter.text) {
			out = append(out, a)
		}
	}
	return out
}
func (v *storeView) current() *gh0st.StoreApp {
	list := v.filtered()
	if v.sel < 0 || v.sel >= len(list) {
		return nil
	}
	return &list[v.sel]
}
func (v *storeView) gh0stOS() bool { return v.data != nil && v.data.Gh0stOS }
func (v *storeView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	if !v.gh0stOS() {
		return emptyRows(m.T("M5 Store 管理仅适用于 Gh0st OS。原厂 Cardputer Zero 系统使用设备上的 App Store 安装、更新或卸载应用。",
			"M5 Store management is available only on Gh0st OS. On the stock Cardputer Zero system, use the App Store on the device to install, update or remove apps."), w, cYellow)
	}
	showFilter := v.filter.active || v.filter.text != ""
	bodyH := h
	if showFilter {
		bodyH--
	}
	if bodyH < 2 {
		bodyH = 2
	}
	list := v.filtered()
	var rows []row
	d := v.data
	// Status line + list.
	var head string
	state := gh0st.StoreOutcomeText(d.View.State.Outcome)
	if d.View.State.Outcome != "" && d.View.State.Outcome != "ok" {
		head = m.T("状态", "state") + ": " + state
		if d.View.State.Detail != "" {
			head += " — " + d.View.State.Detail
		}
	} else if d.View.State.Refreshed > 0 {
		head = m.Tf("上次刷新 %s · %d 个更新", "refreshed %s · %d updates", time.Unix(d.View.State.Refreshed, 0).Format("01-02 15:04"), len(d.View.Updates))
	} else {
		head = m.T("尚无应用列表，按 5 刷新仓库目录", "No app list yet; press 5 to refresh the catalog")
	}
	headStyle := style{fg: cGrey, bg: cNone}
	if d.View.State.Outcome != "" && d.View.State.Outcome != "ok" && d.View.State.Outcome != "none" {
		headStyle.fg = cYellow
	}
	rows = append(rows, mkRow(" "+clip(head, w-2), headStyle))
	listH := bodyH - 1
	if listH < 1 {
		listH = 1
	}
	if len(list) == 0 {
		if d.View.Catalog == nil {
			rows = append(rows, emptyRows(m.T("没有应用目录", "No catalog"), w, cGrey)...)
		} else {
			rows = append(rows, emptyRows(m.T("没有匹配的应用", "No matching apps"), w, cGrey)...)
		}
	} else {
		v.sel = moveSel(v.sel, 0, len(list))
		v.top = clampScroll(v.sel, v.top, listH, len(list))
		nameW := 22
		if w < 56 {
			nameW = 18
		}
		if w > 70 {
			nameW = 28
		}
		verW := 16
		if w < 56 {
			verW = 12
		}
		statusW := w - 3 - nameW - 1 - verW - 1
		if statusW < 3 {
			statusW = 3
		}
		for i := v.top; i < len(list) && len(rows) < bodyH; i++ {
			a := list[i]
			sel := i == v.sel
			bg := cNone
			if sel {
				bg = bgSel
			}
			r := row{bg: bg}
			cur := " "
			if sel {
				cur = glyphCursor
			}
			r.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
			r.add(pad(a.Title, nameW, false), style{fg: cWhite, bg: bg, bold: sel})
			r.add(" "+pad(a.Version, verW, false), style{fg: cGrey, bg: bg})
			inst := d.View.Installed[a.Package]
			upd := inst != "" && gh0st.NewerDebVersion(a.Version, inst)
			mark, mcol := "—", cGrey
			if upd {
				mark, mcol = m.T("可更新", "update"), cOrange()
			} else if inst != "" {
				mark, mcol = m.T("已安装", "installed"), cGreen
			}
			r.add(" "+clip(mark, statusW), style{fg: mcol, bg: bg})
			rows = append(rows, r)
		}
	}
	for len(rows) < bodyH {
		rows = append(rows, row{bg: cNone})
	}
	if showFilter {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(list), w, m.tr))
	}
	return rows
}

// cOrange is yellow in the 16-colour palette (no orange index).
func cOrange() int { return cYellow }

func (v *storeView) cycleMirror(m *Model) tea.Cmd {
	order := []string{"auto", "github", "china"}
	cur := v.mirror
	if cur == "" {
		cur = "auto"
	}
	next := order[0]
	for i, x := range order {
		if x == cur {
			next = order[(i+1)%len(order)]
		}
	}
	v.mirror = next
	return m.setFlash(m.T("镜像: ", "Mirror: ")+next, cGreen)
}
func (v *storeView) menu(m *Model) []menuItem {
	if !v.gh0stOS() {
		return []menuItem{{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }}}
	}
	return []menuItem{
		{Label: m.T("刷新目录", "Refresh catalog"), Hint: "r", Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "refresh"}})
		}},
		{Label: m.T("全部更新", "Update all"), Hint: "u", Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "upgrade", "mirror": v.mirror}, Tool: "helper",
				Reason: m.T("更新全部 Store 应用需要设备密码。", "Updating all Store apps requires the device password.")})
		}},
		{Label: m.T("切换镜像: ", "Mirror: ") + v.mirrorLabel(m) + ")", Hint: "m", Action: func(m *Model) tea.Cmd { return v.cycleMirror(m) }},
		{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
		{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	}
}
func (v *storeView) Chips(m *Model) []chip {
	if !v.gh0stOS() {
		return nil
	}
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "refresh"}})
		}},
		{slot: 2, label: m.T("打开|开", "Open"), act: func(m *Model) tea.Cmd {
			if a := v.current(); a != nil {
				return m.push(newStoreDetailView(a.Package, v.mirror))
			}
			return nil
		}},
		{slot: 3, label: m.T("更新|升", "Update|Upd"), act: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "upgrade", "mirror": v.mirror}, Tool: "helper",
				Reason: m.T("更新全部 Store 应用需要设备密码。", "Updating all Store apps requires the device password.")})
		}},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, "M5 Store", v.menu(m))) }},
	}
}
func (v *storeView) Typing() bool { return v.filter.active }
func (v *storeView) Footer(m *Model) [][2]string {
	return [][2]string{{m.T("Enter 完成", "Enter done"), ""}}
}
func (v *storeView) Back(m *Model) (bool, tea.Cmd) {
	if v.filter.text != "" || v.filter.active {
		v.filter.active, v.filter.text = false, ""
		return true, nil
	}
	return false, nil
}
func (v *storeView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if !v.gh0stOS() {
		return false, nil
	}
	if v.filter.active {
		return v.filter.key(m, k, &v.sel, &v.top, func() int { return len(v.filtered()) })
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
	case isOK(k):
		if a := v.current(); a != nil {
			return true, m.push(newStoreDetailView(a.Package, v.mirror))
		}
		return true, nil
	case k == "r":
		return true, m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "refresh"}})
	case k == "m":
		return true, v.cycleMirror(m)
	}
	return false, nil
}

// --- store detail ------------------------------------------------------------

type storeDetailView struct {
	pkg     string
	mirror  string
	data    *apiStore
	err     error
	loading bool
	scroll  int
}

func newStoreDetailView(pkg, mirror string) *storeDetailView {
	return &storeDetailView{pkg: pkg, mirror: mirror, loading: true}
}
func (v *storeDetailView) app() (gh0st.StoreApp, bool) {
	if v.data == nil || v.data.View.Catalog == nil {
		return gh0st.StoreApp{}, false
	}
	return v.data.View.Catalog.Find(v.pkg)
}
func (v *storeDetailView) Title(m *Model) string {
	if a, ok := v.app(); ok {
		return a.Title
	}
	return "Store"
}
func (v *storeDetailView) Right(m *Model) string {
	if a, ok := v.app(); ok {
		return a.Version
	}
	return v.pkg
}
func (v *storeDetailView) Init(m *Model) tea.Cmd { return fetchStoreCmd(m.client, string(m.lang)) }
func (v *storeDetailView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *storeDetailView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case storeMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
			if v.mirror == "" {
				v.mirror = msg.data.Mirror
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *storeDetailView) gh0stOS() bool { return v.data != nil && v.data.Gh0stOS }
func (v *storeDetailView) appEntry() (appEntry, bool) {
	a, ok := v.app()
	if !ok || v.data == nil {
		return appEntry{}, false
	}
	ga, st, ok := gh0st.FindStoreApp(v.data.Snapshot, v.pkg, a.Desktop)
	if !ok {
		return appEntry{}, false
	}
	return appEntry{App: ga, St: st}, true
}
func (v *storeDetailView) installed() string {
	if v.data == nil {
		return ""
	}
	return v.data.View.Installed[v.pkg]
}
func (v *storeDetailView) hasUpdate() bool {
	a, ok := v.app()
	if !ok {
		return false
	}
	inst := v.installed()
	return inst != "" && gh0st.NewerDebVersion(a.Version, inst)
}
func (v *storeDetailView) install(m *Model, mirror string) tea.Cmd {
	return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "install", "package": v.pkg, "mirror": mirror}, Tool: "helper",
		Reason: m.T("安装或更新 Store 应用需要设备密码（gh0st-helper 校验）。", "Installing or updating a Store app requires the device password (checked by gh0st-helper).")})
}
func (v *storeDetailView) confirmRemove(m *Model) tea.Cmd {
	return m.push(newConfirmView(m.T("卸载应用？", "Remove app?"),
		m.Tf("将卸载 %s。gh0st-store 引擎会在 apt 只移除该应用及其不再需要的依赖时执行。", "This will remove %s. The gh0st-store engine only proceeds when apt removes only this app and nothing else that is still needed."),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "remove", "package": v.pkg}, Tool: "helper",
				Reason: m.T("卸载 Store 应用需要设备密码（gh0st-helper 校验）。", "Removing a Store app requires the device password (checked by gh0st-helper).")})
		}))
}
func (v *storeDetailView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	a, ok := v.app()
	if !ok {
		return emptyRows(m.T("该应用不在 M5 应用列表中", "App not in the M5 app list"), w, cRed)
	}
	if !v.gh0stOS() {
		return emptyRows(m.T("M5 Store 管理仅适用于 Gh0st OS。原厂 Cardputer Zero 系统使用设备上的 App Store。",
			"M5 Store management is available only on Gh0st OS. On the stock Cardputer Zero system, use the App Store on the device."), w, cYellow)
	}
	inst := v.installed()
	onOff := func(b bool) string {
		if b {
			return m.T("开", "on")
		}
		return m.T("关", "off")
	}
	pairs := [][2]string{
		{m.T("包名", "Package"), a.Package},
		{m.T("版本", "Version"), a.Version + fmt.Sprintf(" · %s", humanBytes(a.Size))},
		{m.T("分类", "Category"), a.Category},
		{m.T("作者", "Author"), defaultStr(a.Author, "-")},
		{m.T("许可", "Licence"), defaultStr(a.Licence, "-")},
		{"Share", defaultStr(a.Share, "-")},
		{m.T("状态", "Status"), statusLabel(m, inst, v.hasUpdate())},
	}
	if a.Flags != "" && a.Flags != "-" {
		pairs = append(pairs, [2]string{"Flags", strings.ReplaceAll(a.Flags, ",", ", ")})
	}
	if inst != "" {
		if e, ok := v.appEntry(); ok {
			iso := m.T("沙箱中", "sandboxed")
			switch e.St.Isolation {
			case "built_in":
				iso = m.T("内置（无沙箱）", "built-in (no sandbox)")
			case "unsandboxed":
				iso = m.T("已退出沙箱", "unsandboxed")
			}
			if !e.App.BuiltIn() {
				pairs = append(pairs, [2]string{m.T("隔离", "Isolation"), iso})
			}
			pairs = append(pairs,
				[2]string{m.T("后台", "Background"), onOff(e.St.Background)},
				[2]string{m.T("置顶", "Pinned"), onOff(e.St.Pinned)},
			)
			if !e.App.Ours {
				pairs = append(pairs, [2]string{m.T("Root 权限", "Root access"), e.St.RootAccess})
			}
			pairs = append(pairs, [2]string{m.T("权限", "Permissions"), fmt.Sprintf("%s %s · %s %s · %s %s · %s %s",
				m.T("网络", "Network"), onOff(e.St.Grants.Network), m.T("相机", "Camera"), onOff(e.St.Grants.Camera),
				m.T("麦克风", "Microphone"), onOff(e.St.Grants.Mic), m.T("键盘", "Keyboard"), onOff(e.St.Grants.Keyboard))})
			pairs = append(pairs, [2]string{m.T("设置", "Settings"), m.T("按 8 打开菜单（隔离、Root、权限、后台、置顶、文件夹）", "Press 8 for the menu (isolation, root, permissions, background, pin, folder)")})
		}
	}
	rows := kvRows(m, pairs, w, 12)
	if ab, ok := v.data.View.About[v.pkg]; ok && ab.Description != "" {
		rows = append(rows, row{bg: cNone})
		for _, l := range wrapText(ab.Description, w-2) {
			rows = append(rows, textRow(" "+l, cWhite, cNone))
		}
	}
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(m.T("M5 不审核应用更新；软件包维护者脚本安装时以 root 运行。安装经 gh0st-helper 校验密码后交给 gh0st-store 引擎；5 分钟内免重复输入。", "M5 merges updates without review; maintainer scripts run as root at install. gh0st-helper checks the password and hands the job to the gh0st-store engine; no repeat password for 5 minutes."), w-2) {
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

func statusLabel(m *Model, inst string, upd bool) string {
	if inst == "" {
		return m.T("未安装", "not installed")
	}
	if upd {
		return m.Tf("已安装 %s · 可更新", "installed %s · update available", inst)
	}
	return m.Tf("已安装 %s", "installed %s", inst)
}

func (v *storeDetailView) Chips(m *Model) []chip {
	if !v.gh0stOS() {
		return nil
	}
	if _, ok := v.app(); !ok {
		return []chip{{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
			{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, "M5 Store", v.menu(m))) }}}
	}
	inst := v.installed()
	installedChip := chip{slot: 1, label: m.T("安装|装", "Install|Get"), style: "main", act: func(m *Model) tea.Cmd { return v.install(m, v.mirror) }}
	if inst != "" && !v.hasUpdate() {
		installedChip = chip{slot: 1, label: m.T("已安装", "Installed"), style: "off"}
	} else if v.hasUpdate() {
		installedChip.label = m.T("更新|升", "Update|Upd")
	}
	removeChip := chip{slot: 2, label: m.T("卸载|卸", "Remove|Del"), style: "danger"}
	if inst != "" {
		removeChip.act = func(m *Model) tea.Cmd { return v.confirmRemove(m) }
	} else {
		removeChip.style = "off"
	}
	var refreshChip chip
	if v.hasUpdate() || inst == "" {
		refreshChip = chip{slot: 3, label: m.T("已安装", "Installed"), style: "off"}
	} else {
		refreshChip = chip{slot: 3, label: m.T("刷新", "Refresh"), act: func(m *Model) tea.Cmd { return v.Refresh(m) }}
	}
	menuChip := chip{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }}
	return []chip{installedChip, removeChip, refreshChip, menuChip}
}

// settingsMenu exposes Gh0st OS per-app settings for an installed Store app.
func (v *storeDetailView) settingsMenu(m *Model) []menuItem {
	e, ok := v.appEntry()
	if !ok {
		return nil
	}
	stem := e.App.Stem
	path := "/api/apps/" + stem + "/action"
	onOff := func(on bool) string {
		if on {
			return "→ " + m.T("关", "off")
		}
		return "→ " + m.T("开", "on")
	}
	var items []menuItem
	if !e.App.BuiltIn() {
		if e.St.Isolation == "unsandboxed" {
			items = append(items, menuItem{Label: m.T("重新开启沙箱隔离", "Re-enable sandbox isolation"), Action: func(m *Model) tea.Cmd {
				return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "isolation", "value": "on"}, Tool: "helper",
					Reason: m.T("开启沙箱隔离需要设备密码（gh0st-helper 校验）。", "Re-enabling sandbox isolation requires the device password (checked by gh0st-helper).")})
			}})
		} else {
			items = append(items, menuItem{Label: m.T("关闭沙箱隔离（危险）", "Turn isolation off (dangerous)"), Action: func(m *Model) tea.Cmd {
				return m.push(newConfirmView(m.T("关闭沙箱隔离？", "Turn isolation off?"),
					m.T("关闭后该应用可以读取 ~/.ssh、其它应用数据与所有输入设备。修改从下次启动起生效。", "With isolation off this app can read ~/.ssh, other apps' data and every input device. The change takes effect on the next start."),
					func(m *Model) tea.Cmd {
						return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "isolation", "value": "off"}, Tool: "helper",
							Reason: m.T("关闭沙箱隔离需要设备密码（gh0st-helper 校验）。", "Turning isolation off requires the device password (checked by gh0st-helper).")})
					}))
			}})
		}
	}
	grant := func(leaf, label string, on bool) menuItem {
		val := "on"
		if on {
			val = "off"
		}
		return menuItem{Label: label + ": " + m.onOffLabel(on) + " " + onOff(on), Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": leaf, "value": val}})
		}}
	}
	items = append(items,
		grant("network", m.T("网络", "Network"), e.St.Grants.Network),
		grant("camera", m.T("相机", "Camera"), e.St.Grants.Camera),
		grant("mic", m.T("麦克风", "Microphone"), e.St.Grants.Mic),
	)
	if !e.App.Ours && v.data.Snapshot.InputMethods {
		items = append(items, grant("input", m.T("输入法", "Input methods"), e.St.Grants.Input))
	}
	if !e.App.Ours {
		items = append(items, grant("keyboard", m.T("直接键盘", "Direct keyboard"), e.St.Grants.Keyboard))
	}
	bgVal := "on"
	if e.St.Background {
		bgVal = "off"
	}
	items = append(items, menuItem{Label: m.T("后台运行", "Run in background") + ": " + m.onOffLabel(e.St.Background) + " " + onOff(e.St.Background), Action: func(m *Model) tea.Cmd {
		return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "background", "value": bgVal}})
	}})
	if e.App.Asks("nettools") {
		val := "on"
		if e.St.Grants.Nettools {
			val = "off"
		}
		items = append(items, menuItem{Label: m.T("网络工具", "Network tools") + ": " + m.onOffLabel(e.St.Grants.Nettools) + " " + onOff(e.St.Grants.Nettools), Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "nettools", "value": val}, Tool: "helper",
				Reason: m.T("修改 Network tools 授权需要设备密码（gh0st-helper 校验）。", "Changing the Network tools grant requires the device password (checked by gh0st-helper).")})
		}})
	}
	if !e.App.Ours {
		next := map[string]string{"ask": "always", "always": "never", "never": "ask"}[e.St.RootAccess]
		items = append(items, menuItem{Label: m.T("Root 权限", "Root access") + ": " + e.St.RootAccess + " → " + next, Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "root", "value": next}, Tool: "helper",
				Reason: m.T("修改 Root 权限需要设备密码（gh0st-helper 校验）。", "Changing Root access requires the device password (checked by gh0st-helper).")})
		}})
	}
	pinAct := "pin"
	if e.St.Pinned {
		pinAct = "unpin"
	}
	items = append(items, menuItem{Label: m.T("置顶 / 取消置顶", "Pin / unpin") + ": " + m.onOffLabel(e.St.Pinned), Action: func(m *Model) tea.Cmd {
		return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": pinAct}})
	}})
	items = append(items, menuItem{Label: m.T("设置文件夹", "Set folder"), Action: func(m *Model) tea.Cmd {
		iv := &inputView{title: m.T("主屏文件夹", "Home folder"), prompt: m.T("为应用设置主屏文件夹；留空表示移出文件夹。最长 32 个字符。", "Home folder for this app; leave empty for none. Max 32 characters."), value: e.St.Folder}
		iv.onSubmit = func(m *Model, val string) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "folder", "value": val}})
		}
		return m.push(iv)
	}})
	return items
}

func (v *storeDetailView) menu(m *Model) []menuItem {
	if !v.gh0stOS() {
		return []menuItem{{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }}}
	}
	items := []menuItem{
		{Label: m.T("安装 / 更新", "Install / update"), Hint: "i", Action: func(m *Model) tea.Cmd { return v.install(m, v.mirror) }},
		{Label: m.T("卸载", "Remove"), Hint: "d", Action: func(m *Model) tea.Cmd { return v.confirmRemove(m) }},
	}
	if v.installed() != "" {
		if _, ok := v.appEntry(); ok {
			items = append(items, v.settingsMenu(m)...)
		}
	}
	order := []string{"auto", "github", "china"}
	cur := v.mirror
	if cur == "" {
		cur = "auto"
	}
	next := order[0]
	for i, x := range order {
		if x == cur {
			next = order[(i+1)%len(order)]
		}
	}
	items = append(items,
		menuItem{Label: m.T("切换镜像: ", "Mirror: ") + cur + ")", Hint: "m", Action: func(m *Model) tea.Cmd { v.mirror = next; return m.setFlash(m.T("镜像: ", "Mirror: ")+next, cGreen) }},
		menuItem{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	)
	return items
}
func (v *storeDetailView) Typing() bool                  { return false }
func (v *storeDetailView) Footer(m *Model) [][2]string   { return nil }
func (v *storeDetailView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *storeDetailView) Keys(m *Model, k string) (bool, tea.Cmd) {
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
	if !v.gh0stOS() {
		switch {
		case isOK(k):
			return true, m.push(newMenuView(m, v.Title(m), v.menu(m)))
		case k == "r":
			return true, v.Refresh(m)
		}
		return false, nil
	}
	switch {
	case k == "i" || isOK(k):
		if _, ok := v.app(); ok && (v.installed() == "" || v.hasUpdate()) {
			return true, v.install(m, v.mirror)
		}
		if isOK(k) {
			return true, m.push(newMenuView(m, v.Title(m), v.menu(m)))
		}
	case k == "d":
		if v.installed() != "" {
			return true, v.confirmRemove(m)
		}
	case k == "r":
		return true, v.Refresh(m)
	}
	return false, nil
}

// --- packages ----------------------------------------------------------------

type packagesView struct {
	data        *apiPackages
	err         error
	loading     bool
	sel         int
	top         int
	filter      filterState
	showUpdates bool
	scroll      int
}

func newPackagesView() *packagesView { return &packagesView{loading: true} }
func (v *packagesView) Title(m *Model) string {
	if v.showUpdates {
		return m.T("系统更新", "System updates")
	}
	return m.T("软件包与更新", "Packages & Updates")
}
func (v *packagesView) Right(m *Model) string {
	if v.data == nil {
		return "packages"
	}
	if v.showUpdates {
		return fmt.Sprintf("%d %s", len(v.data.Update.Packages), m.T("个更新", "updates"))
	}
	return fmt.Sprintf("%d / %d", len(v.filtered()), v.data.TotalInstalled)
}
func (v *packagesView) Init(m *Model) tea.Cmd {
	return fetchPackagesCmd(m.client, string(m.lang), "")
}
func (v *packagesView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *packagesView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case packagesMsg:
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			v.data = msg.data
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
		if matchesQuery([]string{p.Name, p.Version, p.Summary}, v.filter.text) {
			out = append(out, p)
		}
	}
	return out
}
func (v *packagesView) current() *apiPackage {
	list := v.filtered()
	if v.sel < 0 || v.sel >= len(list) {
		return nil
	}
	return &list[v.sel]
}
func (v *packagesView) checkUpdates(m *Model) tea.Cmd {
	return m.runAction(&pendingAction{Path: "/api/system/update/action", Body: map[string]any{"action": "check"}})
}
func (v *packagesView) installUpdates(m *Model) tea.Cmd {
	n := 0
	if v.data != nil {
		n = len(v.data.Update.Packages)
	}
	if n == 0 {
		return m.setFlash(m.T("没有可安装的更新", "Nothing to install"), cYellow)
	}
	msg := m.Tf("安装 %d 个系统更新？更新由 Gh0st 更新引擎在系统单元中运行；需要电量不低于 30%% 或连接电源，内核/系统库更新后可能需要重启，Store 同名应用会被固定。", "Install %d system updates? The Gh0st update engine runs them in a system unit; battery must be at least 30%% or charging, kernel/system library updates may need a restart, and same-named Store apps are pinned.", n)
	return m.push(newConfirmView(m.T("安装系统更新？", "Install system updates?"), msg, func(m *Model) tea.Cmd {
		return m.runAction(&pendingAction{Path: "/api/system/update/action", Body: map[string]any{"action": "install"}, Tool: "helper",
			Reason: m.T("安装系统更新需要设备密码（gh0st-helper 校验）。", "Installing system updates requires the device password (checked by gh0st-helper).")})
	}))
}
func (v *packagesView) removeSelected(m *Model) tea.Cmd {
	p := v.current()
	if p == nil {
		return nil
	}
	if !p.Removable {
		return m.push(newNoticeView(m.T("受保护的包", "Protected package"), m.Tf("%s 不能在这里移除：%s", "%s cannot be removed here: %s", p.Name, p.Reason)))
	}
	name := p.Name
	msg := m.Tf("移除软件包 %s？apt 预演若发现会连带移除其他包或受保护包，将被拒绝。maintainer 的 prerm/postrm 脚本会以 root 运行。", "Remove package %s? The apt simulation refuses if anything else or a protected package would be removed. The package's prerm/postrm maintainer scripts run as root.", name)
	return m.push(newConfirmView(m.T("移除软件包？", "Remove package?"), msg, func(m *Model) tea.Cmd {
		return m.runAction(&pendingAction{Path: "/api/packages/remove", Body: map[string]any{"name": name}, Tool: "sudo",
			Reason: m.Tf("移除 %s 需要设备密码（sudo 校验）；完成后立即清除 sudo 时间戳。", "Removing %s requires the device password (checked by sudo); the sudo timestamp is cleared afterwards.", name)})
	}))
}
func (v *packagesView) Body(m *Model, w, h int) []row {
	if v.data == nil {
		if v.err != nil {
			return errorRows(m, v.err, w)
		}
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	if v.gh0stOS() && v.showUpdates {
		return v.bodyUpdates(m, w, h)
	}
	showFilter := v.filter.active || v.filter.text != ""
	bodyH := h
	if showFilter {
		bodyH--
	}
	if bodyH < 2 {
		bodyH = 2
	}
	var rows []row
	if v.gh0stOS() {
		head := fmt.Sprintf(m.T("系统更新: %s · %d 个可更新", "System updates: %s · %d available"), v.data.UpdateText, len(v.data.Update.Packages))
		headStyle := style{fg: cGrey, bg: cNone}
		switch v.data.Update.Outcome {
		case "ok":
			headStyle.fg = cGreen
		case "offline", "clock", "space", "battery", "battery-kernel", "locked":
			headStyle.fg = cYellow
		case "", "none":
			headStyle.fg = cGrey
		default:
			headStyle.fg = cRed
		}
		rows = append(rows, mkRow(" "+clip(head, w-2), headStyle))
		if v.data.Progress != nil {
			p := v.data.Progress
			txt := fmt.Sprintf("%s %s", p.Phase, p.Item)
			if p.Percent != nil {
				txt += fmt.Sprintf(" %d%%", *p.Percent)
			}
			rows = append(rows, mkRow(" "+clip(txt, w-2), style{fg: cBlue, bg: cNone}))
		}
	}
	list := v.filtered()
	listH := bodyH - len(rows)
	if listH < 1 {
		listH = 1
	}
	if len(list) == 0 {
		rows = append(rows, emptyRows(m.T("没有匹配的软件包", "No matching packages"), w, cGrey)...)
	} else {
		v.sel = moveSel(v.sel, 0, len(list))
		v.top = clampScroll(v.sel, v.top, listH, len(list))
		// name column ~ half, version rest (or summary when wide).
		nameW := 22
		verW := 16
		if w < 56 {
			nameW = 20
			verW = 12
		}
		if w > 70 {
			nameW = 30
			verW = 22
		}
		for i := v.top; i < len(list) && len(rows) < bodyH; i++ {
			p := list[i]
			sel := i == v.sel
			bg := cNone
			if sel {
				bg = bgSel
			}
			r := row{bg: bg}
			cur := " "
			if sel {
				cur = glyphCursor
			}
			r.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
			nameCol := cWhite
			if p.Protected {
				nameCol = cGrey
			}
			r.add(pad(p.Name, nameW, false), style{fg: nameCol, bg: bg, bold: sel})
			r.add(" "+pad(p.Version, verW, false), style{fg: cGrey, bg: bg})
			if rem := w - 3 - nameW - 1 - verW - 1; rem > 4 {
				tail := p.Summary
				tailCol := cGrey
				if p.Protected {
					tail = m.T("受保护", "protected") + ": " + p.Reason
					tailCol = cYellow
				}
				r.add(" "+clip(tail, rem), style{fg: tailCol, bg: bg})
			}
			rows = append(rows, r)
		}
	}
	for len(rows) < bodyH {
		rows = append(rows, row{bg: cNone})
	}
	if showFilter {
		rows = append(rows, filterBar(v.filter.active, v.filter.text, len(list), w, m.tr))
	}
	return rows
}

func (v *packagesView) bodyUpdates(m *Model, w, h int) []row {
	u := v.data.Update
	var rows []row
	head := fmt.Sprintf("%s · %s · %s", v.data.UpdateText, u.Channel, humanBytes(u.Grow))
	rows = append(rows, textRow(" "+clip(head, w-2), cWhite, cNone))
	if v.data.Progress != nil {
		p := v.data.Progress
		txt := fmt.Sprintf("%s %s %s / %s", p.Phase, p.Item, humanBytes(p.Done), humanBytes(p.Total))
		rows = append(rows, textRow(" "+clip(txt, w-2), cBlue, cNone))
	}
	if u.NeedsRestart() {
		rows = append(rows, textRow(" "+m.T("需要重启: ", "Restart needed: ")+u.Restart, cYellow, cNone))
	}
	lines := make([]row, 0)
	for _, p := range u.Packages {
		grp := p.Group
		line := fmt.Sprintf("%s %s → %s%s", p.Name, p.From, p.To, func() string {
			if p.Restart != "-" && p.Restart != "" {
				return " [" + p.Restart + "]"
			}
			return ""
		}())
		if p.Summary != "" {
			line += " — " + p.Summary
		}
		col := cWhite
		if grp == "security" {
			col = cRed
		} else if grp == "gh0st" {
			col = cLtBlue
		}
		lines = append(lines, textRow(" "+line, col, cNone))
	}
	if len(lines) == 0 {
		lines = append(lines, textRow(" "+m.T("没有可更新的系统包", "No system updates"), cGrey, cNone))
	}
	if len(u.Unused) > 0 {
		lines = append(lines, row{bg: cNone}, textRow(m.Tf(" 另有 %d 个不再需要的包（在设备 Updates 应用中移除）", "  %d unused packages (remove them in the device's Updates app)"), cGrey, cNone))
	}
	bodyH := h - len(rows)
	if bodyH < 1 {
		bodyH = 1
	}
	if v.scroll > len(lines)-bodyH {
		v.scroll = maxInt(0, len(lines)-bodyH)
	}
	if v.scroll < 0 {
		v.scroll = 0
	}
	end := v.scroll + bodyH
	if end > len(lines) {
		end = len(lines)
	}
	// Wrap long update lines to width by clipping (keeps one row per package).
	for _, l := range lines[v.scroll:end] {
		out := row{bg: l.bg}
		for _, s := range l.segs {
			t := clip(s.text, w)
			out.add(t, s.style)
		}
		rows = append(rows, out)
	}
	return rows
}

func (v *packagesView) gh0stOS() bool { return v.data != nil && v.data.Gh0stOS }
func (v *packagesView) Chips(m *Model) []chip {
	if v.gh0stOS() && v.showUpdates {
		return []chip{
			{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
			{slot: 2, label: m.T("检查", "Check"), act: func(m *Model) tea.Cmd { return v.checkUpdates(m) }},
			{slot: 3, label: m.T("安装", "Install"), style: "main", act: func(m *Model) tea.Cmd { return v.installUpdates(m) }},
			{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }},
		}
	}
	removeChip := chip{slot: 1, label: m.T("卸载|卸", "Remove|Del"), style: "off"}
	if p := v.current(); p != nil && p.Removable {
		removeChip.style = "danger"
		removeChip.act = func(m *Model) tea.Cmd { return v.removeSelected(m) }
	}
	menuChip := chip{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, v.Title(m), v.menu(m))) }}
	if !v.gh0stOS() {
		return []chip{removeChip, menuChip}
	}
	return []chip{
		removeChip,
		{slot: 2, label: m.T("检查", "Check"), act: func(m *Model) tea.Cmd { return v.checkUpdates(m) }},
		{slot: 3, label: m.T("安装更新|更新", "Install|Upd"), style: "main", act: func(m *Model) tea.Cmd { return v.installUpdates(m) }},
		menuChip,
	}
}

func (v *packagesView) menu(m *Model) []menuItem {
	if !v.gh0stOS() {
		return []menuItem{
			{Label: m.T("移除所选软件包", "Remove selected package"), Hint: "d", Action: func(m *Model) tea.Cmd { return v.removeSelected(m) }},
			{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
			{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
			{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
		}
	}
	items := []menuItem{
		{Label: m.T("检查系统更新", "Check for updates"), Hint: "c", Action: func(m *Model) tea.Cmd { return v.checkUpdates(m) }},
		{Label: m.T("安装系统更新", "Install updates"), Hint: "i", Action: func(m *Model) tea.Cmd { return v.installUpdates(m) }},
		{Label: m.T("停止检查/下载", "Stop check / download"), Hint: "s", Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/system/update/action", Body: map[string]any{"action": "stop"}})
		}},
	}
	if v.showUpdates {
		items = append(items, menuItem{Label: m.T("显示已安装软件包", "Show installed packages"), Hint: "u", Action: func(m *Model) tea.Cmd { v.showUpdates = false; return nil }})
	} else {
		items = append(items,
			menuItem{Label: m.T("显示更新列表", "Show update list"), Hint: "u", Action: func(m *Model) tea.Cmd { v.showUpdates = true; v.scroll = 0; return nil }},
			menuItem{Label: m.T("移除所选软件包", "Remove selected package"), Hint: "d", Action: func(m *Model) tea.Cmd { return v.removeSelected(m) }},
			menuItem{Label: m.T("过滤", "Filter"), Hint: "/", Action: func(m *Model) tea.Cmd { v.filter.active = true; return nil }},
		)
	}
	items = append(items,
		menuItem{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	)
	return items
}
func (v *packagesView) Typing() bool { return !v.showUpdates && v.filter.active }
func (v *packagesView) Footer(m *Model) [][2]string {
	return [][2]string{{m.T("Enter 完成", "Enter done"), ""}}
}
func (v *packagesView) Back(m *Model) (bool, tea.Cmd) {
	if !v.showUpdates && (v.filter.text != "" || v.filter.active) {
		v.filter.active, v.filter.text = false, ""
		return true, nil
	}
	if v.gh0stOS() && v.showUpdates {
		v.showUpdates = false
		return true, v.Refresh(m)
	}
	return false, nil
}
func (v *packagesView) Keys(m *Model, k string) (bool, tea.Cmd) {
	if v.gh0stOS() && v.showUpdates {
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
		case k == "u":
			v.showUpdates = false
			return true, v.Refresh(m)
		case k == "c":
			return true, v.checkUpdates(m)
		case k == "i":
			return true, v.installUpdates(m)
		case k == "r":
			return true, v.Refresh(m)
		}
		return false, nil
	}
	if v.filter.active {
		return v.filter.key(m, k, &v.sel, &v.top, func() int { return len(v.filtered()) })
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
	case k == "d":
		return true, v.removeSelected(m)
	case k == "c":
		if v.gh0stOS() {
			return true, v.checkUpdates(m)
		}
	case k == "i" || isOK(k):
		if k == "i" && v.gh0stOS() {
			return true, v.installUpdates(m)
		}
		return true, nil
	case k == "u":
		if v.gh0stOS() {
			v.showUpdates = true
			v.scroll = 0
			return true, nil
		}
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
		msg := m.T("无法读取系统日志：需要把设备用户加入 systemd-journal 组。按 6 可切回用户日志。", "System journal is not readable: add the device user to the systemd-journal group. Press 6 to switch back to the user journal.")
		if v.source == "user" {
			msg = v.data.Message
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
	admin := m.T("未配置", "not configured")
	if d.AdminEnabled {
		admin = m.T("已配置", "configured")
		if d.AdminSource == "web" {
			admin += " (" + m.T("Web 设置页", "web settings") + ")"
		} else if d.AdminSource == "config" {
			admin += " (" + m.T("配置文件", "config file") + ")"
		}
	}
	lang := "中文"
	if m.lang != "zh" {
		lang = "English"
	}
	ctl := m.T("未安装补丁（应用启停只读状态）", "patch not installed (read-only app state)")
	if d.CtlAvailable {
		ctl = m.T("可用", "available") + " · " + d.CtlPath
	}
	platform := m.T("原厂 Cardputer Zero 系统（APPLaunch）", "Stock Cardputer Zero system (APPLaunch)")
	if d.Gh0stOS {
		platform = "Gh0st OS"
	}
	owner := d.Listen
	if d.RootMode {
		owner += " · " + m.T("以 root 运行（特权操作仍校验设备密码）", "running as root (privileged calls still verify the device password)")
	}
	pairs := [][2]string{
		{"wisputer", d.Version},
		{m.T("主机", "Host"), d.Hostname},
		{m.T("平台", "Platform"), platform},
		{m.T("Web 面板", "Web panel"), v.webStateText(m)},
		{m.T("监听", "Listen"), owner},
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
	pairs = append(pairs, [2]string{m.T("管理员", "Admin"), admin + " · " + m.T("按 a 设置", "press a to set")})
	pairs = append(pairs, [2]string{m.T("会话", "Sessions"), fmt.Sprintf("%d · %s", d.Sessions, m.T("按 m 管理", "press m to manage"))})
	pairs = append(pairs, [2]string{m.T("界面语言", "Language"), lang})
	if d.Gh0stOS {
		pairs = append(pairs,
			[2]string{"Shell ctl", ctl},
			[2]string{m.T("更新", "Updates"), fmt.Sprintf("%s · %d", d.UpdateText, len(d.Update.Packages))},
		)
	}
	labelW := 14
	if w < 56 {
		labelW = 12
	}
	rows := kvRows(m, pairs, w, labelW)
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(m.T("TUI 通过本机 Unix socket 连接 daemon，不依赖 Web 面板。按 7 或 w 开关 Web 面板；按 c 续期 Tailscale 证书；按 a 设置或更换管理员密码；按 d 清除管理员密码；按 m 查看并吊销浏览器会话。以上操作都在 TUI 内完成密码确认或确认对话框，不依赖命令行。",
		"The TUI talks to the daemon over the local Unix socket and does not depend on the web panel. Press 7 or w to switch the web panel; press c to renew the Tailscale certificate; press a to set or change the admin password; press d to clear it; press m to view and revoke browser sessions. These flows complete confirmation or password prompts inside the TUI without the CLI."), w-2) {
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
				"Browser access stops; the local socket and TUI keep running. Press 7 on this page or run `wisputer web on` to enable it again."),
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

// adminPrompt collects a new admin password twice and then asks for the
// device password through the shared password prompt.
func (v *aboutView) adminPrompt(m *Model, errMsg string) *inputView {
	iv := &inputView{
		title:  m.T("独立管理员密码", "Standalone admin password"),
		prompt: m.T("输入新的管理员密码（至少 8 个字符，最多 128 个字符）。", "Enter the new admin password (8 to 128 characters)."),
		mask:   true,
		errMsg: errMsg,
	}
	iv.onSubmit = func(m *Model, np string) tea.Cmd {
		if len(np) < 8 {
			return m.push(v.adminPrompt(m, m.T("密码至少需要 8 个字符", "The password needs at least 8 characters")))
		}
		if len(np) > 128 {
			return m.push(v.adminPrompt(m, m.T("密码过长", "The password is too long")))
		}
		second := &inputView{
			title:  m.T("再次输入新密码", "Repeat the new password"),
			prompt: m.T("再次输入新密码以确认。", "Enter the new password again to confirm."),
			mask:   true,
		}
		second.onSubmit = func(m *Model, np2 string) tea.Cmd {
			if np != np2 {
				return m.push(v.adminPrompt(m, m.T("两次输入的密码不一致，重新输入。", "The passwords do not match; enter them again.")))
			}
			pa := &pendingAction{Path: "/api/admin-password", Body: map[string]any{"new_password": np}, Tool: "account",
				Reason: m.T("修改管理员密码需要设备密码；成功后全部浏览器会话被吊销（TUI 本地连接不受影响）。",
					"Changing the admin password requires the device password; after success all browser sessions are revoked (the local TUI stays connected).")}
			return m.push(newPasswordView(pa, ""))
		}
		return m.push(second)
	}
	return iv
}

func (v *aboutView) clearAdmin(m *Model) tea.Cmd {
	if v.data == nil || !v.data.AdminEnabled {
		return m.setFlash(m.T("独立管理员密码未配置", "No standalone admin password is configured"), cYellow)
	}
	pa := &pendingAction{Path: "/api/admin-password", Body: map[string]any{"clear": true}, Tool: "account",
		Reason: m.T("清除管理员密码需要设备密码；成功后全部浏览器会话被吊销（TUI 本地连接不受影响）。",
			"Clearing the admin password requires the device password; after success all browser sessions are revoked (the local TUI stays connected).")}
	return m.push(newPasswordView(pa, ""))
}

func (v *aboutView) menu(m *Model) []menuItem {
	items := []menuItem{
		{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{Label: v.webToggleLabel(m) + m.T("（Web 面板开关）", " (web panel switch)"), Hint: "w", Action: func(m *Model) tea.Cmd { return v.toggleWeb(m) }},
	}
	if v.data != nil && v.data.TLS && v.data.TLSTailscale {
		items = append(items, menuItem{Label: m.T("续期 TLS 证书 (Tailscale)", "Renew TLS certificate (Tailscale)"), Hint: "c", Action: func(m *Model) tea.Cmd { return v.renewCert(m) }})
	}
	if v.data != nil && v.data.AdminEnabled {
		items = append(items,
			menuItem{Label: m.T("更换管理员密码", "Change admin password"), Hint: "a", Action: func(m *Model) tea.Cmd { return m.push(v.adminPrompt(m, "")) }},
			menuItem{Label: m.T("清除管理员密码", "Clear admin password"), Hint: "d", Action: func(m *Model) tea.Cmd { return v.clearAdmin(m) }},
		)
	} else {
		items = append(items, menuItem{Label: m.T("设置管理员密码", "Set admin password"), Hint: "a", Action: func(m *Model) tea.Cmd { return m.push(v.adminPrompt(m, "")) }})
	}
	items = append(items,
		menuItem{Label: m.T("管理浏览器会话", "Manage browser sessions"), Hint: "m", Action: func(m *Model) tea.Cmd { return m.push(newSessionsView()) }},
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
	case "a":
		return true, m.push(v.adminPrompt(m, ""))
	case "d":
		return true, v.clearAdmin(m)
	case "m":
		return true, m.push(newSessionsView())
	case "l", "L":
		return true, m.toggleLang()
	}
	return false, nil
}

// --- browser sessions ---------------------------------------------------------

type sessionsView struct {
	data    []apiSession
	err     error
	loading bool
	sel     int
	top     int
}

type sessionsMsg struct {
	data []apiSession
	err  error
}

func newSessionsView() *sessionsView { return &sessionsView{loading: true} }

func fetchSessionsCmd(c *Client, lang string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var out struct {
			Sessions []apiSession `json:"sessions"`
		}
		err := c.Get(ctx, "/api/sessions", lang, &out)
		return sessionsMsg{data: out.Sessions, err: err}
	}
}
func (v *sessionsView) Title(m *Model) string { return m.T("浏览器会话", "Browser sessions") }
func (v *sessionsView) Right(m *Model) string {
	if v.data == nil {
		return "sessions"
	}
	return fmt.Sprintf("%d", len(v.data))
}
func (v *sessionsView) Init(m *Model) tea.Cmd { return fetchSessionsCmd(m.client, string(m.lang)) }
func (v *sessionsView) Refresh(m *Model) tea.Cmd {
	v.loading = true
	return v.Init(m)
}
func (v *sessionsView) Update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	if sm, ok := msg.(sessionsMsg); ok {
		v.loading = false
		v.err = sm.err
		if sm.err == nil {
			v.data = sm.data
			if n := len(v.data); v.sel >= n {
				v.sel = maxInt(0, n-1)
			}
		}
		return true, nil
	}
	return false, nil
}
func (v *sessionsView) Body(m *Model, w, h int) []row {
	if v.data == nil && v.err == nil {
		return []row{{bg: cNone}, textRow(" "+m.T("加载中…", "Loading…"), cGrey, cNone)}
	}
	if v.err != nil {
		return errorRows(m, v.err, w)
	}
	if len(v.data) == 0 {
		return emptyRows(m.T("没有浏览器会话", "No browser sessions"), w, cGrey)
	}
	v.sel = moveSel(v.sel, 0, len(v.data))
	v.top = clampScroll(v.sel, v.top, h, len(v.data))
	var rows []row
	for i := v.top; i < len(v.data) && len(rows) < h; i++ {
		s := v.data[i]
		sel := i == v.sel
		bg := cNone
		if sel {
			bg = bgSel
		}
		r := row{bg: bg}
		cur := " "
		if sel {
			cur = glyphCursor
		}
		r.add(cur+" ", style{fg: cLtBlue, bg: bg, bold: true})
		r.add(pad(s.Kind, 6, false), style{fg: cWhite, bg: bg, bold: sel})
		r.add(" "+pad(s.IP, 12, false), style{fg: cGrey, bg: bg})
		r.add(" "+pad(s.LastSeen.Local().Format("01-02 15:04"), 11, false), style{fg: cGrey, bg: bg})
		r.add(" "+clip(s.ID, 8), style{fg: cGrey, bg: bg})
		if rem := w - 43; rem > 3 {
			r.add(" "+clip(s.UserAgent, rem-1), style{fg: cGrey, bg: bg})
		}
		rows = append(rows, r)
	}
	return rows
}
func (v *sessionsView) revokeSelected(m *Model) tea.Cmd {
	if v.sel < 0 || v.sel >= len(v.data) {
		return m.setFlash(m.T("没有可吊销的会话", "No session to revoke"), cYellow)
	}
	s := v.data[v.sel]
	return m.push(newConfirmView(m.T("吊销浏览器会话？", "Revoke browser session?"),
		m.Tf("会话 %s（%s · %s）会立即退出，下一次请求需要重新登录。", "Session %s (%s · %s) is signed out at once and must sign in again on its next request.", s.ID, s.Kind, s.IP),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/sessions/" + s.ID + "/revoke", Body: map[string]any{}})
		}))
}
func (v *sessionsView) Chips(m *Model) []chip {
	return []chip{
		{slot: 1, label: m.T("刷新", "Refresh"), style: "main", act: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{slot: 2, label: m.T("吊销|撤", "Revoke|Del"), style: "danger", act: func(m *Model) tea.Cmd { return v.revokeSelected(m) }},
		{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd {
			return m.push(newMenuView(m, v.Title(m), []menuItem{
				{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
				{Label: m.T("吊销所选会话", "Revoke selected session"), Hint: "d", Action: func(m *Model) tea.Cmd { return v.revokeSelected(m) }},
				{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
			}))
		}},
	}
}
func (v *sessionsView) Typing() bool                  { return false }
func (v *sessionsView) Footer(m *Model) [][2]string   { return nil }
func (v *sessionsView) Back(m *Model) (bool, tea.Cmd) { return false, nil }
func (v *sessionsView) Keys(m *Model, k string) (bool, tea.Cmd) {
	switch {
	case isUp(k):
		v.sel = moveSel(v.sel, -1, len(v.data))
		return true, nil
	case isDown(k):
		v.sel = moveSel(v.sel, 1, len(v.data))
		return true, nil
	case isPgUp(k):
		v.sel = moveSel(v.sel, -6, len(v.data))
		return true, nil
	case isPgDn(k):
		v.sel = moveSel(v.sel, 6, len(v.data))
		return true, nil
	case k == "r":
		return true, v.Refresh(m)
	case k == "d" || isOK(k):
		return true, v.revokeSelected(m)
	}
	return false, nil
}

// mkRow builds a single-segment row on the default background.
func mkRow(text string, s style) row {
	r := row{bg: cNone}
	r.add(text, s)
	return r
}

// humanBytes formats a byte count using binary units.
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
