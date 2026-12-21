package gh0st

import "strings"

// EscapeAppFile mirrors gh0st_core::apps::app_key's escaping of a desktop file
// name: every byte that is not ASCII alphanumeric becomes '_'. The ".desktop"
// suffix is part of the file name and is escaped too, so
// "zero-weather.desktop" becomes "zero_weather_desktop".
func EscapeAppFile(file string) string {
	var b strings.Builder
	b.Grow(len(file))
	for i := 0; i < len(file); i++ {
		c := file[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// AppKey returns the dotted Gh0st config key for a desktop file leaf, e.g.
// AppKey("zero-weather.desktop", "network") ==
// "gh0st.app.zero_weather_desktop.network".
func AppKey(file, leaf string) string {
	return "gh0st.app." + EscapeAppFile(file) + "." + leaf
}

// ValidStem reports whether s is an acceptable desktop stem / helper argument:
// [A-Za-z0-9._+-]{1,100}, not starting with a dot. Mirrors unsandboxed::is_stem.
func ValidStem(s string) bool {
	if s == "" || len(s) > 100 || s[0] == '.' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

// ValidPackage reports whether s looks like a Debian package name (lowercase
// alphanumerics plus +.-_, starting alphanumeric, at least two characters).
func ValidPackage(s string) bool {
	if len(s) < 2 || len(s) > 128 {
		return false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= '0' && c0 <= '9')) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// ValidFolder trims and validates a home-screen folder name. Empty means no
// folder. Maximum 32 characters, no slashes or control characters.
func ValidFolder(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if len([]rune(s)) > 32 {
		return "", false
	}
	for _, r := range s {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return s, true
}

// StableID strips a trailing ".desktop" suffix.
func StableID(file string) string { return strings.TrimSuffix(file, ".desktop") }
