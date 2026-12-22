package system

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"wisputer/internal/runner"
)

// UnitInfo is one systemd unit row for the service controller.
type UnitInfo struct {
	Name          string `json:"name"`
	Scope         string `json:"scope"` // system or user
	Description   string `json:"description"`
	Load          string `json:"load"`
	Active        string `json:"active"`
	Sub           string `json:"sub"`
	UnitFileState string `json:"unit_file_state,omitempty"`
}

// UnitSnapshot lists systemd services, sockets and timers in both scopes.
type UnitSnapshot struct {
	Units           []UnitInfo `json:"units"`
	Total           int        `json:"total"`
	SystemCount     int        `json:"system_count"`
	UserCount       int        `json:"user_count"`
	Running         int        `json:"running"`
	Failed          int        `json:"failed"`
	Enabled         int        `json:"enabled"`
	SystemAvailable bool       `json:"system_available"`
	UserAvailable   bool       `json:"user_available"`
	Error           string     `json:"error,omitempty"`
	Collected       int64      `json:"collected"`
}

var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9@_.:\\-]{1,128}\.(service|socket|timer)$`)

// ValidUnitName accept systemd unit names for the unit types we manage.
func ValidUnitName(name string) bool {
	return unitNameRe.MatchString(name) && !strings.Contains(name, "..") && !strings.HasPrefix(name, "-")
}

var unitActions = map[string]bool{
	"start": true, "stop": true, "restart": true, "reload": true,
	"enable": true, "disable": true,
}

// ValidUnitAction reports whether action is an allowed systemd verb.
func ValidUnitAction(action string) bool { return unitActions[action] }

// ValidScope reports whether scope is "system" or "user".
func ValidScope(scope string) bool { return scope == "system" || scope == "user" }

// CollectUnits lists systemd services, sockets and timers for system and user
// scopes. Each scope takes two systemctl calls; failures degrade to whatever
// the other scope returned instead of failing the whole dashboard.
func (c *Collector) CollectUnits(ctx context.Context) UnitSnapshot {
	c.defaults()
	snap := UnitSnapshot{Collected: time.Now().Unix(), Units: []UnitInfo{}}
	systemUnits, sysOK, sysErr := c.listUnitScope(ctx, "system")
	userUnits, userOK, userErr := c.listUnitScope(ctx, "user")
	snap.SystemAvailable = sysOK
	snap.UserAvailable = userOK
	if !sysOK {
		// Keep the known catalog visible when systemctl listing fails.
		for _, st := range c.services(ctx) {
			snap.Units = append(snap.Units, UnitInfo{
				Name: st.Name, Scope: st.Scope, Description: st.Purpose,
				Load: st.Load, Active: st.Active, Sub: st.Sub,
			})
		}
		snap.SystemAvailable = len(snap.Units) > 0
	} else {
		snap.Units = append(snap.Units, systemUnits...)
	}
	snap.Units = append(snap.Units, userUnits...)
	if !sysOK && !userOK {
		msg := sysErr
		if msg == "" {
			msg = userErr
		}
		if msg == "" {
			msg = "systemctl is unavailable"
		}
		snap.Error = runner.Sanitize(msg, 240)
	}
	sort.SliceStable(snap.Units, func(i, j int) bool {
		a, b := snap.Units[i], snap.Units[j]
		if a.Scope != b.Scope {
			return a.Scope == "system"
		}
		return a.Name < b.Name
	})
	for _, u := range snap.Units {
		snap.Total++
		if u.Scope == "user" {
			snap.UserCount++
		} else {
			snap.SystemCount++
		}
		if u.Active == "active" || u.Active == "activating" || u.Active == "reloading" {
			snap.Running++
		}
		if u.Active == "failed" {
			snap.Failed++
		}
		if u.UnitFileState == "enabled" || u.UnitFileState == "enabled-runtime" {
			snap.Enabled++
		}
	}
	return snap
}

func (c *Collector) systemctlPath() string {
	if c.Paths.Systemctl != "" {
		return c.Paths.Systemctl
	}
	return "/usr/bin/systemctl"
}

func (c *Collector) listUnitScope(ctx context.Context, scope string) ([]UnitInfo, bool, string) {
	prefix := []string{}
	if scope == "user" {
		prefix = append(prefix, "--user")
	}
	run := func(args []string) runner.Result {
		full := append(append([]string{}, prefix...), args...)
		return c.Runner.Run(ctx, runner.Request{Path: c.systemctlPath(), Args: full, Timeout: 6 * time.Second})
	}
	resUnits := run([]string{"list-units", "--all", "--type=service,socket,timer", "--no-legend", "--no-pager", "--plain"})
	if resUnits.TimedOut || (resUnits.Err != nil && len(resUnits.Stdout) == 0) || (resUnits.ExitCode != 0 && len(resUnits.Stdout) == 0) {
		msg := runner.Line(resUnits.Stderr)
		if msg == "" && resUnits.Err != nil {
			msg = resUnits.Err.Error()
		}
		return nil, false, msg
	}
	byName := map[string]*UnitInfo{}
	order := make([]string, 0, 64)
	for _, line := range strings.Split(string(resUnits.Stdout), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !ValidUnitName(f[0]) {
			continue
		}
		desc := ""
		if len(f) > 4 {
			desc = strings.Join(f[4:], " ")
		}
		if _, ok := byName[f[0]]; !ok {
			order = append(order, f[0])
		}
		byName[f[0]] = &UnitInfo{
			Name: f[0], Scope: scope, Load: f[1], Active: f[2], Sub: f[3],
			Description: runner.Sanitize(desc, 160),
		}
	}
	resFiles := run([]string{"list-unit-files", "--type=service,socket,timer", "--no-legend", "--no-pager", "--plain"})
	if resFiles.TimedOut || (resFiles.Err != nil && len(resFiles.Stdout) == 0) || (resFiles.ExitCode != 0 && len(resFiles.Stdout) == 0) {
		if len(byName) == 0 {
			msg := runner.Line(resFiles.Stderr)
			if msg == "" && resFiles.Err != nil {
				msg = resFiles.Err.Error()
			}
			if msg == "" {
				msg = runner.Line(resUnits.Stderr)
			}
			return nil, false, msg
		}
	}
	for _, line := range strings.Split(string(resFiles.Stdout), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !ValidUnitName(f[0]) {
			continue
		}
		state := f[1]
		if u, ok := byName[f[0]]; ok {
			u.UnitFileState = state
			continue
		}
		byName[f[0]] = &UnitInfo{
			Name: f[0], Scope: scope, Load: "not-loaded", Active: "inactive", Sub: "dead",
			UnitFileState: state,
		}
		order = append(order, f[0])
	}
	out := make([]UnitInfo, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out, true, ""
}

// UnitDescription returns a short fallback label when a unit has no comment.
func UnitDescription(u UnitInfo) string {
	if u.Description != "" {
		return u.Description
	}
	return u.Name
}

// ParseUnitList is exposed for tests of the systemctl plain output format.
func ParseUnitList(stdout, scope string) []UnitInfo {
	var out []UnitInfo
	for _, line := range strings.Split(stdout, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !ValidUnitName(f[0]) {
			continue
		}
		desc := ""
		if len(f) > 4 {
			desc = strings.Join(f[4:], " ")
		}
		out = append(out, UnitInfo{Name: f[0], Scope: scope, Load: f[1], Active: f[2], Sub: f[3], Description: desc})
	}
	return out
}
