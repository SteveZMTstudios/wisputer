package gh0st

import (
	"os"
	"path/filepath"
	"strings"
)

// Grants are the effective per-app permissions from the user's settings.
type Grants struct {
	Network  bool `json:"network"`
	Camera   bool `json:"camera"`
	Mic      bool `json:"mic"`
	Input    bool `json:"input"`
	Keyboard bool `json:"keyboard"`
}

// AppState is the merged user/runtime state for one app.
type AppState struct {
	Grants        Grants `json:"grants"`
	Pinned        bool   `json:"pinned"`
	PinIndex      int    `json:"pin_index"` // -1 when not pinned
	Folder        string `json:"folder"`
	Background    bool   `json:"background"`
	BackgroundSet *bool  `json:"background_set,omitempty"`
	Running       string `json:"running"` // stopped, running, paused, unknown
	MemoryBytes   int64  `json:"memory_bytes,omitempty"`
	PIDs          int    `json:"pids,omitempty"`
}

// Snapshot is everything the apps pages need, read under one call.
type Snapshot struct {
	Apps           []App               `json:"apps"`
	States         map[string]AppState `json:"states"` // keyed by stem
	Pins           []string            `json:"pins"`
	Gh0stOS        bool                `json:"gh0st_os"`
	InputMethods   bool                `json:"input_methods_installed"`
	SettingsBroken bool                `json:"settings_broken"`
	ConfigBroken   bool                `json:"config_broken"`
}

// ComputeStates merges scanned apps with user config and cgroup state.
func ComputeStates(apps []App, settings, cfg Dotted, pins []string, inputMethods bool, cgroupRoot string) map[string]AppState {
	out := make(map[string]AppState, len(apps))
	pinIdx := map[string]int{}
	for i, pin := range pins {
		if _, dup := pinIdx[pin]; !dup {
			pinIdx[pin] = i
		}
	}
	for _, a := range apps {
		st := AppState{PinIndex: -1}
		gr := func(leaf string, def bool) bool {
			if v, ok := settings.GetBool(AppKey(a.File, leaf)); ok {
				return v
			}
			return def
		}
		st.Grants.Network = gr("network", true)
		st.Grants.Camera = gr("camera", true)
		st.Grants.Mic = gr("mic", true)
		st.Grants.Input = !a.Ours && gr("input", false)
		st.Grants.Keyboard = !a.Ours && gr("keyboard", false)
		if idx, ok := pinIdx[a.File]; ok {
			st.Pinned = true
			st.PinIndex = idx
		}
		if v, ok := cfg.GetString(AppKey(a.File, "folder")); ok {
			st.Folder = strings.TrimSpace(v)
		}
		if v, ok := cfg.GetBool(AppKey(a.File, "background")); ok {
			v2 := v
			st.BackgroundSet = &v2
			st.Background = v
		} else {
			st.Background = a.BackgroundDeclared
		}
		if cgroupRoot != "" {
			rs := ReadCgroupState(cgroupRoot, a.Stem)
			st.Running, st.MemoryBytes, st.PIDs = rs.State, rs.MemoryBytes, rs.PIDs
		} else {
			st.Running = "unknown"
		}
		out[a.Stem] = st
	}
	return out
}

// LoadSnapshot reads apps plus user state. Broken user JSON files are
// reported via flags and treated as empty so one bad file does not hide apps.
func LoadSnapshot(p Paths) Snapshot {
	snap := Snapshot{States: map[string]AppState{}, Gh0stOS: p.IsGh0stOS()}
	apps, _ := ScanApps(p)
	snap.Apps = apps
	settings, err := ReadUserFile(p, FileSettings)
	if err != nil {
		snap.SettingsBroken = true
		settings = Dotted{}
	}
	cfg, err := ReadUserFile(p, FileConfig)
	if err != nil {
		snap.ConfigBroken = true
		cfg = Dotted{}
	}
	pins, err := ReadPins(p)
	if err != nil {
		snap.SettingsBroken = true
		pins = nil
	}
	snap.Pins = pins
	snap.InputMethods = InputMethodsInstalled(p.Bridges)
	snap.States = ComputeStates(apps, settings, cfg, pins, snap.InputMethods, p.CgroupRoot)
	if !snap.Gh0stOS {
		snap.Pins = nil
		for stem, st := range snap.States {
			st = AppState{PinIndex: -1, Running: "unknown"}
			snap.States[stem] = st
		}
	}
	return snap
}

// InputMethodsInstalled reports whether any bridge drop-in under the user's
// APPLaunch.service.d mentions an /usr/lib preload.
func InputMethodsInstalled(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || len(b) > 64*1024 {
			continue
		}
		text := string(b)
		if strings.Contains(text, "LD_PRELOAD") && strings.Contains(text, "/usr/lib/") {
			return true
		}
	}
	return false
}
