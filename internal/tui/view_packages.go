package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
)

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
	msg := m.Tf("安装 %d 个系统更新？需要至少 30%% 电量或连接电源。", "Install %d system updates? Battery must be at least 30%% or charging.", n)
	return m.push(newConfirmView(m.T("安装系统更新？", "Install system updates?"), msg, func(m *Model) tea.Cmd {
		return m.runAction(&pendingAction{Path: "/api/system/update/action", Body: map[string]any{"action": "install"}, Tool: "helper",
			Reason: m.T("安装系统更新需要设备密码。", "Installing system updates requires the device password.")})
	}))
}
func (v *packagesView) removeSelected(m *Model) tea.Cmd {
	p := v.current()
	if p == nil {
		return nil
	}
	if !p.Removable {
		return m.push(newNoticeView(m.T("受保护的包", "Protected package"), m.Tf("无法在此移除 %s：%s", "%s cannot be removed here: %s", p.Name, p.Reason)))
	}
	name := p.Name
	msg := m.Tf("移除软件包 %s？", "Remove package %s?", name)
	return m.push(newConfirmView(m.T("移除软件包？", "Remove package?"), msg, func(m *Model) tea.Cmd {
		return m.runAction(&pendingAction{Path: "/api/packages/remove", Body: map[string]any{"name": name}, Tool: "sudo",
			Reason: m.Tf("移除 %s 需要设备密码。", "Removing %s requires the device password.", name)})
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
		head := fmt.Sprintf(m.T("系统更新：%s · %d 个可更新", "System updates: %s · %d available"), v.data.UpdateText, len(v.data.Update.Packages))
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
		rows = append(rows, textRow(" "+m.T("需要重启：", "Restart needed: ")+u.Restart, cYellow, cNone))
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
