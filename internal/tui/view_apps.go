package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"wisputer/internal/gh0st"
)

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
	pinLabel := m.T("置顶", "Pin")
	cur := v.current()
	pinChip := chip{slot: 1, label: pinLabel, style: "off"}
	if cur != nil {
		if cur.St.Pinned {
			pinLabel = m.T("取消置顶|取消", "Unpin|Unp")
		}
		pinChip.label = pinLabel
		pinChip.style = ""
		pinChip.act = func(m *Model) tea.Cmd { return v.togglePin(m) }
	}
	return []chip{pinChip, menuChip}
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
		m.T("关闭隔离后，此应用可访问其他应用数据和输入设备。下次启动生效。",
			"With isolation off, this app can access other apps' data and input devices. The change takes effect on the next start."),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/apps/" + v.stem + "/action", Body: map[string]any{"action": "isolation", "value": "off"},
				Tool: "helper", Reason: m.T("关闭沙箱隔离需要设备密码。", "Turning isolation off requires the device password.")})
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
			{m.T("说明", "Note"), m.T("隔离、Root 权限、权限访问与后台运行设置需要 Gh0st OS。", "Isolation, root access, permissions, and background settings require Gh0st OS.")},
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
	pairs = append(pairs, [2]string{m.T("说明", "Note"), m.T("隔离与权限修改在下次启动生效。", "Isolation and permission changes take effect on the next start.")})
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
	pinLabel := m.T("置顶", "Pin")
	if e.St.Pinned {
		pinLabel = m.T("取消置顶|取消", "Unpin|Unp")
	}
	pinChip := chip{slot: 1, label: pinLabel, act: func(m *Model) tea.Cmd {
		act := "pin"
		if e.St.Pinned {
			act = "unpin"
		}
		return v.run(m, act, nil)
	}}
	menuChip := chip{slot: 4, label: glyphMenu, act: func(m *Model) tea.Cmd { return m.push(newMenuView(m, e.App.Name, v.menu(m))) }}
	return []chip{pinChip, menuChip}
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
