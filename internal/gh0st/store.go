package gh0st

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"wisputer/internal/i18n"
)

// StoreApp is one catalog record (14 tab-separated fields after "app").
type StoreApp struct {
	Package  string `json:"package"`
	Version  string `json:"version"`
	Size     uint64 `json:"size"`
	SHA256   string `json:"sha256"`
	Category string `json:"category"`
	Flags    string `json:"flags"`
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Author   string `json:"author"`
	Licence  string `json:"licence"`
	URL      string `json:"url"`
	CNURL    string `json:"cn_url"`
	Share    string `json:"share"`
	Desktop  string `json:"desktop"`
}

// Catalog is the parsed /var/lib/gh0st/store/catalog file.
type Catalog struct {
	Date      int64      `json:"date"`
	Expires   int64      `json:"expires"`
	AboutHash string     `json:"about_sha256"`
	AboutSize uint64     `json:"about_size"`
	IconsHash string     `json:"icons_sha256"`
	IconsSize uint64     `json:"icons_size"`
	Apps      []StoreApp `json:"apps"`
	byPkg     map[string]int
}

// Find looks up an app by package name. The catalog may come from JSON
// (where the private index is not serialized), so fall back to a scan.
func (c *Catalog) Find(pkg string) (StoreApp, bool) {
	if c == nil {
		return StoreApp{}, false
	}
	if c.byPkg != nil {
		i, ok := c.byPkg[pkg]
		if !ok || i < 0 || i >= len(c.Apps) {
			return StoreApp{}, false
		}
		return c.Apps[i], true
	}
	for _, a := range c.Apps {
		if a.Package == pkg {
			return a, true
		}
	}
	return StoreApp{}, false
}

const storeCatalogMagic = "gh0st-store 1"

// ParseCatalog parses the line-oriented Gh0st store catalog. Unknown keys are
// skipped; a malformed app line fails the whole catalog, as in Gh0st.
func ParseCatalog(text string) (*Catalog, error) {
	c := &Catalog{byPkg: map[string]int{}}
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != storeCatalogMagic {
		return nil, errors.New("catalog: unsupported magic")
	}
	seen := map[string]bool{}
	for i := 1; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		if line == "" {
			continue
		}
		// Records are tab-separated ("app\t..."), header keys are space-separated.
		sep := strings.IndexAny(line, " \t")
		key, rest := line, ""
		if sep >= 0 {
			key, rest = line[:sep], line[sep+1:]
		}
		if key == "app" || key == "app-pin" {
			f := strings.Split(line, "\t")
			if len(f) < 15 {
				return nil, fmt.Errorf("catalog: line %d: app record needs 14 fields after 'app', got %d", i+1, len(f)-1)
			}
			size, err := strconv.ParseUint(f[3], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("catalog: line %d: bad size", i+1)
			}
			a := StoreApp{
				Package: f[1], Version: f[2], Size: size, SHA256: strings.ToLower(f[4]),
				Category: f[5], Flags: f[6], Title: f[7], Summary: f[8], Author: f[9],
				Licence: f[10], URL: f[11], CNURL: f[12], Share: f[13], Desktop: f[14],
			}
			if !ValidPackage(a.Package) || len(a.SHA256) != 64 || a.Version == "" {
				return nil, fmt.Errorf("catalog: line %d: invalid app record", i+1)
			}
			// Fields after desktop (index 14) are ignored for forward
			// compatibility with newer catalogs.
			if seen[a.Package] {
				return nil, fmt.Errorf("catalog: line %d: duplicate package %s", i+1, a.Package)
			}
			seen[a.Package] = true
			c.byPkg[a.Package] = len(c.Apps)
			c.Apps = append(c.Apps, a)
			continue
		}
		val := strings.TrimSpace(rest)
		switch key {
		case "date":
			c.Date, _ = strconv.ParseInt(val, 10, 64)
		case "expires":
			c.Expires, _ = strconv.ParseInt(val, 10, 64)
		case "about":
			h, n, _ := strings.Cut(val, " ")
			c.AboutHash = h
			c.AboutSize, _ = strconv.ParseUint(strings.TrimSpace(n), 10, 64)
		case "icons":
			h, n, _ := strings.Cut(val, " ")
			c.IconsHash = h
			c.IconsSize, _ = strconv.ParseUint(strings.TrimSpace(n), 10, 64)
		default:
			// Unknown keys are skipped on purpose (forward compatibility).
		}
	}
	if c.Date == 0 || c.Expires == 0 {
		return nil, errors.New("catalog: missing date or expires")
	}
	return c, nil
}

