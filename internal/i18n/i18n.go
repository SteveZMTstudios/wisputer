// Package i18n holds wisputer's tiny two-language string selector. Every
// user-facing string in the Go code and templates is written as a
// (中文, English) pair next to its use, so neither language can drift away
// silently and new strings are translated by construction.
package i18n

import (
	"fmt"
	"strings"
)

// Lang is a supported UI language.
type Lang string

const (
	ZH Lang = "zh"
	EN Lang = "en"
)

// Normalize maps a user-supplied tag to a supported language. Anything that
// is not clearly Chinese selects English, matching the project rule that
// English is always available.
func Normalize(s string) Lang {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(s, "zh"):
		return ZH
	case strings.HasPrefix(s, "en"):
		return EN
	}
	return ""
}

// FromAcceptLanguage parses an HTTP Accept-Language header and picks zh or en.
// Defaults to Chinese (the device's primary audience) when nothing matches.
func FromAcceptLanguage(header string) Lang {
	best := Lang("")
	bestQ := -1.0
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag, q := part, 1.0
		if i := strings.IndexByte(part, ';'); i >= 0 {
			tag = strings.TrimSpace(part[:i])
			rest := strings.TrimSpace(part[i+1:])
			if strings.HasPrefix(rest, "q=") {
				_, _ = fmt.Sscanf(rest[2:], "%f", &q)
			}
		}
		l := Normalize(tag)
		if l != "" && q > bestQ {
			best, bestQ = l, q
		}
	}
	if best != "" {
		return best
	}
	return ZH
}

// Translator selects between a Chinese and an English string.
type Translator struct {
	Lang Lang
}

// New returns a Translator for lang (unknown falls back to English).
func New(lang Lang) Translator {
	if lang != ZH {
		lang = EN
	}
	return Translator{Lang: lang}
}

// T picks zh or en.
func (t Translator) T(zh, en string) string {
	if t.Lang == ZH {
		return zh
	}
	if en != "" {
		return en
	}
	return zh
}

// Tf formats the chosen string with fmt.Sprintf.
func (t Translator) Tf(zh, en string, args ...any) string {
	return fmt.Sprintf(t.T(zh, en), args...)
}
