//go:build unix

package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"wisputer/internal/auth"
	"wisputer/internal/gh0st"
)

type wsFirstMsg struct {
	Type      string `json:"type"`
	CSRFToken string `json:"csrf_token"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
}

type wsClientMsg struct {
	Type  string `json:"type"`
	Data  string `json:"data"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	Token string `json:"token"`
}

func clampDim(n, def, min, max int) int {
	if n <= 0 {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

// handleTerminalWS upgrades to a WebSocket and bridges it to a PTY running as
// the device user. Auth = session cookie + same-origin + first-message CSRF.
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	tr := s.langForReq(r)
	// Authenticate before upgrading so failures return proper HTTP statuses.
	var sess *auth.Session
	rawToken := ""
	if c, err := r.Cookie(cookieName); err == nil {
		rawToken = c.Value
		if rec, ok := s.Sessions.Lookup(c.Value, s.nowTime()); ok {
			sess = rec
		}
	}
	if sess == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !s.sameOrigin(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	select {
	case s.termSem <- struct{}{}:
		defer func() { <-s.termSem }()
	default:
		http.Error(w, tr.T("终端会话数已达上限", "Terminal session limit reached"), http.StatusTooManyRequests)
		return
	}

	// Origin is already checked above; coder/websocket would otherwise apply
	// its own host check which also works behind the same host.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	s.termActive.Add(1)
	defer s.termActive.Add(-1)
	defer ws.Close(websocket.StatusNormalClosure, "bye")
	ws.SetReadLimit(64 * 1024)

	ctx := r.Context()
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, data, err := ws.Read(readCtx)
	cancel()
	if err != nil {
		return
	}
	var first wsFirstMsg
	if err := json.Unmarshal(data, &first); err != nil || first.Type != "open" {
		_ = ws.Close(websocket.StatusPolicyViolation, "expected open message")
		return
	}
	if err := auth.CheckCSRF(sess, first.CSRFToken); err != nil {
		_ = ws.Close(websocket.StatusPolicyViolation, "bad csrf token")
		return
	}
	cols := clampDim(first.Cols, 100, 20, 400)
	rows := clampDim(first.Rows, 30, 5, 200)

	cfg := s.Config()
	devUser := cfg.Auth.DeviceUser
	u, err := user.Lookup(devUser)
	if err != nil {
		s.sendWSJSON(ctx, ws, wsServerMsg{Type: "error", Message: tr.T("设备用户不存在", "Device user does not exist")})
		_ = ws.Close(websocket.StatusInternalError, "device user unavailable")
		return
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || uid == 0 {
		s.sendWSJSON(ctx, ws, wsServerMsg{Type: "error", Message: tr.T("拒绝以 root 启动终端", "Refusing to start a root terminal")})
		_ = ws.Close(websocket.StatusPolicyViolation, "refusing root terminal")
		return
	}
	gid, _ := strconv.Atoi(u.Gid)
	home := u.HomeDir
	shell := "/bin/bash"
	if sh := passwdShell(devUser); sh != "" {
		shell = sh
	}
	if st, err := os.Stat(shell); err != nil || !st.Mode().IsRegular() || !filepathIsAbs(shell) {
		shell = "/bin/bash"
	}

	cmd := exec.Command(shell, "-l")
	cmd.Dir = home
	env := []string{
		"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8",
		"HOME=" + home, "USER=" + devUser, "LOGNAME=" + devUser, "SHELL=" + shell,
		"PATH=/usr/local/bin:/usr/bin:/bin:/usr/local/games:/usr/games",
	}
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		env = append(env, "XDG_RUNTIME_DIR="+xdg)
	}
	cmd.Env = env
	if gh0st.IsRoot() && uid != 0 {
		// Optional root deployment: the web terminal still runs as the
		// unprivileged device user.
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		s.sendWSJSON(ctx, ws, wsServerMsg{Type: "error", Message: tr.T("终端启动失败", "Terminal failed to start")})
		_ = ws.Close(websocket.StatusInternalError, "pty failed")
		return
	}
	cleanup := func() {
		// Kill the whole session (shell + children), close the pty, and reap the
		// leader while its PID is still reserved. The earlier LIFO pair killed
		// the shell before SIGHUP/SIGTERM could reach it and left a delayed
		// SIGKILL aimed at an already-reaped PID.
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		}
		_ = ptmx.Close()
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			<-done
		}
	}
	defer cleanup()
	s.log.Info("terminal session open", "user", devUser, "session", sess.ID, "cols", cols, "rows", rows)
	defer s.log.Info("terminal session closed", "user", devUser, "session", sess.ID)

	// The PTY outlives normal HTTP request checks, so re-validate the session
	// periodically: a revoked/expired session or an idle terminal ends the
	// WebSocket (and the deferred cleanup kills the process group). Activity
	// in either direction keeps sliding the session's idle deadline.
	const terminalIdle = 30 * time.Minute
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	activity := make(chan struct{}, 1)
	touch := func() {
		select {
		case activity <- struct{}{}:
		default:
		}
	}
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		last := s.nowTime()
		lastSlide := last
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-activity:
				now := s.nowTime()
				last = now
				if now.Sub(lastSlide) < time.Minute {
					continue
				}
				lastSlide = now
				if _, ok := s.Sessions.Lookup(rawToken, now); !ok {
					stopWatch()
					return
				}
			case <-tick.C:
				now := s.nowTime()
				if !s.Sessions.Valid(rawToken, now) || now.Sub(last) > terminalIdle {
					stopWatch()
					return
				}
			}
		}
	}()
	touch()

	// PTY -> WebSocket
	ptyDone := make(chan struct{})
	go func() {
		defer close(ptyDone)
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				touch()
				wctx, cancelWrite := context.WithTimeout(watchCtx, 10*time.Second)
				err2 := ws.Write(wctx, websocket.MessageBinary, buf[:n])
				cancelWrite()
				if err2 != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	// When the shell exits (for example ^D at an empty prompt), notify the
	// browser and close the WebSocket so the PTY reader is released and the
	// client can close the terminal tab on its own.
	go func() {
		select {
		case <-ptyDone:
			_ = s.sendWSJSON(context.Background(), ws, wsServerMsg{Type: "exit", Code: 0})
			_ = ws.Close(websocket.StatusNormalClosure, "shell exited")
		case <-watchCtx.Done():
		}
	}()

	// WebSocket -> PTY
	for {
		typ, data, err := ws.Read(watchCtx)
		if err != nil {
			break
		}
		if typ != websocket.MessageText {
			continue
		}
		touch()
		var m wsClientMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "input":
			if m.Data != "" {
				if _, err := io.WriteString(ptmx, m.Data); err != nil {
					break
				}
			}
		case "resize":
			c := clampDim(m.Cols, cols, 20, 400)
			rr := clampDim(m.Rows, rows, 5, 200)
			_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(c), Rows: uint16(rr)})
		case "ping":
			_ = s.sendWSJSON(ctx, ws, wsServerMsg{Type: "pong"})
		}
	}
	_ = ws.Close(websocket.StatusNormalClosure, "bye")
	select {
	case <-ptyDone:
	case <-time.After(300 * time.Millisecond):
	}
}

func passwdShell(name string) string {
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ":")
		if len(parts) >= 7 && parts[0] == name {
			return parts[6]
		}
	}
	return ""
}

func filepathIsAbs(p string) bool { return strings.HasPrefix(p, "/") }