// Screenshot is one entry in an app's about record.
type Screenshot struct {
	SHA256 string `json:"sha256,omitempty"` // empty means unpinned ("-")
	URL    string `json:"url"`
}

// AboutApp is one app's description and screenshots.
type AboutApp struct {
	Description string       `json:"description"`
	Shots       []Screenshot `json:"shots,omitempty"`
}

// ParseAbout parses /var/lib/gh0st/store/about.
func ParseAbout(text string) map[string]AboutApp {
	out := map[string]AboutApp{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 {
			continue
		}
		about := AboutApp{Description: strings.ReplaceAll(f[1], `\n`, "\n")}
		for _, s := range f[2:] {
			h, u, ok := strings.Cut(s, " ")
			if !ok || u == "" {
				continue
			}
			if h == "-" {
				h = ""
			}
			about.Shots = append(about.Shots, Screenshot{SHA256: strings.ToLower(h), URL: u})
		}
		out[f[0]] = about
	}
	return out
}

// Icons is the parsed /var/lib/gh0st/store/icons pack.
type Icons struct {
	data  []byte
	index map[string][2]int // package -> offset, length relative to payload
}

// ParseIcons parses "gh0st-icons 1" + index lines + blank line + PNG payload.
func ParseIcons(data []byte) (*Icons, error) {
	end := -1
	for i := 0; i+1 < len(data); i++ {
		if data[i] == '\n' && data[i+1] == '\n' {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, errors.New("icons: missing header terminator")
	}
	head := strings.Split(string(data[:end]), "\n")
	if len(head) == 0 || strings.TrimSpace(head[0]) != "gh0st-icons 1" {
		return nil, errors.New("icons: unsupported magic")
	}
	base := end + 2
	ic := &Icons{data: data, index: map[string][2]int{}}
	for _, l := range head[1:] {
		f := strings.Fields(l)
		if len(f) != 3 {
			continue
		}
		off, err1 := strconv.Atoi(f[1])
		n, err2 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || off < 0 || n <= 0 || base+off+n > len(data) {
			continue
		}
		ic.index[f[0]] = [2]int{base + off, n}
	}
	return ic, nil
}

// PNG returns the icon bytes for pkg when present and starting with the PNG
// signature.
func (ic *Icons) PNG(pkg string) ([]byte, bool) {
	if ic == nil {
		return nil, false
	}
	loc, ok := ic.index[pkg]
	if !ok {
		return nil, false
	}
	b := ic.data[loc[0] : loc[0]+loc[1]]
	if !IsPNG(b) {
		return nil, false
	}
	return b, true
}

// IsPNG checks the 8-byte PNG signature.
func IsPNG(b []byte) bool {
	sig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if len(b) < len(sig) {
		return false
	}
	for i := range sig {
		if b[i] != sig[i] {
			return false
		}
	}
	return true
}

// StoreState is /var/lib/gh0st/store/state.
type StoreState struct {
	Refreshed int64    `json:"refreshed"`
	Ended     int64    `json:"ended"`
	Op        string   `json:"op"`
	Outcome   string   `json:"outcome"`
	Packages  []string `json:"packages"`
	Failed    string   `json:"failed"`
	Detail    string   `json:"detail"`
}

// ParseStoreState parses the engine state key=value lines.
func ParseStoreState(text string) StoreState {
	var s StoreState
	for _, line := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if !ok {
			continue
		}
		switch k {
		case "refreshed":
			s.Refreshed, _ = strconv.ParseInt(v, 10, 64)
		case "ended":
			s.Ended, _ = strconv.ParseInt(v, 10, 64)
		case "op":
			s.Op = v
		case "outcome":
			s.Outcome = v
		case "packages":
			s.Packages = strings.Fields(v)
		case "failed":
			s.Failed = v
		case "detail":
			s.Detail = v
		}
	}
	return s
}

