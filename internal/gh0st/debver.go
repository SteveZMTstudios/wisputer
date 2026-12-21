package gh0st

import "strings"

// CompareDebVersions compares two Debian versions like dpkg does (deb-version
// policy 5.6.12; mirrors gh0st_core::debver): epoch, then upstream, then
// revision. It returns -1, 0 or 1.
func CompareDebVersions(a, b string) int {
	ea, ua, ra := splitDebVersion(a)
	eb, ub, rb := splitDebVersion(b)
	if ea < eb {
		return -1
	}
	if ea > eb {
		return 1
	}
	if c := compareDebPart(ua, ub); c != 0 {
		return c
	}
	return compareDebPart(ra, rb)
}

// NewerDebVersion reports whether new is strictly later than old.
func NewerDebVersion(new, old string) bool { return CompareDebVersions(new, old) > 0 }

func splitDebVersion(v string) (uint64, string, string) {
	v = strings.TrimSpace(v)
	var epoch uint64
	rest := v
	if i := strings.IndexByte(v, ':'); i >= 0 {
		allDigits := i > 0
		for j := 0; j < i; j++ {
			if v[j] < '0' || v[j] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			for j := 0; j < i; j++ {
				epoch = epoch*10 + uint64(v[j]-'0')
			}
			rest = v[i+1:]
		}
	}
	if i := strings.LastIndexByte(rest, '-'); i >= 0 {
		return epoch, rest[:i], rest[i+1:]
	}
	return epoch, rest, ""
}

func compareDebPart(a, b string) int {
	for len(a) > 0 || len(b) > 0 {
		na := 0
		for na < len(a) && !isDigit(a[na]) {
			na++
		}
		nb := 0
		for nb < len(b) && !isDigit(b[nb]) {
			nb++
		}
		sa, sb := a[:na], b[:nb]
		for i := 0; i < na || i < nb; i++ {
			var ca, cb byte
			hasA, hasB := i < na, i < nb
			if hasA {
				ca = sa[i]
			}
			if hasB {
				cb = sb[i]
			}
			oa, ob := debCharOrder(ca, hasA), debCharOrder(cb, hasB)
			if oa != ob {
				if oa < ob {
					return -1
				}
				return 1
			}
		}
		a, b = a[na:], b[nb:]
		da := 0
		for da < len(a) && isDigit(a[da]) {
			da++
		}
		db := 0
		for db < len(b) && isDigit(b[db]) {
			db++
		}
		if c := compareDebDigits(a[:da], b[:db]); c != 0 {
			return c
		}
		a, b = a[da:], b[db:]
	}
	return 0
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// debCharOrder: '~' sorts first, then end of part, then letters, then
// everything else (with their byte value plus 256).
func debCharOrder(c byte, present bool) int {
	if !present {
		return 0
	}
	if c == '~' {
		return -1
	}
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		return int(c)
	}
	return int(c) + 256
}

func compareDebDigits(a, b string) int {
	sa := strings.TrimLeft(a, "0")
	sb := strings.TrimLeft(b, "0")
	if len(sa) != len(sb) {
		if len(sa) < len(sb) {
			return -1
		}
		return 1
	}
	if sa < sb {
		return -1
	}
	if sa > sb {
		return 1
	}
	return 0
}
