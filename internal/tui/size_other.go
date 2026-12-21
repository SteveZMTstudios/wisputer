//go:build !unix

package tui

func termPixelInfo() (cols, rows, xpixel, ypixel int) { return 0, 0, 0, 0 }
