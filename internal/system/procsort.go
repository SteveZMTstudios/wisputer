package system

import (
	"sort"
	"strings"
)

// ProcessSortKeys is the canonical list of process sort keys shared by the
// web handler, API and TUI.
var ProcessSortKeys = []string{"cpu", "mem", "pid", "name", "user", "state"}

// NormalizeProcessSort returns key when valid, otherwise "cpu".
func NormalizeProcessSort(key string) string {
	for _, k := range ProcessSortKeys {
		if key == k {
			return key
		}
	}
	return "cpu"
}

// SortProcesses orders rows in place for the given sort key. All keys use a
// deterministic tie-breaker: larger RSS first, then smaller PID.
func SortProcesses(rows []ProcessInfo, key string) {
	key = NormalizeProcessSort(key)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch key {
		case "mem":
			if a.RSSKB != b.RSSKB {
				return a.RSSKB > b.RSSKB
			}
		case "pid":
			if a.PID != b.PID {
				return a.PID < b.PID
			}
		case "name":
			if !strings.EqualFold(a.Name, b.Name) {
				return strings.ToLower(a.Name) < strings.ToLower(b.Name)
			}
		case "user":
			if a.User != b.User {
				return a.User < b.User
			}
		case "state":
			if a.State != b.State {
				return a.State < b.State
			}
		default: // cpu
			if a.CPUPercent != b.CPUPercent {
				return a.CPUPercent > b.CPUPercent
			}
		}
		if a.RSSKB != b.RSSKB {
			return a.RSSKB > b.RSSKB
		}
		return a.PID < b.PID
	})
}
