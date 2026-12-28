package tui

import (
	"context"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"time"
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
		return m.T("无法连接 wisputer 守护进程（本地 socket 不可用）：", "Cannot reach the wisputer daemon (local socket unavailable): ") + err.Error()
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
