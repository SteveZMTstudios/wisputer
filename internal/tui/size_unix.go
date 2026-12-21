//go:build unix

package tui

import "golang.org/x/sys/unix"

// termPixelInfo returns the terminal pixel size reported by TIOCGWINSZ.
func termPixelInfo() (cols, rows, xpixel, ypixel int) {
	ws, err := unix.IoctlGetWinsize(int(1), unix.TIOCGWINSZ)
	if err != nil || ws == nil {
		return 0, 0, 0, 0
	}
	return int(ws.Col), int(ws.Row), int(ws.Xpixel), int(ws.Ypixel)
}
