package server

import _ "embed"

// bundledWayvnc is a privately built wayvnc 0.9.1 for linux/arm64 with two
// fixes needed on Cardputer Zero / Gh0st OS:
//   - treat zwlr-output-power-management failure as "powered on" so capture
//     starts even when the desktop shell already owns the single client slot;
//   - prefer classic wlr-screencopy under the pixman renderer, whose
//     ext-image-copy-capture path returns blank (grey) buffers here.
//
// It links only against libraries already present on the stock image
// (libneatvnc0, libaml0, libwayland-client0, libpixman-1-0, libdrm2, libgbm1,
// libxkbcommon0, libjansson4, libturbojpeg0, libgnutls30, libnettle8,
// libhogweed6, libgmp10). See vdesk_tools/README.md.
//
//go:embed vdesk_tools/wayvnc-linux-arm64
var bundledWayvnc []byte
