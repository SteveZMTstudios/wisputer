package gh0st

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wisputer/internal/runner"
)

var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9@_.-]{1,80}$`)

// SystemLogUnits is the allowlist of system units shown in the system log tab.
var SystemLogUnits = []string{
	"wisputer.service", "gh0st-store.service", "gh0st-update-install.service",
	"gh0st-update-daily.service", "ssh.service", "NetworkManager.service",
	"tailscaled.service", "polkit.service",
}

// JournalArgs builds a safe journalctl argv. source is "user", "system", or
// "dmesg" (handled directly by ReadLogs). For user logs unit defaults to
// gh0st.service and may only be gh0st.service; for system logs unit must be in
// SystemLogUnits or empty (all).
func JournalArgs(source, unit string, lines int) ([]string, error) {
	if lines <= 0 {
		lines = 200
	}
	if lines > 2000 {
		lines = 2000
	}
	args := []string{"--no-pager", "-o", "short-iso", "-n", strconv.Itoa(lines)}
	switch source {
	case "", "user":
		args = append([]string{"--user"}, args...)
		if unit == "" {
			unit = "gh0st.service"
		}
		if unit != "gh0st.service" && unit != "APPLaunch.service" {
			return nil, errors.New("only the gh0st.service and APPLaunch.service user journals are available")
		}
		args = append(args, "-u", unit)
	case "system":
		if unit != "" {
			if !unitNameRe.MatchString(unit) {
				return nil, errors.New("invalid unit name")
			}
			ok := false
			for _, u := range SystemLogUnits {
				if u == unit {
					ok = true
					break
				}
			}
			if !ok {
				return nil, errors.New("unit is not in the log allowlist")
			}
			args = append(args, "-u", unit)
		}
	default:
		return nil, errors.New("unknown log source")
	}
	return args, nil
}

// LogBatch is the result of reading journal lines.
type LogBatch struct {
	Source  string   `json:"source"`
	Unit    string   `json:"unit"`
	Text    string   `json:"text"`
	Lines   []string `json:"lines"`
	Denied  bool     `json:"denied,omitempty"`
	Message string   `json:"message,omitempty"`
}

// ReadLogs runs journalctl with a fixed allowlisted argv. System journal
// access needs the caller to be in adm or systemd-journal; without it
// journalctl exits non-zero and we report a clear message. source="dmesg"
// reads the kernel ring buffer with the fixed /usr/bin/dmesg argv (it needs
// CAP_SYSLOG / dmesg_restrict=0; the packaged service carries CAP_SYSLOG).
func ReadLogs(ctx context.Context, r runner.Runner, p Paths, source, unit string, lines int) LogBatch {
	if r == nil {
		r = runner.OS{}
	}
	if source == "dmesg" {
		return ReadDmesg(ctx, r, lines)
	}
	if (source == "" || source == "user") && !p.IsGh0stOS() {
		if fi, err := os.Stat(p.AppsStock); err != nil || !fi.IsDir() {
			// A generic Linux system has no APPLaunch user unit: its daemon
			// logs live in the system journal under wisputer.service.
			source, unit = "system", "wisputer.service"
		}
	}
	args, err := JournalArgs(source, unit, lines)
	if err != nil {
		return LogBatch{Source: source, Unit: unit, Denied: true, Message: err.Error()}
	}
	if source == "" {
		source = "user"
	}
	if source == "user" && unit == "" {
		unit = "gh0st.service"
	}
	jc := p.Journalctl
	if jc == "" {
		jc = "/usr/bin/journalctl"
	}
	// Env is inherited: --user and system journal lookups rely on
	// XDG_RUNTIME_DIR and DBUS_SESSION_BUS_ADDRESS set by the systemd unit.
	res := r.Run(ctx, runner.Request{Path: jc, Args: args, Timeout: 8 * time.Second})
	if res.Err != nil || (res.ExitCode != 0 && len(res.Stdout) == 0) {
		msg := runner.Line(res.Stderr)
		if msg == "" {
			msg = runner.Line(res.Stdout)
		}
		if msg == "" && res.Err != nil {
			msg = res.Err.Error()
		}
		if msg == "" {
			msg = fmt.Sprintf("journalctl exited %d", res.ExitCode)
		}
		if source == "system" {
			return LogBatch{Source: source, Unit: unit, Denied: true,
				Message: "system journal is not readable by steve (add steve to the systemd-journal group to enable it): " + runner.Sanitize(msg, 120)}
		}
		return LogBatch{Source: source, Unit: unit, Message: runner.Sanitize(msg, 200)}
	}
	text := string(res.Stdout)
	if len(text) > 512*1024 {
		text = text[len(text)-512*1024:]
	}
	// Sanitize control characters in every line for safe rendering while
	// keeping the structure line-based.
	rawLines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	out := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		out = append(out, sanitizeLogLine(l, 600))
	}
	return LogBatch{Source: source, Unit: unit, Text: strings.Join(out, "\n"), Lines: out}
}

// ReadDmesg reads the kernel ring buffer and returns the last lines. No shell
// is involved; args are fixed.
func ReadDmesg(ctx context.Context, r runner.Runner, lines int) LogBatch {
	if r == nil {
		r = runner.OS{}
	}
	if lines <= 0 {
		lines = 200
	}
	if lines > 2000 {
		lines = 2000
	}
	res := r.Run(ctx, runner.Request{Path: "/usr/bin/dmesg", Args: []string{"--color=never"}, Timeout: 5 * time.Second})
	if res.Err != nil || (res.ExitCode != 0 && len(res.Stdout) == 0) {
		msg := runner.Line(res.Stderr)
		if msg == "" {
			msg = runner.Line(res.Stdout)
		}
		if msg == "" && res.Err != nil {
			msg = res.Err.Error()
		}
		if msg == "" {
			msg = fmt.Sprintf("dmesg exited %d", res.ExitCode)
		}
		return LogBatch{Source: "dmesg", Denied: true,
			Message: "kernel log is not readable (needs CAP_SYSLOG or dmesg_restrict=0): " + runner.Sanitize(msg, 120)}
	}
	text := string(res.Stdout)
	if len(text) > 512*1024 {
		text = text[len(text)-512*1024:]
	}
	rawLines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(rawLines) > lines {
		rawLines = rawLines[len(rawLines)-lines:]
	}
	out := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if l != "" {
			out = append(out, sanitizeLogLine(l, 600))
		}
	}
	return LogBatch{Source: "dmesg", Text: strings.Join(out, "\n"), Lines: out}
}

func sanitizeLogLine(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if len(out) > max {
		out = out[:max] + "~"
	}
	return out
}
