# Bundled wayvnc helper

`wayvnc-linux-arm64` is a stripped build of [wayvnc 0.9.1](https://github.com/any1/wayvnc)
(Debian `wayvnc_0.9.1.orig.tar.gz`), used only for the Virtual desktop page
when wisputer runs on linux/arm64. It is built against the libraries already
installed by Debian 13 / Gh0st OS (`libneatvnc0`, `libaml0`,
`libwayland-client0`, `libpixman-1-0`, `libdrm2`, `libgbm1`,
`libxkbcommon0`, `libjansson4`, `libturbojpeg0`, `libgnutls30`,
`libnettle8`, `libhogweed6`, `libgmp10`), with PAM and man pages disabled.

Two local fixes are applied on top of upstream 0.9.1:

1. **`src/output.c`** – Gh0st OS's desktop shell already owns the single
   `zwlr_output_power_manager_v1` client slot, so wayvnc's power request
   receives `failed` and upstream 0.9.1 leaves the output `UNKNOWN` and never
   starts screencopy. The fix treats the failed power request as `ON`, emits
   the power-change callback, and makes `output_acquire_power_on()` return
   success while power is already `ON`.
2. **`src/screencopy-interface.c`** – under sway 1.10 with the pixman
   renderer, `ext-image-copy-capture` returns uniform grey frames on the
   Cardputer Zero HDMI output. The helper forces the classic
   `zwlr-screencopy` implementation, which captures the real HDMI output
   (including the Gh0st OS lock screen / desktop).

The second patch is to `screencopy-interface.c`; the relevant lines are:

```c
/* force wlr-screencopy instead of ext-image-copy-capture */
if (0 && ext_image_copy_capture_manager && ext_output_image_capture_source_manager)
    return ext_image_copy_capture_impl.create(output, render_cursor);
...
if (0 && ext_image_copy_capture_manager && ext_output_image_capture_source_manager)
    return ext_image_copy_capture_impl.create_cursor(output, seat);
```

For the first patch, `output_power_failed()` sets `self->power = OUTPUT_POWER_ON`,
destroys the power object, clears the pointer, and calls `self->on_power_change(self)`;
`output_acquire_power_on()` starts with:

```c
if (output->power == OUTPUT_POWER_ON)
    return 1;
```

## License

wayvnc is distributed under the ISC license:

> Copyright (c) 2019-2024, any1
>
> Permission to use, copy, modify, and/or distribute this software for any
> purpose with or without fee is hereby granted, provided that the above
> copyright notice and this permission notice appear in all copies.
>
> THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH
> REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY
> AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL,
> DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER
> RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF
> CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN
> CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

It links against `libneatvnc` and `libaml` (also ISC licensed); the dynamic
libraries themselves are supplied by the system packages, not bundled here.
