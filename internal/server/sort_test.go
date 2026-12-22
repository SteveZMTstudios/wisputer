package server

import (
	"testing"

	"wisputer/internal/system"
)

func TestProcessSortingOrder(t *testing.T) {
	rows := []system.ProcessInfo{
		{PID: 1, User: "root", Name: "init", State: "S", CPUPercent: 0, RSSKB: 100},
		{PID: 2, User: "steve", Name: "zsh", State: "R", CPUPercent: 9.5, RSSKB: 500},
		{PID: 3, User: "daemon", Name: "apt", State: "D", CPUPercent: 1.0, RSSKB: 900},
	}
	tests := []struct {
		key  string
		want int
	}{
		{"cpu", 2},
		{"mem", 3},
		{"pid", 1},
		{"name", 3},  // apt < init < zsh
		{"user", 3},  // daemon < root < steve
		{"state", 3}, // D < R < S
	}
	for _, tc := range tests {
		cp := append([]system.ProcessInfo(nil), rows...)
		sortProcessRows(cp, tc.key)
		if cp[0].PID != tc.want {
			t.Errorf("sort %s first PID = %d, want %d", tc.key, cp[0].PID, tc.want)
		}
	}

}
