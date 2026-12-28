package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wisputer/internal/i18n"
)

type teaCmd = tea.Cmd
type translator = i18n.Translator

// view is one screen on the TUI stack. Body returns content rows for the
// body area (between the title row and the bottom action/hint row).
type view interface {
	Title(m *Model) string
	Right(m *Model) string
	Body(m *Model, w, h int) []row
	Chips(m *Model) []chip
	Typing() bool
	Keys(m *Model, k string) (bool, tea.Cmd)
	Back(m *Model) (bool, tea.Cmd) // clear a filter etc.; false means pop/quit
	Footer(m *Model) [][2]string   // hints while typing (or non-compact)
	Init(m *Model) tea.Cmd
	Refresh(m *Model) tea.Cmd
	Update(m *Model, msg tea.Msg) (bool, tea.Cmd)
}

// MenuItem is one row of a menu overlay.
type menuItem struct {
	Label  string
	Hint   string
	Action func(m *Model) tea.Cmd
}

type clearFlashMsg struct{}

type actionDoneMsg struct {
	msg     string
	err     error
	pending *pendingAction
}

// pendingAction is a JSON API write that may need the device password.
type prefsMsg struct {
	lang  i18n.Lang
	err   error
	saved bool
}

type pendingAction struct {
	Path   string
	Body   map[string]any
	Tool   string // "helper", "sudo" or "account"
	Reason string
}

// Model is the Bubble Tea model for `wisputer tui`.
type Model struct {
	client    *Client
	tr        i18n.Translator
	lang      i18n.Lang
	compact   bool
	live      bool
	allowPref bool

	width, height    int
	layoutW, layoutH int
	wsXP, wsYP       int
	wsCols, wsRows   int

	stack []view

	flash      string
	flashTone  int
	flashUntil time.Time
	quitting   bool
}

// NewModel creates the TUI model. compact enables the gh0st-term layout
// (53-column panel, action bar over keys 4-8).
func NewModel(client *Client, lang i18n.Lang, compact bool) *Model {
	return newModelWithPrefs(client, lang, compact, true)
}

// NewModelFixedLang creates the TUI without loading the daemon's saved
// language preference (used when --lang is passed explicitly).
func NewModelFixedLang(client *Client, lang i18n.Lang, compact bool) *Model {
	return newModelWithPrefs(client, lang, compact, false)
}

func newModelWithPrefs(client *Client, lang i18n.Lang, compact, allowPref bool) *Model {
	if lang == "" {
		lang = DetectLang()
	}
	m := &Model{client: client, lang: lang, tr: i18n.New(lang), compact: compact, allowPref: allowPref, width: 45, height: 10}
	root := &rootView{}
	m.stack = []view{root}
	m.computeLayout()
	return m
}

// SetLive enables periodic refresh in the processes and services views.
func (m *Model) SetLive(live bool) { m.live = live }

// DetectLang picks the TUI language: WISPUTER_LANG, then LANG/LC_ALL, default en.
func DetectLang() i18n.Lang {
	for _, k := range []string{"WISPUTER_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if l := i18n.Normalize(v); l != "" {
				return l
			}
		}
	}
	return i18n.EN
}

// CompactFromEnv reports whether the gh0st-term action-bar layout should be
// used automatically (TERM_PROGRAM=gh0st-term or WISPUTER_COMPACT=1).
func CompactFromEnv() bool {
	if os.Getenv("WISPUTER_COMPACT") == "1" {
		return true
	}
	if os.Getenv("TERM_PROGRAM") == "gh0st-term" {
		return true
	}
	return false
}

func (m *Model) T(zh, en string) string            { return m.tr.T(zh, en) }
func (m *Model) Tf(zh, en string, a ...any) string { return m.tr.Tf(zh, en, a...) }

