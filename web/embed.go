// Package web embeds wisputer's HTML templates and static assets (Tabler,
// HTMX, xterm.js, icons) so the binary is fully self-contained.
package web

import "embed"

//go:embed templates static
var FS embed.FS
