package server

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"wisputer/internal/auth"
	"wisputer/internal/i18n"
	"wisputer/web"
)

// Flash is a short message shown at the top of a page after a redirect.
type Flash struct {
	Tone    string
	Message string
}

// Page is the data passed to the base layout. Embedding i18n.Translator makes
// {{.T "中文" "English"}} available in every template.
type Page struct {
	i18n.Translator
	Title    string
	Nav      string
	Hostname string
	Version  string
	CSRF     string
	Path     string
	Session  *auth.Session
	HTTPS    bool
	Flash    *Flash
	Data     any
	Error    string
	IsLogin  bool
}

// langFor picks the language from the wisputer_lang cookie, then the
// daemon-persisted UI preference, then Accept-Language.
func (s *Server) langFor(r *http.Request) i18n.Lang {
	if c, err := r.Cookie("wisputer_lang"); err == nil {
		if l := i18n.Normalize(c.Value); l != "" {
			return l
		}
	}
	if l := s.preferredLang(); l != "" {
		return l
	}
	return i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// apiLang picks the language for JSON calls: ?lang=, then Accept-Language.
func (s *Server) apiLang(r *http.Request) i18n.Translator {
	if l := i18n.Normalize(r.URL.Query().Get("lang")); l != "" {
		return i18n.New(l)
	}
	if h := r.Header.Get("Accept-Language"); h != "" {
		return i18n.New(i18n.FromAcceptLanguage(h))
	}
	return i18n.New(s.langFor(r))
}

func (s *Server) langForReq(r *http.Request) i18n.Translator {
	return i18n.New(s.langFor(r))
}

// handleLang stores the chosen UI language and returns to next.
func (s *Server) handleLang(w http.ResponseWriter, r *http.Request) {
	code := strings.ToLower(r.PathValue("code"))
	l := i18n.Normalize(code)
	if l == "" {
		http.NotFound(w, r)
		return
	}
	if err := s.setPreferredLang(l); err != nil {
		s.log.Warn("save language preference", "err", err)
	}
	http.SetCookie(w, &http.Cookie{Name: "wisputer_lang", Value: string(l), Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
}

func (s *Server) loadTemplates() error {
	funcs := template.FuncMap{
		"icon":       iconFunc,
		"humanBytes": humanBytes,
		"mulKB": func(v any) uint64 {
			switch x := v.(type) {
			case uint64:
				return x * 1024
			case int64:
				if x > 0 {
					return uint64(x) * 1024
				}
			case int:
				if x > 0 {
					return uint64(x) * 1024
				}
			}
			return 0
		},
		"humanUptime": humanUptime,
		"fmtTime":     func(sec int64) string { return unixTime(sec).Format("2006-01-02 15:04:05") },
		"since":       func(sec int64) string { return humanAgo(time.Since(unixTime(sec))) },
		"add":         func(a, b int) int { return a + b },
		"sub":         func(a, b int) int { return a - b },
		"pctClass":    pctClass,
		"join":        strings.Join,
		"contains":    strings.Contains,
		"hasPrefix":   strings.HasPrefix,
		"default": func(v, d string) string {
			if v == "" {
				return d
			}
			return v
		},
		"short": func(s string, n int) string {
			if len(s) > n {
				return s[:n]
			}
			return s
		},
		"secToTime": func(sec int64) string { return unixTime(sec).Format("2006-01-02 15:04:05") },
		"derefPercent": func(p *int) int {
			if p == nil {
				return 0
			}
			return *p
		},
		"grantRow":    grantRow,
		"grantRowFor": grantRowFor,
		"intList":     func(vals ...int) []int { return vals },
	}
	s.Icons = map[string]template.HTML{}
	ents, err := fs.ReadDir(web.FS, "templates")
	if err != nil {
		return err
	}
	s.Pages = map[string]*template.Template{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") || e.Name() == "layout.html" {
			continue
		}
		t := template.New(e.Name()).Funcs(funcs)
		// Parse the page first; when it includes the layout via {{template "base"}},
		// both files must be in the same template set. Parse layout + page together.
		t, err := t.ParseFS(web.FS, "templates/layout.html", "templates/"+e.Name())
		if err != nil {
			return fmt.Errorf("parse template %s: %w", e.Name(), err)
		}
		s.Pages[e.Name()] = t
	}
	layoutOnly, err := template.New("layout.html").Funcs(funcs).ParseFS(web.FS, "templates/layout.html")
	if err != nil {
		return fmt.Errorf("parse layout.html: %w", err)
	}
	s.Pages["layout.html"] = layoutOnly
	return nil
}

// grantRowData feeds the shared app permission row template.
type grantRowData struct {
	i18n.Translator
	Leaf, Label, Description, Stem, CSRF, Back string
	On                                         bool
}

// grantRow builds a localized permission row for app_detail.html.
func grantRow(leaf string, on bool, stem, csrf string, tr i18n.Translator) grantRowData {
	return grantRowFor(leaf, on, stem, csrf, "/apps/"+stem, tr)
}

// grantRowFor is grantRow with an explicit return URL (Store detail pages).
func grantRowFor(leaf string, on bool, stem, csrf, back string, tr i18n.Translator) grantRowData {
	var label, desc string
	switch leaf {
	case "network":
		label = tr.T("网络 (Network)", "Network")
		desc = tr.T("开启后应用可访问网络（默认开启）。", "When on, the app can reach the network (on by default).")
	case "camera":
		label = tr.T("相机 (Camera)", "Camera")
		desc = tr.T("开启后应用可访问摄像头（默认开启）。", "When on, the app can use the camera (on by default).")
	case "mic":
		label = tr.T("麦克风 (Microphone)", "Microphone")
		desc = tr.T("开启后应用可录音（默认开启）。", "When on, the app can record audio (on by default).")
	case "input":
		label = tr.T("输入法 (Input methods)", "Input methods")
		desc = tr.T("允许输入法桥接库（LD_PRELOAD）读取按键并输入文字；桥接库可读取应用收到的每一个按键。", "Lets an input-method bridge (LD_PRELOAD) read keys and type into the app; a bridge sees every key the app receives.")
	case "keyboard":
		label = tr.T("直接键盘 (Direct keyboard)", "Direct keyboard")
		desc = tr.T("应用直接读取设备键盘、鼠标和手柄，并且可向设备键盘注入按键；仅在应用需要时开启。", "The app reads the device keyboard, mouse and gamepads directly and can inject keys into the device keyboard; enable only if the app requires it.")
	}
	return grantRowData{Translator: tr, Leaf: leaf, Label: label, Description: desc, Stem: stem, CSRF: csrf, Back: back, On: on}
}

func iconFunc(name string) template.HTML {
	data, err := web.FS.ReadFile("static/icons/" + name + ".svg")
	if err != nil {
		return template.HTML("")
	}
	// Icons come from the embedded, trusted Tabler icon set (MIT).
	return template.HTML(bytes.TrimSpace(data))
}

func (s *Server) hostname() string {
	h, _ := os.Hostname()
	return h
}

// renderPage executes the "base" template of pageFile with a Page envelope.
func (s *Server) renderPage(w http.ResponseWriter, r *http.Request, status int, pageFile, title, nav string, data any) {
	sess := sessionFrom(r)
	csrf := ""
	if sess != nil {
		csrf = sess.CSRF
	}
	p := Page{
		Translator: s.langForReq(r),
		Title:      title, Nav: nav, Hostname: s.hostname(), Version: s.Version,
		CSRF: csrf, Path: r.URL.Path, Session: sess, HTTPS: r.TLS != nil, Flash: flashFromQuery(r), Data: data,
	}
	t, ok := s.Pages[pageFile]
	if !ok {
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base", p); err != nil {
		s.log.Error("render page", "page", pageFile, "err", err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// renderPartial executes a named template from pageFile's template set.
func (s *Server) renderPartial(w http.ResponseWriter, pageFile, templateName string, data any) {
	t, ok := s.Pages[pageFile]
	if !ok {
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, templateName, data); err != nil {
		s.log.Error("render partial", "template", templateName, "err", err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

// ReauthData feeds the shared password dialog fragment.
type ReauthData struct {
	i18n.Translator
	Action string
	CSRF   string
	Fields map[string]string
	Reason string
	Hint   string
	User   string
	Error  string
	Tool   string // "helper" or "sudo"
}

func (s *Server) renderReauth(w http.ResponseWriter, r *http.Request, action string, fields map[string]string, tool, reason, errMsg string) {
	sess := sessionFrom(r)
	if sess == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	tr := s.langForReq(r)
	hint := tr.T("密码由 gh0st-helper 校验；成功后 5 分钟内其他特权操作无需再次输入。",
		"gh0st-helper verifies the password; after success, other privileged actions need no password for 5 minutes.")
	if tool == "sudo" {
		hint = tr.T("系统特权操作由 sudo 校验设备密码（密码经 stdin 传入）；操作结束后清除 sudo 时间戳。",
			"Privileged system operations check the device password with sudo (the password is sent on stdin); the sudo timestamp is cleared when the operation ends.")
	}
	user := s.Config().Auth.DeviceUser
	data := ReauthData{
		Translator: tr, Action: action, CSRF: sess.CSRF, Fields: fields, Reason: reason, Hint: hint, User: user, Error: errMsg, Tool: tool,
	}
	s.renderPartial(w, "layout.html", "reauth_modal", data)
}

func unixTime(sec int64) time.Time { return time.Unix(sec, 0) }

func humanAgo(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	default:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
}

func humanUptime(seconds float64) string {
	s := int64(seconds)
	d := s / 86400
	h := (s % 86400) / 3600
	m := (s % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("%dd %dh %dm", d, h, m)
	}
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm %ds", m, s%60)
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
		out = fmt.Sprintf("%.0f %s", math.Round(n), units[i])
	} else {
		out = fmt.Sprintf("%.1f %s", n, units[i])
	}
	if neg {
		return "-" + out
	}
	return out
}

func pctClass(p float64) string {
	switch {
	case p >= 90:
		return "bg-red"
	case p >= 75:
		return "bg-orange"
	default:
		return "bg-green"
	}
}
