package server

import (
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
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
			TemporaryNote: tr.Tf("临时会话（%d 小时后过期；默认登录 %d 天）",
				"Temporary session (expires in %d hours; default sign-in lasts %d days)",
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
	s.renderLoginFull(w, r, http.StatusOK, "", r.URL.Query().Get("next"), false, "")
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes())
	if !s.loginOriginAllowed(r) {
		s.renderLogin(w, r, http.StatusForbidden, tr.T("已拒绝跨站登录请求", "Cross-site login request blocked"), "")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, tr.T("请求格式无效", "Invalid request format"), "")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	code := strings.TrimSpace(r.PostForm.Get("code"))
	temporary := r.PostForm.Get("temporary") != ""
	now := s.nowTime()
	ip := "unknown"
	if pip := s.clientIP(r); pip != nil {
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
	s.setSessionCookie(w, r, token, maxAge)
	s.log.Info("browser paired", "ip", ip, "session", sess.ID)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if tok := sessionToken(r); tok != "" {
		if err := s.Sessions.Revoke(tok); err != nil {
			s.log.Error("persist session revoke", "err", err)
		}
	}
	s.setSessionCookie(w, r, "", -1)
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
func (s *Server) runHelperAction(r *http.Request, tr i18n.Translator, verb []string, password string, limKey string) privResult {
	now := s.nowTime()
	if wait, ok := s.PrivLim.Check(limKey, now); !ok {
		return privResult{Outcome: privLocked, Tool: "helper", RetryIn: int(math.Ceil(wait.Seconds())),
			Message: tr.T("尝试过于频繁，稍后重试", "Too many attempts. Try again later.")}
	}
	res := s.Helper.Run(r.Context(), verb, []byte(password))
	switch {
	case res.OK():
		s.PrivLim.Success(limKey)
		return privResult{Outcome: privOK, Tool: "helper", Res: res}
	case res.Reauth():
		return privResult{Outcome: privNeedPassword, Tool: "helper", Res: res,
			Message: tr.T("需要设备密码", "Device password required")}
	case res.Code == gh0st.HelperWrongPass:
		s.PrivLim.Fail(limKey, now)
		return privResult{Outcome: privWrongPassword, Tool: "helper", Res: res,
			Message: tr.T("设备密码错误", "Wrong device password")}
	case res.Code == gh0st.HelperLocked:
		retry := res.LockSeconds
		if retry <= 0 {
			retry = 5
		}
		return privResult{Outcome: privLocked, Tool: "helper", RetryIn: retry, Res: res,
			Message: tr.Tf("已暂时锁定，%d 秒后重试", "Temporarily locked. Try again in %d seconds.", retry)}
	default:
		return privResult{Outcome: privFailed, Tool: "helper", Res: res, Message: res.Message()}
	}
}

func alertFragment(tone, msg string) string {
	if !validTones[tone] {
		tone = "info"
	}
	return `<div class="alert alert-` + tone + `" role="alert">` + template.HTMLEscapeString(msg) + `</div>`
}
