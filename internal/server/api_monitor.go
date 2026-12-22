package server

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/gh0st"
	"wisputer/internal/i18n"
	"wisputer/internal/runner"
	"wisputer/internal/system"
)

type signalSpec struct {
	name string
	num  int
}

var processSignals = map[string]signalSpec{
	"term": {"TERM", system.SignalTerm},
	"kill": {"KILL", system.SignalKill},
	"hup":  {"HUP", system.SignalHup},
	"int":  {"INT", system.SignalInt},
	"stop": {"STOP", system.SignalStop},
	"cont": {"CONT", system.SignalCont},
}

func (s *Server) apiProcesses(w http.ResponseWriter, r *http.Request) {
	snap := s.Sys.Processes()
	if q := r.URL.Query().Get("sort"); q != "" {
		sortProcessRows(snap.Processes, validProcessSort(q))
	}
	s.writeData(w, http.StatusOK, snap)
}

func (s *Server) apiProcessSignal(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	pidStr := r.PathValue("pid")
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		s.failSvc(w, errBad(tr.T("无效的 PID", "Invalid PID")))
		return
	}
	var body struct {
		Signal   string `json:"signal"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.processSignal(r.Context(), r, tr, pid, body.Signal, body.Password)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg})
}

// processSignal sends a signal to pid. Own processes of the device user are
// signalled directly like a desktop task manager; other users' processes (and
// every signal in root deployment) require the device password and go through
// sudo so no long-lived root privilege is ever held by the daemon.
func (s *Server) processSignal(ctx context.Context, r *http.Request, tr i18n.Translator, pid int, signal, password string) (string, *svcErr) {
	spec, ok := processSignals[strings.ToLower(strings.TrimSpace(signal))]
	if !ok {
		return "", errBad(tr.T("无效的信号（可用 term、kill、hup、int、stop、cont）",
			"Invalid signal (use term, kill, hup, int, stop, cont)"))
	}
	if pid <= 1 || pid == os.Getpid() {
		return "", errBad(tr.T("不能向 PID 1 或 wisputer 守护进程发送信号",
			"Refusing to signal PID 1 or the wisputer daemon"))
	}
	snap := s.Sys.Processes()
	var proc *system.ProcessInfo
	for i := range snap.Processes {
		if snap.Processes[i].PID == pid {
			proc = &snap.Processes[i]
			break
		}
	}
	if proc == nil {
		return "", &svcErr{Status: http.StatusNotFound, Code: "not_found",
			Message: tr.Tf("进程 %d 不存在或已退出", "Process %d does not exist or has exited", pid)}
	}
	if !gh0st.IsRoot() && proc.UID == system.CurrentUID() {
		if err := system.SignalProcess(pid, spec.num); err != nil {
			return "", errFail(tr.Tf("向 PID %d（%s）发送信号失败: %s", "Failed to signal PID %d (%s): %s",
				pid, proc.Name, err.Error()))
		}
		return tr.Tf("已向 PID %d（%s）发送 SIG%s", "Signalled PID %d (%s) with SIG%s",
			pid, proc.Name, spec.name), nil
	}
	limKey := s.privKey(r)
	if e := s.verifySudoPassword(r, tr, password, limKey); e != nil {
		return "", e
	}
	s.PrivLim.Success(limKey)
	killPath := s.P.Kill
	if killPath == "" {
		killPath = "/usr/bin/kill"
	}
	sudoPath, args := s.Sudoer.SudoArgv([]string{killPath, "-s", spec.name, strconv.Itoa(pid)})
	stdin := s.Sudoer.PasswordStdin([]byte(password))
	res := s.Runner.Run(ctx, runner.Request{
		Path: sudoPath, Args: args, Stdin: stdin, Timeout: 10 * time.Second, Env: runner.CleanEnv(""),
	})
	for i := range stdin {
		stdin[i] = 0
	}
	s.Sudoer.Clear(context.Background())
	if res.TimedOut {
		return "", errFail(tr.T("发送信号超时", "Sending the signal timed out"))
	}
	if res.ExitCode != 0 {
		msg := runner.Line(res.Stderr)
		if msg == "" {
			msg = runner.Line(res.Stdout)
		}
		if msg == "" {
			msg = tr.T("kill 命令失败", "kill failed")
		}
		return "", errFail(tr.T("发送信号失败: ", "Sending the signal failed: ") + runner.Sanitize(msg, 200))
	}
	return tr.Tf("已向 PID %d（%s）发送 SIG%s", "Signalled PID %d (%s) with SIG%s",
		pid, proc.Name, spec.name), nil
}

func (s *Server) apiServices(w http.ResponseWriter, r *http.Request) {
	snap := s.Sys.CollectUnits(r.Context())
	s.writeData(w, http.StatusOK, snap)
}

func (s *Server) apiServiceAction(w http.ResponseWriter, r *http.Request) {
	tr := s.apiLang(r)
	var body struct {
		Scope    string `json:"scope"`
		Unit     string `json:"unit"`
		Action   string `json:"action"`
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	msg, serr := s.serviceAction(r.Context(), r, tr, body.Scope, body.Unit, body.Action, body.Password)
	if serr != nil {
		s.failSvc(w, serr)
		return
	}
	s.writeData(w, http.StatusOK, map[string]any{"message": msg})
}

// serviceAction controls one systemd unit. User units run directly as the
// device user; system units verify the device password with sudo's PAM check,
// run `sudo -n systemctl ...`, and clear the sudo timestamp afterwards.
func (s *Server) serviceAction(ctx context.Context, r *http.Request, tr i18n.Translator, scope, unit, action, password string) (string, *svcErr) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	action = strings.ToLower(strings.TrimSpace(action))
	unit = strings.TrimSpace(unit)
	if !system.ValidScope(scope) {
		return "", errBad(tr.T("范围必须是 system 或 user", "Scope must be system or user"))
	}
	if !system.ValidUnitName(unit) {
		return "", errBad(tr.T("无效的 systemd 单元名", "Invalid systemd unit name"))
	}
	if !system.ValidUnitAction(action) {
		return "", errBad(tr.T("无效的服务操作（start、stop、restart、reload、enable、disable）",
			"Invalid service action (start, stop, restart, reload, enable=automatic, disable=manual)"))
	}
	systemctl := s.P.Systemctl
	if systemctl == "" {
		systemctl = "/usr/bin/systemctl"
	}
	argv := []string{systemctl, "--no-pager", "--no-ask-password"}
	if scope == "user" {
		argv = append(argv, "--user")
	}
	argv = append(argv, action, unit)
	var res runner.Result
	if scope == "user" {
		res = s.Runner.Run(ctx, runner.Request{Path: argv[0], Args: argv[1:], Timeout: 25 * time.Second})
	} else {
		limKey := s.privKey(r)
		if e := s.verifySudoPassword(r, tr, password, limKey); e != nil {
			return "", e
		}
		s.PrivLim.Success(limKey)
		sudoPath, args := s.Sudoer.SudoArgv(argv)
		stdin := s.Sudoer.PasswordStdin([]byte(password))
		res = s.Runner.Run(ctx, runner.Request{
			Path: sudoPath, Args: args, Stdin: stdin, Timeout: 25 * time.Second, Env: runner.CleanEnv(""),
		})
		for i := range stdin {
			stdin[i] = 0
		}
		s.Sudoer.Clear(context.Background())
	}
	if res.TimedOut {
		return "", errFail(tr.T("systemctl 超时", "systemctl timed out"))
	}
	if res.ExitCode != 0 {
		msg := runner.Line(res.Stderr)
		if msg == "" {
			msg = runner.Line(res.Stdout)
		}
		if msg == "" && res.Err != nil {
			msg = res.Err.Error()
		}
		if msg == "" {
			msg = tr.Tf("systemctl 退出码 %d", "systemctl exited with status %d", res.ExitCode)
			if res.ExitCode == 0 {
				msg = tr.T("systemctl 未能执行", "systemctl could not be run")
			}
		}
		return "", errFail(tr.T("systemctl 失败: ", "systemctl failed: ") + runner.Sanitize(msg, 220))
	}
	switch action {
	case "start":
		return tr.Tf("已启动 %s", "Started %s", unit), nil
	case "stop":
		return tr.Tf("已停止 %s", "Stopped %s", unit), nil
	case "restart":
		return tr.Tf("已重启 %s", "Restarted %s", unit), nil
	case "reload":
		return tr.Tf("已重新加载 %s", "Reloaded %s", unit), nil
	case "enable":
		return tr.Tf("已将 %s 的启动类型设为自动", "Set %s startup type to Automatic", unit), nil
	case "disable":
		return tr.Tf("已将 %s 的启动类型设为手动", "Set %s startup type to Manual", unit), nil
	default:
		return tr.Tf("已对 %s 执行 %s", "Ran %s on %s", action, unit), nil
	}
}
