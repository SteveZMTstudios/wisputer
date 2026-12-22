package server

import (
	"html/template"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/gh0st"
)

type loginData struct {
	PlainHTTP     bool
	Next          string
	Temporary     bool
	TemporaryNote string
	Notice        string
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\r\n") {
		return "/"
	}
	return next
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, errMsg, next string) {
	s.renderLoginWithState(w, r, status, errMsg, next, false)
}

func (s *Server) renderLoginWithState(w http.ResponseWriter, r *http.Request, status int, errMsg, next string, temporary bool) {
	s.renderLoginFull(w, r, status, errMsg, next, temporary, "")
}

func (s *Server) renderLoginFull(w http.ResponseWriter, r *http.Request, status int, errMsg, next string, temporary bool, notice string) {
	tr := s.langForReq(r)
	cfg := s.Config()
	p := Page{
		Translator: tr,
		Title:      tr.T("浏览器配对", "Browser pairing"), Hostname: s.hostname(), Version: s.Version, Error: errMsg,
		Path: "/login", IsLogin: true,
		Data: loginData{
			PlainHTTP: r.TLS == nil, Next: safeNext(next), Temporary: temporary, Notice: notice,
			TemporaryNote: tr.Tf("临时会话（%d 小时后自动退出；不勾选则在此浏览器保持登录 %d 天，直到主动退出）",
				"Temporary session (signs out after %d hours; leave unchecked to stay signed in on this browser for %d days until you sign out)",
				cfg.Session.TemporaryHours, cfg.Session.RememberDays),
		},
	}
	t, ok := s.Pages["login.html"]
	if !ok {
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	var buf strings.Builder
	if err := t.ExecuteTemplate(&buf, "login_page", p); err != nil {
		s.log.Error("render login", "err", err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(buf.String()))
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if _, ok := s.Sessions.Lookup(c.Value, s.nowTime()); ok {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	notice := ""
	if r.URL.Query().Get("requested") == "1" {
		tr := s.langForReq(r)
		notice = tr.T("已向设备发送配对请求通知。请在设备屏幕查看通知，或运行 wisputer pair / 在 TUI 关于页按 p 生成配对码。",
			"Pairing request sent to the device. Check the device notification, or run wisputer pair / press p on the TUI About page to generate a code.")
	}
	s.renderLoginFull(w, r, http.StatusOK, "", r.URL.Query().Get("next"), false, notice)
}

// handlePairRequest sends an unauthenticated browser's pairing request to the
// device owner through Gh0st OS notifications (rate-limited per IP).
func (s *Server) handlePairRequest(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	if !loginOriginAllowed(r) {
		s.renderLogin(w, r, http.StatusForbidden, tr.T("跨站登录请求已被拒绝", "Cross-site login request refused"), "")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, tr.T("请求格式错误", "Invalid request format"), "")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	now := s.nowTime()
	ip := "unknown"
	if pip := clientIP(r); pip != nil {
		ip = pip.String()
	}
	key := "pairreq:" + ip
	if wait, ok := s.PairLim.Allow(key, now); !ok {
		secs := int(math.Ceil(wait.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.renderLoginFull(w, r, http.StatusTooManyRequests,
			tr.Tf("配对请求过于频繁，%d 秒后重试", "Too many pairing requests; retry in %d s", secs), next, false, "")
		return
	}
	if !s.P.IsGh0stOS() {
		s.PairLim.Refund(key)
		s.renderLoginFull(w, r, http.StatusConflict,
			tr.T("此系统没有 Gh0st OS 通知；请在设备上运行 wisputer pair 生成配对码。",
				"This system has no Gh0st OS notifications; run wisputer pair on the device to create a code."), next, false, "")
		return
	}
	body := tr.Tf("来自 %s 的浏览器请求配对。请运行 wisputer pair，或在 Wisputer TUI 关于页按 p 生成配对码。",
		"A browser at %s requests pairing. Run wisputer pair, or press p on the Wisputer TUI About page, to create a code.", ip)
	if err := gh0st.PostNotice(s.P.Home, "wisputer", "pair",
		tr.T("浏览器配对请求", "Browser pairing request"), body, "warning", "wisputer", now); err != nil {
		s.PairLim.Refund(key)
		s.log.Warn("post pairing notification", "err", err)
		s.renderLoginFull(w, r, http.StatusInternalServerError,
			tr.T("无法写入设备通知：", "Could not write the device notification: ")+err.Error(), next, false, "")
		return
	}
	target := "/login?requested=1"
	if next != "/" {
		target += "&next=" + url.QueryEscape(next)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	if !loginOriginAllowed(r) {
		s.renderLogin(w, r, http.StatusForbidden, tr.T("跨站登录请求已被拒绝", "Cross-site login request refused"), "")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, tr.T("请求格式错误", "Invalid request format"), "")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	code := strings.TrimSpace(r.PostForm.Get("code"))
	temporary := r.PostForm.Get("temporary") != ""
	now := s.nowTime()
	ip := "unknown"
	if pip := clientIP(r); pip != nil {
		ip = pip.String()
	}
	key := "login:" + ip
	if wait, ok := s.LoginLim.Check(key, now); !ok {
		secs := int(math.Ceil(wait.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.renderLoginWithState(w, r, http.StatusTooManyRequests, tr.Tf("尝试次数过多，%d 秒后重试", "Too many attempts; retry in %d s", secs), next, temporary)
		return
	}
	if !s.Pairs.Consume(code, now) {
		s.LoginLim.Fail(key, now)
		s.renderLoginWithState(w, r, http.StatusUnauthorized, tr.T("配对码无效或已过期", "The pairing code is invalid or expired"), next, temporary)
		return
	}
	s.LoginLim.Success(key)
	cfg := s.Config()
	lifetime := time.Duration(cfg.Session.RememberDays) * 24 * time.Hour
	persistent := !temporary
	if temporary {
		lifetime = time.Duration(cfg.Session.TemporaryHours) * time.Hour
	}
	maxAge := int(lifetime.Seconds())
	token, sess, err := s.Sessions.Create("pair", ip, r.UserAgent(), now, lifetime, persistent)
	if err != nil {
		s.log.Error("create session", "err", err)
		s.renderLoginWithState(w, r, http.StatusInternalServerError, tr.T("无法创建会话", "Could not create a session"), next, temporary)
		return
	}
	setSessionCookie(w, r, token, maxAge)
	s.log.Info("browser paired", "ip", ip, "session", sess.ID)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if tok := sessionToken(r); tok != "" {
		s.Sessions.Revoke(tok)
	}
	setSessionCookie(w, r, "", -1)
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// --- reauth helpers shared by form actions and JSON API ---------------------

type privOutcome int

const (
	privOK privOutcome = iota
	privNeedPassword
	privWrongPassword
	privLocked
	privFailed
)

type privResult struct {
	Outcome privOutcome
	Tool    string // helper or sudo
	Message string
	RetryIn int
	Res     gh0st.HelperResult
}

// runHelperAction enforces web-side backoff, calls gh0st-helper with the given
// password (may be empty inside helper grace) and maps the outcome.
func (s *Server) runHelperAction(r *http.Request, verb []string, password string, limKey string) privResult {
	now := s.nowTime()
	if wait, ok := s.PrivLim.Check(limKey, now); !ok {
		return privResult{Outcome: privLocked, Tool: "helper", RetryIn: int(math.Ceil(wait.Seconds())),
			Message: "特权操作尝试过于频繁，等待后重试"}
	}
	res := s.Helper.Run(r.Context(), verb, []byte(password))
	switch {
	case res.OK():
		s.PrivLim.Success(limKey)
		return privResult{Outcome: privOK, Tool: "helper", Res: res}
	case res.Reauth():
		return privResult{Outcome: privNeedPassword, Tool: "helper", Res: res,
			Message: "需要设备密码"}
	case res.Code == gh0st.HelperWrongPass:
		s.PrivLim.Fail(limKey, now)
		return privResult{Outcome: privWrongPassword, Tool: "helper", Res: res,
			Message: "设备密码错误"}
	case res.Code == gh0st.HelperLocked:
		retry := res.LockSeconds
		if retry <= 0 {
			retry = 5
		}
		return privResult{Outcome: privLocked, Tool: "helper", RetryIn: retry, Res: res,
			Message: "gh0st-helper 已暂时锁定（" + strconv.Itoa(retry) + " 秒）；这也会影响设备 Settings 的密码输入"}
	default:
		return privResult{Outcome: privFailed, Tool: "helper", Res: res, Message: res.Message()}
	}
}

// helperFormError renders the right response for a form action whose helper
// call failed: reauth modal for missing password, or an alert fragment.
func (s *Server) helperFormError(w http.ResponseWriter, r *http.Request, res privResult, action string, fields map[string]string, reason string) {
	switch res.Outcome {
	case privNeedPassword:
		s.renderReauth(w, r, action, fields, "helper", reason, "")
	case privWrongPassword:
		s.renderReauth(w, r, action, fields, "helper", reason, "设备密码错误，重试")
	case privLocked:
		s.renderReauth(w, r, action, fields, "helper", reason, res.Message)
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(alertFragment("danger", res.Message)))
	}
}

func alertFragment(tone, msg string) string {
	if !validTones[tone] {
		tone = "info"
	}
	return `<div class="alert alert-` + tone + `" role="alert">` + template.HTMLEscapeString(msg) + `</div>`
}
