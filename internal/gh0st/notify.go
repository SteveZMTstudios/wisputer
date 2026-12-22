package gh0st

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var noticeNameRe = regexp.MustCompile(`^[a-z0-9_-]{1,48}$`)

// NoticeDir returns the per-user Gh0st OS notification directory.
func NoticeDir(home string) string {
	return filepath.Join(home, ".local", "state", "gh0st", "notify")
}

// PostNotice writes one Gh0st OS user notification atomically. The shell
// watches this directory with inotify; a file named <app>.<tag> replaces any
// previous notice with the same id. Title and body are clipped to the lengths
// the Gh0st shell accepts (60 and 120 characters).
func PostNotice(home, app, tag, title, body, tone, open string, now time.Time) error {
	if !noticeNameRe.MatchString(app) || !noticeNameRe.MatchString(tag) {
		return errors.New("invalid notice app or tag")
	}
	if open != "" && !noticeNameRe.MatchString(open) {
		return errors.New("invalid notice open target")
	}
	switch tone {
	case "info", "ok", "warning", "critical":
	default:
		tone = "info"
	}
	title = noticeLine(title, 60)
	body = noticeLine(body, 120)
	if title == "" {
		return errors.New("notice title is empty")
	}
	var b strings.Builder
	b.WriteString("title=" + title + "\n")
	b.WriteString("body=" + body + "\n")
	b.WriteString("tone=" + tone + "\n")
	b.WriteString("time=" + strconv.FormatInt(now.Unix(), 10) + "\n")
	if open != "" {
		b.WriteString("open=" + open + "\n")
	}
	dir := NoticeDir(home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	id := app + "." + tag
	tmp := filepath.Join(dir, "."+id+".tmp")
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, id)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func noticeLine(s string, max int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\x00", "").Replace(strings.TrimSpace(s))
	rs := []rune(s)
	if len(rs) > max {
		rs = rs[:max]
	}
	return string(rs)
}