// StoreOutcomeTextFor maps engine outcome words to short explanations in the
// selected language. Unknown words are returned unchanged.
func StoreOutcomeTextFor(word string, lang i18n.Lang) string {
	tr := i18n.New(lang)
	switch word {
	case "", "none":
		return tr.T("从未运行", "never run")
	case "ok":
		return tr.T("正常", "ok")
	case "offline":
		return tr.T("网络离线", "network is offline")
	case "bad_signature", "signature":
		return tr.T("应用目录签名校验失败", "catalog signature check failed")
	case "stale":
		return tr.T("应用列表已过期，请刷新", "the app list expired; refresh it")
	case "clock":
		return tr.T("时钟不正确", "the clock is wrong")
	case "checksum":
		return tr.T("下载的软件包校验和不匹配", "downloaded package checksum mismatch")
	case "changed":
		return tr.T("M5 服务器上的应用版本已变化", "the app version changed on M5's server")
	case "depends":
		return tr.T("无法满足依赖关系", "dependencies cannot be satisfied")
	case "locked":
		return tr.T("另一个安装任务正在运行", "another install is running")
	case "space":
		return tr.T("磁盘空间不足", "not enough disk space")
	case "battery":
		return tr.T("电量过低，请充电至至少 30%", "battery is too low; charge to at least 30%")
	case "failed":
		return tr.T("失败", "failed")
	}
	return word
}

// StoreOutcomeText returns the English outcome explanation.
func StoreOutcomeText(word string) string { return StoreOutcomeTextFor(word, i18n.EN) }

// Progress is the update engine's /run/*/progress line.
type Progress struct {
	Install bool   `json:"install"`
	Phase   string `json:"phase"` // lists, download, install, clean
	Percent *int   `json:"percent,omitempty"`
	Done    uint64 `json:"done"`
	Total   uint64 `json:"total"`
	N       uint32 `json:"n"`
	M       uint32 `json:"m"`
	Item    string `json:"item"`
}

// ParseProgress parses the tab-separated progress line. It returns nil for an
// empty or malformed line.
func ParseProgress(text string) *Progress {
	line := strings.SplitN(strings.TrimRight(text, "\r\n"), "\n", 2)[0]
	f := strings.Split(line, "\t")
	if len(f) < 8 {
		return nil
	}
	p := &Progress{Install: f[0] == "install", Phase: f[1], Item: strings.Join(f[7:], " ")}
	switch f[1] {
	case "lists", "download", "install", "clean":
	default:
		return nil
	}
	if f[2] != "-" {
		if n, err := strconv.Atoi(f[2]); err == nil && n >= 0 && n <= 100 {
			p.Percent = &n
		}
	}
	p.Done, _ = strconv.ParseUint(f[3], 10, 64)
	p.Total, _ = strconv.ParseUint(f[4], 10, 64)
	n, _ := strconv.ParseUint(f[5], 10, 32)
	m, _ := strconv.ParseUint(f[6], 10, 32)
	p.N, p.M = uint32(n), uint32(m)
	return p
}

// StoreView is the merged read-only view of the Store engine state.
type StoreView struct {
	Catalog   *Catalog            `json:"catalog"`
	About     map[string]AboutApp `json:"about,omitempty"`
	State     StoreState          `json:"state"`
	Progress  *Progress           `json:"progress,omitempty"`
	Installed map[string]string   `json:"installed"` // package -> installed version
	Updates   []string            `json:"updates"`   // catalog package names with newer versions
	LoadedAt  int64               `json:"loaded_at"`
	Errors    []string            `json:"errors,omitempty"`
}

// LoadStoreView reads the engine files. Missing pieces are reported in Errors
// instead of failing, so the UI can show "no app list yet".
func LoadStoreView(p Paths) StoreView {
	v := StoreView{About: map[string]AboutApp{}, Installed: map[string]string{}, Updates: []string{}}
	if data, err := os.ReadFile(filepath.Join(p.StoreDir, "catalog")); err == nil {
		if c, err := ParseCatalog(string(data)); err == nil {
			v.Catalog = c
		} else {
			v.Errors = append(v.Errors, err.Error())
		}
	} else if !os.IsNotExist(err) {
		v.Errors = append(v.Errors, err.Error())
	}
	if data, err := os.ReadFile(filepath.Join(p.StoreDir, "about")); err == nil {
		v.About = ParseAbout(string(data))
	}
	if data, err := os.ReadFile(filepath.Join(p.StoreDir, "state")); err == nil {
		v.State = ParseStoreState(string(data))
	}
	if data, err := os.ReadFile(filepath.Join(p.StoreRunDir, "progress")); err == nil {
		v.Progress = ParseProgress(string(data))
	}
	if pkgs, err := LoadDpkgStatus(p.DpkgStatus); err == nil {
		for name, pkg := range pkgs {
			if pkg.Installed {
				v.Installed[name] = pkg.Version
			}
		}
	}
	if v.Catalog != nil {
		for _, a := range v.Catalog.Apps {
			if iv, ok := v.Installed[a.Package]; ok && NewerDebVersion(a.Version, iv) {
				v.Updates = append(v.Updates, a.Package)
			}
		}
	}
	return v
}
