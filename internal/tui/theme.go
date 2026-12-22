package tui

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// ANSI palette indices matching the 16-colour palette used by gh0st-term and
// the Peers terminal app. Colours are emitted as palette indices (SGR 30-37 /
// 90-97 foreground, 40-47 / 100-107 background) rather than 24-bit values so
// they render faithfully on the device terminal.
const (
	cNone   = -1
	cBlack  = 0
	cRed    = 1
	cBlue   = 4
	cGrey   = 8
	cGreen  = 10
	cYellow = 11
	cLtBlue = 12
	cWhite  = 15
)

// style is one text style. fg/bg are palette indices or cNone.
type style struct {
	fg, bg int
	bold   bool
}

func st(fg int) style { return style{fg: fg, bg: cNone} }

func stbg(fg, bg int, bold bool) style { return style{fg: fg, bg: bg, bold: bold} }

// selection background (palette 4) and normal bar background (palette 0).
const (
	bgSel = cBlue
	bgBar = cBlack
)

func sgr(s style) string {
	var b strings.Builder
	b.WriteString("\x1b[0")
	if s.bold {
		b.WriteString(";1")
	}
	if s.fg >= 0 && s.fg <= 15 {
		fg := s.fg
		// Grey (8) is unreadable on the selection blue; use off-white (7).
		if fg == cGrey && s.bg == bgSel {
			fg = 7
		}
		if fg < 8 {
			b.WriteByte(';')
			b.WriteString(itoa(30 + fg))
		} else {
			b.WriteByte(';')
			b.WriteString(itoa(90 + fg - 8))
		}
	}
	if s.bg >= 0 && s.bg <= 15 {
		if s.bg < 8 {
			b.WriteByte(';')
			b.WriteString(itoa(40 + s.bg))
		} else {
			b.WriteByte(';')
			b.WriteString(itoa(100 + s.bg - 8))
		}
	}
	b.WriteByte('m')
	return b.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// textWidth is the number of terminal cells s occupies.
func textWidth(s string) int { return runewidth.StringWidth(s) }

// clip cuts s to at most width cells, ending with '~' when truncated.
func clip(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if textWidth(s) <= width {
		return s
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if used+w > width-1 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	b.WriteByte('~')
	return b.String()
}

// sliceWidth returns the part of s starting at display-cell column start
// and at most width cells wide. Wide runes are never split.
func sliceWidth(s string, start, width int) string {
	if width <= 0 {
		return ""
	}
	if start < 0 {
		start = 0
	}
	var b strings.Builder
	col, used := 0, 0
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if col+w <= start {
			col += w
			continue
		}
		if col < start {
			col += w
			continue
		}
		if used+w > width {
			break
		}
		b.WriteRune(r)
		used += w
		col += w
	}
	return b.String()
}

// pad pads (or clips) s to exactly width cells.
func pad(s string, width int, right bool) string {
	s = clip(s, width)
	if width <= 0 {
		return ""
	}
	space := width - textWidth(s)
	if space < 0 {
		space = 0
	}
	if right {
		return strings.Repeat(" ", space) + s
	}
	return s + strings.Repeat(" ", space)
}

type seg struct {
	text  string
	style style
}

// row is one screen line made of styled segments with a fill background.
type row struct {
	segs []seg
	bg   int
}

func newRow(bg int, segs ...seg) row { return row{segs: segs, bg: bg} }

func textRow(text string, fg int, bg int) row {
	return row{segs: []seg{{text, style{fg: fg, bg: bg}}}, bg: bg}
}

func (r *row) add(text string, s style) *row {
	if s.bg == cNone {
		s.bg = r.bg
	}
	r.segs = append(r.segs, seg{text, s})
	return r
}

// render returns the line padded to width cells with ANSI SGR sequences.
func (r row) render(width int) string {
	var b strings.Builder
	used := 0
	for _, s := range r.segs {
		if used >= width {
			break
		}
		style := s.style
		if style.bg == cNone {
			style.bg = r.bg
		}
		t := clip(s.text, width-used)
		b.WriteString(sgr(style))
		b.WriteString(t)
		used += textWidth(t)
	}
	if used < width {
		b.WriteString(sgr(style{fg: cNone, bg: r.bg}))
		b.WriteString(strings.Repeat(" ", width-used))
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func plainRow(width int, text string, fg int) row { return textRow(pad(text, width, false), fg, cNone) }

// wrap text into lines of at most width cells, breaking at spaces when possible.
func wrapText(text string, width int) []string {
	if width < 4 {
		width = 4
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		for textWidth(para) > width {
			cut := width
			// try to break at a space in the second half
			r := []rune(para)
			used := 0
			lastSpace := -1
			cutAt := 0
			for i, ch := range r {
				w := runewidth.RuneWidth(ch)
				if used+w > width {
					break
				}
				used += w
				cutAt = i + 1
				if ch == ' ' {
					lastSpace = i
				}
			}
			if cutAt == 0 {
				break
			}
			if lastSpace > cutAt/2 {
				cutAt = lastSpace
			}
			out = append(out, strings.TrimRight(string(r[:cutAt]), " "))
			para = strings.TrimLeft(string(r[cutAt:]), " ")
			_ = cut
		}
		out = append(out, para)
	}
	return out
}

// headerRow builds the top title row: title on the left, optional right text.
func headerRow(title, right string, width int) row {
	r := row{bg: bgBar}
	r.add(" "+title, style{fg: cWhite, bg: bgBar, bold: true})
	if right != "" {
		room := width - textWidth(" "+title) - 2
		if room > 0 {
			r.add(" "+pad(right, room, true)+" ", style{fg: cGrey, bg: bgBar})
		}
	}
	return r
}

// footerHints builds a plain key hint row (used while typing instead of chips).
func footerHints(hints [][2]string) row {
	r := row{bg: bgBar}
	for _, h := range hints {
		r.add(" "+h[0], style{fg: cYellow, bg: bgBar, bold: true})
		r.add(" "+h[1], style{fg: cGrey, bg: bgBar})
	}
	return r
}

// chip is one action-bar item over key 4+slot.
type chip struct {
	slot  int    // 0..4 => keys 4..8
	label string // may contain '|' separated alternatives; first that fits wins
	style string // "", "main", "danger", "off"
	act   func(m *Model) teaCmd
}

// softkeyX are the centre x positions (in a 320 px wide screen) of keys 4..8.
var softkeyX = [5]int{49, 105, 161, 217, 273}

// chipBar renders the bottom action bar exactly over keys 4-8 on the device:
// labels are centred at the scaled softkey positions, pick the longest form
// from '|' alternatives that fits the key's room, and use blue/red/dim for
// main/danger/off.
func chipBar(width int, chips []chip) row {
	used := width - 1 // never write the last column of the bottom row
	if used < 1 {
		used = 1
	}
	cells := make([]seg, used)
	for i := range cells {
		cells[i] = seg{" ", style{fg: cGrey, bg: bgBar}}
	}
	room := 56*width/320 - 1
	if room < 3 {
		room = 3
	}
	for _, c := range chips {
		if c.slot < 0 || c.slot > 4 || c.label == "" {
			continue
		}
		forms := strings.Split(c.label, "|")
		label := ""
		for _, f := range forms {
			if textWidth(f) <= room {
				label = f
				break
			}
		}
		if label == "" {
			label = clip(forms[len(forms)-1], room)
		}
		label = clip(label, room)
		col := (softkeyX[c.slot]*width + 160) / 320
		start := col - textWidth(label)/2
		if start < 0 {
			start = 0
		}
		if start+textWidth(label) > used {
			start = used - textWidth(label)
		}
		fg := cWhite
		bold := c.style != "" && c.style != "off"
		switch c.style {
		case "main":
			fg = cBlue
		case "danger":
			fg = cRed
		case "off":
			fg = cGrey
		}
		i := start
		for _, r := range label {
			w := runewidth.RuneWidth(r)
			if i >= used {
				break
			}
			cells[i] = seg{string(r), style{fg: fg, bg: bgBar, bold: bold}}
			// Wide runes occupy two cells; mark the second cell with an empty
			// segment (zero columns when rendered) so the label has no gap.
			for k := 1; k < w && i+k < used; k++ {
				cells[i+k] = seg{"", style{fg: fg, bg: bgBar}}
			}
			i += w
		}
	}
	r := row{bg: bgBar}
	for _, c := range cells {
		r.segs = append(r.segs, c)
	}
	return r
}

// glyphs for the compact terminal: gh0st-term lacks a few glyphs, fall back
// to ASCII-friendly ones.
const (
	glyphOn     = "●"
	glyphOff    = "○"
	glyphCursor = "▸"
	glyphMenu   = "≡"
)
