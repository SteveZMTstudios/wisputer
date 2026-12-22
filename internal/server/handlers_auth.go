package server

import (
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"

	"wisputer/internal/auth"
	"wisputer/internal/gh0st"
)

type loginData struct {
	PlainHTTP  bool
	Next       string
	DeviceUser string
	AllowAdmin bool
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\r\n") {
		return "/"
	}
	return next
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, errMsg, next string) {
	cfg := s.Config()
	tr := s.langForReq(r)
	p := Page{
		Translator: tr,
		Title:      tr.T("登录", "Sign in"), Hostname: s.hostname(), Version: s.Version, Error: errMsg,
		Path: "/login", IsLogin: true,
		Data: loginData{
			PlainHTTP:  r.TLS == nil,
			Next:       safeNext(next),
			DeviceUser: cfg.Auth.DeviceUser,
			AllowAdmin: s.adminHash() != "",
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
	// Already signed in: go to the dashboard.
	if c, err := r.Cookie(cookieName); err == nil {
		if _, ok := s.Sessions.Lookup(c.Value, s.nowTime()); ok {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	s.renderLogin(w, r, http.StatusOK, "", r.URL.Query().Get("next"))
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	if !loginOriginAllowed(r) {
		s.renderLogin(w, r, http.StatusForbidden, "跨站登录请求已被拒绝", "")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, "请求格式错误", "")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	pw := r.PostForm.Get("password")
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
		s.renderLogin(w, r, http.StatusTooManyRequests,
			"尝试次数过多，"+strconv.Itoa(secs)+" 秒后重试", next)
		return
	}
	if wait, ok := s.LoginLim.Check("login:global", now); !ok {
		secs := int(math.Ceil(wait.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.renderLogin(w, r, http.StatusTooManyRequests, "登录尝试过于频繁，等待后重试", next)
		return
	}

	cfg := s.Config()
	kind := ""
	if pw != "" {
		if cfg.Auth.AllowDevicePassword {
			ok, err := gh0st.VerifyDevicePassword(r.Context(), s.Runner, s.P.Chkpwd, cfg.Auth.DeviceUser, []byte(pw))
			if err != nil {
				s.log.Error("device password check failed", "err", err)
			}
			if ok {
				kind = "device"
			}
		}
		if kind == "" {
			if h := s.adminHash(); h != "" && auth.VerifyAdminPassword(h, []byte(pw)) {
				kind = "admin"
			}
		}
	}
	pw = "" // drop reference; Go strings are immutable, request body is small and short-lived
	if kind == "" {
		s.LoginLim.Fail(key, now)
		s.LoginLim.Fail("login:global", now)
		s.renderLogin(w, r, http.StatusUnauthorized, "密码错误或登录失败", next)
		return
	}
	s.LoginLim.Success(key)
	s.LoginLim.Success("login:global")
	maxAge := -1
	if cfg.Session.AbsoluteHours > 0 {
		maxAge = cfg.Session.AbsoluteHours * 3600
	}
	token, sess, err := s.Sessions.Create(kind, ip, r.UserAgent(), now)
	if err != nil {
		s.log.Error("create session", "err", err)
		s.renderLogin(w, r, http.StatusInternalServerError, "无法创建会话", next)
		return
	}
	setSessionCookie(w, r, token, maxAge)
	s.log.Info("login ok", "kind", kind, "ip", ip, "session", sess.ID)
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