// horizontalPanner is implemented by views that scroll long lines sideways.
type horizontalPanner interface {
	PanX(delta int) bool
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	cols, rows, xp, yp := termPixelInfo()
	m.wsCols, m.wsRows, m.wsXP, m.wsYP = cols, rows, xp, yp
	m.computeLayout()
	var cmds []tea.Cmd
	if len(m.stack) > 0 {
		if cmd := m.stack[0].Init(m); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if m.allowPref && m.client != nil {
		cmds = append(cmds, fetchPrefsCmd(m.client))
	}
	return tea.Batch(cmds...)
}

func (m *Model) computeLayout() {
	w, h := m.width, m.height
	if w <= 0 {
		w = 45
	}
	if h <= 0 {
		h = 10
	}
	if !m.compact {
		if w > 120 {
			w = 120
		}
		if w < 20 {
			w = 20
		}
		if h < 6 {
			h = 6
		}
		m.layoutW, m.layoutH = w, h
		return
	}
	// gh0st-term: Fit shows at most 53x14 (Terminus 12: 6x12 cells on the
	// 320x144 area under the top bar). In Magnify the program gets a larger
	// grid (80x24 default) and we lay out inside the part the panel shows.
	cols, rows := m.width, m.height
	if cols <= 0 || rows <= 0 {
		cols, rows = 45, 10
	}
	if cols > 53 || rows > 14 {
		cw, ch := 6, 12
		if m.wsCols > 0 && m.wsXP > 0 {
			if v := m.wsXP / m.wsCols; v > 0 {
				cw = v
			}
		}
		if m.wsRows > 0 && m.wsYP > 0 {
			if v := m.wsYP / m.wsRows; v > 0 {
				ch = v
			}
		}
		if max := 320 / cw; cols > max {
			cols = max
		}
		if max := 144 / ch; rows > max {
			rows = max
		}
	}
	if cols < 20 {
		cols = 20
	}
	if rows < 6 {
		rows = 6
	}
	m.layoutW, m.layoutH = cols, rows
}

// push adds a view to the stack and returns its init command.
func (m *Model) push(v view) tea.Cmd { m.stack = append(m.stack, v); return v.Init(m) }

// pop removes the top view (never the root) and refreshes the new top.
func (m *Model) pop() tea.Cmd {
	if len(m.stack) <= 1 {
		m.quitting = true
		return tea.Quit
	}
	m.stack = m.stack[:len(m.stack)-1]
	return m.stack[len(m.stack)-1].Refresh(m)
}

// popSilent removes the top view without refreshing.
func (m *Model) popSilent() bool {
	if len(m.stack) <= 1 {
		return false
	}
	m.stack = m.stack[:len(m.stack)-1]
	return true
}

func (m *Model) top() view { return m.stack[len(m.stack)-1] }

// setFlash stores a timed message shown inverted in the title row (as Peers
// shows its flash messages in Gh0st).
func (m *Model) setFlash(text string, tone int) tea.Cmd {
	m.flash = text
	m.flashTone = tone
	m.flashUntil = time.Now().Add(3 * time.Second)
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return clearFlashMsg{} })
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		c, r, xp, yp := termPixelInfo()
		m.wsCols, m.wsRows, m.wsXP, m.wsYP = c, r, xp, yp
		m.computeLayout()
		return m, nil
	case clearFlashMsg:
		if !time.Now().Before(m.flashUntil) {
			m.flash = ""
		}
		return m, nil
	case actionDoneMsg:
		return m, m.handleActionDone(msg)
	case prefsMsg:
		if msg.saved {
			if msg.err != nil {
				return m, m.setFlash(m.T("保存语言设置失败：", "Failed to save the language preference: ")+errText(m, msg.err), cYellow)
			}
			return m, nil
		}
		if msg.err == nil && msg.lang != "" && m.allowPref && msg.lang != m.lang {
			m.lang = msg.lang
			m.tr = i18n.New(m.lang)
		}
		return m, nil
	case tea.KeyMsg:
		k := msg.String()
		if k == "ctrl+c" {
			m.quitting = true
			return m, tea.Quit
		}
		top := m.top()
		if top.Typing() {
			handled, cmd := top.Keys(m, k)
			_ = handled
			return m, cmd
		}
		// Logs and similar views can claim left/right (and the device's z/c
		// keys) for horizontal panning; z still backs out at column zero.
		if k == "left" || k == "z" || k == "Z" {
			if p, ok := top.(horizontalPanner); ok && p.PanX(-4) {
				return m, nil
			}
		} else if k == "right" || k == "c" || k == "C" {
			if p, ok := top.(horizontalPanner); ok && p.PanX(4) {
				return m, nil
			}
		}
		// gh0st-term action bar: digits 4-8 trigger chips, 4 backs out.
		if m.compact && len(k) == 1 && k[0] >= '4' && k[0] <= '8' {
			if k == "4" {
				return m, m.backOrPop()
			}
			slot := int(k[0] - '4')
			for _, c := range top.Chips(m) {
				if c.slot == slot && c.style != "off" && c.act != nil {
					return m, c.act(m)
				}
			}
			return m, nil
		}
		switch k {
		case "esc", "left", "z", "Z":
			return m, m.backOrPop()
		case "q":
			return m, m.backOrPop()
		case "?":
			return m, m.push(newHelpView())
		}
		_, cmd := top.Keys(m, k)
		return m, cmd
	default:
		if len(m.stack) > 0 {
			_, cmd := m.top().Update(m, msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *Model) backOrPop() tea.Cmd {
	top := m.top()
	if handled, cmd := top.Back(m); handled {
		return cmd
	}
	return m.pop()
}

func (m *Model) handleActionDone(msg actionDoneMsg) tea.Cmd {
	if msg.err == nil {
		// Close a password prompt that submitted this action.
		if _, ok := m.top().(*passwordView); ok {
			m.popSilent()
		}
		if _, ok := m.top().(*inputView); ok {
			m.popSilent()
		}
		var cmds []tea.Cmd
		text := msg.msg
		if text == "" {
			text = m.T("操作完成", "Done")
		}
		cmds = append(cmds, m.setFlash(text, cGreen))
		cmds = append(cmds, m.top().Refresh(m))
		return tea.Batch(cmds...)
	}
	var ae *APIError
	if !errors.As(msg.err, &ae) {
		m.stack = append(m.stack, newNoticeView(m.T("操作失败", "Action failed"), msg.err.Error()))
		return nil
	}
	switch ae.Code {
	case "reauth_required":
		if _, ok := m.top().(*passwordView); ok {
			m.popSilent()
		}
		pv := newPasswordView(msg.pending, "")
		return m.push(pv)
	case "wrong_password":
		if pv, ok := m.top().(*passwordView); ok {
			pv.errMsg = m.T("设备密码错误", "Wrong device password")
			pv.value = ""
			return nil
		}
		return m.push(newPasswordView(msg.pending, m.T("设备密码错误", "Wrong device password")))
	case "locked":
		if _, ok := m.top().(*passwordView); ok {
			m.popSilent()
		}
		m.stack = append(m.stack, newNoticeView(m.T("暂时锁定", "Temporarily locked"), ae.Message))
		return nil
	default:
		if _, ok := m.top().(*passwordView); ok {
			m.popSilent()
		}
		m.stack = append(m.stack, newNoticeView(m.T("操作失败", "Action failed"), ae.Message))
		return nil
	}
}

// runAction sends a pending action and returns the resulting command.
func (m *Model) runAction(pa *pendingAction) tea.Cmd {
	c := m.client
	lang := string(m.lang)
	return func() tea.Msg {
		body := map[string]any{}
		for k, v := range pa.Body {
			body[k] = v
		}
		// Fill language placeholder or keep as is.
		var out struct {
			Message string `json:"message"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		err := c.Post(ctx, pa.Path, lang, body, &out)
		return actionDoneMsg{msg: out.Message, err: err, pending: pa}
	}
}

// withPassword returns a copy of pa with the password filled in.
func withPassword(pa *pendingAction, pw string) *pendingAction {
	body := map[string]any{}
	for k, v := range pa.Body {
		body[k] = v
	}
	body["password"] = pw
	cp := *pa
	cp.Body = body
	return &cp
}

// View implements tea.Model.
func (m *Model) View() string {
	w, h := m.layoutW, m.layoutH
	if w < 20 {
		w = 45
	}
	if h < 6 {
		h = 10
	}
	top := m.top()
	bodyH := h - 2
	if bodyH < 1 {
		bodyH = 1
	}
	rows := make([]row, 0, h)
	rows = append(rows, headerRow(top.Title(m), top.Right(m), w))
	body := top.Body(m, w, bodyH)
	for i := 0; i < bodyH; i++ {
		if i < len(body) {
			rows = append(rows, body[i])
		} else {
			rows = append(rows, row{bg: cNone})
		}
	}
	if m.compact && !top.Typing() {
		chips := top.Chips(m)
		if len(m.stack) > 1 {
			chips = append([]chip{{slot: 0, label: m.T("← 返回|返回|←", "← Back|Back|←")}}, chips...)
		}
		rows = append(rows, chipBar(w, chips))
	} else if top.Typing() {
		hints := top.Footer(m)
		if len(hints) == 0 {
			hints = [][2]string{{"Enter", m.T("完成", "done")}, {"4", m.T("返回", "back")}}
		}
		rows = append(rows, footerHints(hints))
	} else {
		rows = append(rows, footerHints([][2]string{{"F/X", m.T("移动", "move")}, {"Enter", m.T("打开", "open")}, {"/", m.T("过滤", "filter")}, {"?", m.T("帮助", "help")}}))
	}
	if m.flash != "" && time.Now().Before(m.flashUntil) {
		fr := row{bg: m.flashTone}
		fr.add(" "+m.flash, style{fg: cBlack, bg: m.flashTone, bold: true})
		rows[0] = fr
	}
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(r.render(w))
	}
	return b.String()
}

func fetchPrefsCmd(c *Client) tea.Cmd {
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var out struct {
			Lang string `json:"lang"`
		}
		err := c.Get(ctx, "/api/prefs", "", &out)
		return prefsMsg{lang: i18n.Normalize(out.Lang), err: err}
	}
}

func savePrefsCmd(c *Client, lang i18n.Lang) tea.Cmd {
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var out struct {
			Message string `json:"message"`
		}
		err := c.Post(ctx, "/api/prefs", string(lang), map[string]any{"lang": string(lang)}, &out)
		return prefsMsg{lang: lang, err: err, saved: true}
	}
}

// --- key helpers (Peers conventions) -----------------------------------------

func isUp(k string) bool   { return k == "up" || k == "f" || k == "F" || k == ";" }
func isDown(k string) bool { return k == "down" || k == "x" || k == "X" || k == "." }
func isOK(k string) bool   { return k == "enter" || k == "right" || k == "c" || k == "C" }
func isPgUp(k string) bool { return k == "pgup" }
func isPgDn(k string) bool { return k == "pgdown" }

// moveSel adjusts sel by delta inside [0, n) without wrapping (list pages
// scroll like Peers; wrap only where there are few items).
func moveSel(sel, delta, n int) int {
	if n <= 0 {
		return 0
	}
	sel += delta
	if sel < 0 {
		sel = 0
	}
	if sel >= n {
		sel = n - 1
	}
	return sel
}

// clampScroll keeps sel visible in a window of height h with top offset.
func clampScroll(sel, top, h, n int) int {
	if sel < top {
		top = sel
	}
	if sel >= top+h {
		top = sel - h + 1
	}
	if top > n-h {
		top = n - h
	}
	if top < 0 {
		top = 0
	}
	return top
}

// emptyRows renders a centered-ish message wrapped to width.
func emptyRows(text string, w int, fg int) []row {
	var rows []row
	rows = append(rows, row{bg: cNone})
	for _, l := range wrapText(text, w-2) {
		rows = append(rows, textRow(" "+l, fg, cNone))
	}
	return rows
}

// findMatches is a small filter helper: returns indices where all lowercased
// fields contain q.
func matchesQuery(fields []string, q string) bool {
	if q == "" {
		return true
	}
	q = strings.ToLower(q)
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

func runeCount(s string) int { return len([]rune(s)) }

func dropLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}

// stateText returns a localized running-state word and colour.
func (m *Model) stateText(st string) (string, int) {
	switch st {
	case "running":
		return m.T("运行中", "running"), cGreen
	case "paused":
		return m.T("暂停", "paused"), cYellow
	case "stopped":
		return m.T("停止", "stopped"), cGrey
	default:
		return m.T("未知", "unknown"), cGrey
	}
}

// filterBar renders a filter input row shown above the list/action rows.
func filterBar(active bool, text string, matches, w int, tr translator) row {
	r := row{bg: bgBar}
	r.add(" / ", style{fg: cYellow, bg: bgBar, bold: true})
	shown := text
	if active {
		shown += "_"
	}
	r.add(shown, style{fg: cWhite, bg: bgBar})
	r.add("  "+itoa(matches)+" "+tr.T("项", "match"), style{fg: cGrey, bg: bgBar})
	if active {
		r.add("  "+tr.T("Enter 完成", "Enter done"), style{fg: cGrey, bg: bgBar})
	}
	return r
}

// isBackKey reports whether k is a back/cancel key in list/menu views, where
// z is also the compact-layout back key.
func isBackKey(k string) bool { return k == "esc" || k == "left" || k == "z" || k == "Z" }

// isTypingBackKey is the narrower cancel set for text/password fields: z and Z
// must be typeable characters there.
func isTypingBackKey(k string) bool { return k == "esc" || k == "left" }
