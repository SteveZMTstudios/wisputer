package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"time"
	"wisputer/internal/gh0st"
)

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
		return emptyRows(m.T("M5 Store 需要 Gh0st OS；原厂 Cardputer Zero 系统使用设备上的 App Store。",
			"M5 Store requires Gh0st OS. On the stock Cardputer Zero system, use the App Store on the device."), w, cYellow)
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
	state := gh0st.StoreOutcomeTextFor(d.View.State.Outcome, m.lang)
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
	return m.setFlash(m.T("镜像：", "Mirror: ")+next, cGreen)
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
		{Label: m.T("切换镜像：", "Mirror: ") + v.mirrorLabel(m) + ")", Hint: "m", Action: func(m *Model) tea.Cmd { return v.cycleMirror(m) }},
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
		Reason: m.T("安装或更新 Store 应用需要设备密码。", "Installing or updating a Store app requires the device password.")})
}
func (v *storeDetailView) confirmRemove(m *Model) tea.Cmd {
	return m.push(newConfirmView(m.T("卸载应用？", "Remove app?"),
		m.Tf("将卸载 %s。", "This removes %s."),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/store/action", Body: map[string]any{"action": "remove", "package": v.pkg}, Tool: "helper",
				Reason: m.T("卸载 Store 应用需要设备密码。", "Removing a Store app requires the device password.")})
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
		return emptyRows(m.T("M5 Store 需要 Gh0st OS；原厂 Cardputer Zero 系统使用设备上的 App Store。",
			"M5 Store requires Gh0st OS. On the stock Cardputer Zero system, use the App Store on the device."), w, cYellow)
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
	for _, l := range wrapText(m.T("安装和更新通过 gh0st-store 执行。", "Installs and updates use gh0st-store."), w-2) {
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
					Reason: m.T("开启沙箱隔离需要设备密码。", "Re-enabling sandbox isolation requires the device password.")})
			}})
		} else {
			items = append(items, menuItem{Label: m.T("关闭沙箱隔离（危险）", "Turn isolation off (dangerous)"), Action: func(m *Model) tea.Cmd {
				return m.push(newConfirmView(m.T("关闭沙箱隔离？", "Turn isolation off?"),
					m.T("关闭隔离后，此应用可访问其他应用数据和输入设备。下次启动生效。", "With isolation off, this app can access other apps' data and input devices. The change takes effect on the next start."),
					func(m *Model) tea.Cmd {
						return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "isolation", "value": "off"}, Tool: "helper",
							Reason: m.T("关闭沙箱隔离需要设备密码。", "Turning isolation off requires the device password.")})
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
				Reason: m.T("修改 Network tools 授权需要设备密码。", "Changing the Network tools grant requires the device password.")})
		}})
	}
	if !e.App.Ours {
		next := map[string]string{"ask": "always", "always": "never", "never": "ask"}[e.St.RootAccess]
		items = append(items, menuItem{Label: m.T("Root 权限", "Root access") + ": " + e.St.RootAccess + " → " + next, Action: func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: path, Body: map[string]any{"action": "root", "value": next}, Tool: "helper",
				Reason: m.T("修改 Root 权限需要设备密码。", "Changing Root access requires the device password.")})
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
		menuItem{Label: m.T("切换镜像：", "Mirror: ") + cur + ")", Hint: "m", Action: func(m *Model) tea.Cmd { v.mirror = next; return m.setFlash(m.T("镜像：", "Mirror: ")+next, cGreen) }},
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
