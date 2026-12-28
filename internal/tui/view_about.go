package tui

import (
	"context"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"time"
)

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
	tls := m.T("关闭（HTTP）", "off (HTTP)")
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
	owner := d.Listen
	if d.RootMode {
		owner += " · " + m.T("以 root 运行", "running as root")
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
				cert = m.T("证书不可读：", "certificate unreadable: ") + d.TLSCert.Error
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
	pairs = append(pairs, [2]string{m.T("浏览器配对", "Browser pairing"), m.T("wisputer pair 或在 TUI 按 p", "wisputer pair or press p in TUI")})
	pairs = append(pairs, [2]string{m.T("会话", "Sessions"), fmt.Sprintf("%d · %s", d.Sessions, m.T("按 m 管理", "press m to manage"))})
	pairs = append(pairs, [2]string{m.T("界面语言", "Language"), lang})
	if d.Gh0stOS {
		pairs = append(pairs,
			[2]string{m.T("更新", "Updates"), fmt.Sprintf("%s · %d", d.UpdateText, len(d.Update.Packages))},
		)
	}
	labelW := 14
	if w < 56 {
		labelW = 12
	}
	rows := kvRows(m, pairs, w, labelW)
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(m.T("按 p 生成配对码，按 7 或 w 开关 Web 面板，按 c 续期 Tailscale 证书，按 m 管理浏览器会话。",
		"Press p for a pairing code, 7 or w to toggle the web panel, c to renew the Tailscale certificate, or m to manage browser sessions."), w-2) {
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
		return m.T("启动失败：", "failed: ") + d.Web.Error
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
			m.T("关闭后可在本页按 7，或运行 wisputer web on 重新开启。",
				"Press 7 on this page or run `wisputer web on` to re-enable it."),
			func(m *Model) tea.Cmd {
				return m.runAction(&pendingAction{Path: "/api/web/toggle", Body: map[string]any{"enabled": false}})
			}))
	}
	return m.runAction(&pendingAction{Path: "/api/web/toggle", Body: map[string]any{"enabled": true}})
}

func (v *aboutView) renewCert(m *Model) tea.Cmd {
	if v.data == nil || !v.data.TLS || !v.data.TLSTailscale {
		return m.setFlash(m.T("仅 Tailscale 证书可续期", "Renewal requires a Tailscale certificate"), cYellow)
	}
	return m.push(newConfirmView(m.T("立即续期 TLS 证书？", "Renew the TLS certificate now?"),
		m.T("为设备 MagicDNS 名称续期 Tailscale 证书。",
			"Renews the Tailscale certificate for the device's MagicDNS name."),
		func(m *Model) tea.Cmd {
			return m.runAction(&pendingAction{Path: "/api/cert/refresh", Body: map[string]any{}})
		}))
}

// adminPrompt collects a new admin password twice and then asks for the
// device password through the shared password prompt.
func (v *aboutView) menu(m *Model) []menuItem {
	items := []menuItem{
		{Label: m.T("刷新", "Refresh"), Hint: "r", Action: func(m *Model) tea.Cmd { return v.Refresh(m) }},
		{Label: v.webToggleLabel(m) + m.T("（Web 面板开关）", " (web panel switch)"), Hint: "w", Action: func(m *Model) tea.Cmd { return v.toggleWeb(m) }},
		{Label: m.T("生成浏览器配对码", "Create browser pairing code"), Hint: "p", Action: func(m *Model) tea.Cmd { return v.pairBrowser(m) }},
	}
	if v.data != nil && v.data.TLS && v.data.TLSTailscale {
		items = append(items, menuItem{Label: m.T("续期 TLS 证书 (Tailscale)", "Renew TLS certificate (Tailscale)"), Hint: "c", Action: func(m *Model) tea.Cmd { return v.renewCert(m) }})
	}
	items = append(items,
		menuItem{Label: m.T("管理浏览器会话", "Manage browser sessions"), Hint: "m", Action: func(m *Model) tea.Cmd { return m.push(newSessionsView()) }},
		menuItem{Label: m.T("切换语言 (中文/English)", "Switch language (中文/English)"), Hint: "l", Action: func(m *Model) tea.Cmd { return m.toggleLang() }},
		menuItem{Label: m.T("帮助", "Help"), Hint: "?", Action: func(m *Model) tea.Cmd { return m.push(newHelpView()) }},
	)
	return items
}

// pairBrowser asks the local daemon for a one-time browser pairing code.
func (v *aboutView) pairBrowser(m *Model) tea.Cmd {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var out struct {
		Code      string `json:"code"`
		ExpiresIn int    `json:"expires_in"`
		LoginURL  string `json:"login_url"`
	}
	if err := m.client.Post(ctx, "/api/pair/new", string(m.lang), map[string]any{}, &out); err != nil {
		return m.push(newNoticeView(m.T("配对失败", "Pairing failed"), err.Error()))
	}
	mins := (out.ExpiresIn + 59) / 60
	msg := m.T("在浏览器打开登录页，输入以下一次性配对码：", "Open the login page in a browser and enter this one-time pairing code:") +
		"\n\n" + out.Code + "\n\n" + m.T("登录地址：", "Login URL: ") + out.LoginURL +
		"\n" + m.Tf("有效期 %d 分钟，仅可使用一次。", "Valid for %d minutes. Single use.", mins)
	return m.push(newNoticeView(m.T("浏览器配对码", "Browser pairing code"), msg))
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
	case "p":
		return true, v.pairBrowser(m)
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
		kind := s.Kind
		if kind == "pair" {
			if s.Persistent {
				kind = m.T("长期", "long")
			} else {
				kind = m.T("临时", "temp")
			}
		}
		r.add(pad(kind, 6, false), style{fg: cWhite, bg: bg, bold: sel})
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
		m.Tf("会话 %s（%s · %s）将立即退出。", "Session %s (%s · %s) will be signed out immediately.", s.ID, s.Kind, s.IP),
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
