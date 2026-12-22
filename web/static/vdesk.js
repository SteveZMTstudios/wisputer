/* Minimal RFB 3.8 / raw-encoding VNC client over the wisputer WebSocket. */
(function () {
  "use strict";
  var root = document.getElementById("vdesk-root");
  if (!root) return;
  var canvas = document.getElementById("vdesk-canvas");
  var statusEl = document.getElementById("vdesk-status");
  var recon = document.getElementById("vdesk-reconnect");
  var csrf = root.getAttribute("data-csrf") || "";
  var statusText = function (key, fallback) { var v = root.getAttribute("data-s-" + key); return v === null ? fallback : v; };
  var ctx = canvas.getContext("2d");
  var ws = null, buf = new Uint8Array(0), state = "version";
  var fbW = 0, fbH = 0, bpp = 4, rmax = 255, gmax = 255, bmax = 255, rshift = 16, gshift = 8, bshift = 0, bigEndian = 0;
  var secTypes = [], rectsLeft = 0, rectX = 0, rectY = 0, rectW = 0, rectH = 0;
  var buttons = 0, lastX = -1, lastY = -1;

  function setStatus(text, tone) {
    if (!statusEl) return;
    statusEl.textContent = text;
    statusEl.className = "badge " + (tone === "ok" ? "bg-green-lt" : tone === "err" ? "bg-red-lt" : "bg-secondary-lt");
  }
  function append(chunk) {
    var out = new Uint8Array(buf.length + chunk.length);
    out.set(buf, 0); out.set(chunk, buf.length);
    buf = out;
  }
  function take(n) { var r = buf.subarray(0, n); buf = buf.subarray(n); return r; }
  function u16(b, o) { return (b[o] << 8) | b[o + 1]; }
  function u32(b, o) { return ((b[o] << 24) >>> 0) + (b[o + 1] << 16) + (b[o + 2] << 8) + b[o + 3]; }
  function send(bytes) { if (ws && ws.readyState === 1) ws.send(bytes); }

  function sendFBReq(incremental) {
    var m = new Uint8Array(10);
    m[0] = 3; m[1] = incremental ? 1 : 0;
    m[6] = (fbW >> 8) & 255; m[7] = fbW & 255;
    m[8] = (fbH >> 8) & 255; m[9] = fbH & 255;
    send(m);
  }

  function drawRect(data) {
    var img = ctx.createImageData(rectW, rectH);
    var px = img.data, step = bpp / 8, v, r, g, b;
    for (var y = 0; y < rectH; y++) {
      for (var x = 0; x < rectW; x++) {
        var o = (y * rectW + x) * step;
        if (step === 4) v = bigEndian ? u32(data, o) : (data[o] | (data[o + 1] << 8) | (data[o + 2] << 16) | (data[o + 3] << 24)) >>> 0;
        else if (step === 2) v = bigEndian ? u16(data, o) : (data[o] | (data[o + 1] << 8));
        else v = data[o];
        r = (v >>> rshift) & rmax; g = (v >>> gshift) & gmax; b = (v >>> bshift) & bmax;
        if (rmax !== 255) r = Math.round(r * 255 / rmax);
        if (gmax !== 255) g = Math.round(g * 255 / gmax);
        if (bmax !== 255) b = Math.round(b * 255 / bmax);
        var di = (y * rectW + x) * 4;
        px[di] = r; px[di + 1] = g; px[di + 2] = b; px[di + 3] = 255;
      }
    }
    ctx.putImageData(img, rectX, rectY);
  }

  function fail(msg) {
    setStatus(statusText("error", "Connection failed") + (msg ? ": " + msg : ""), "err");
    try { if (ws) ws.close(); } catch (e) {}
  }

  function process() {
    for (;;) {
      if (state === "version") {
        if (buf.length < 12) return;
        take(12);
        send(new TextEncoder().encode("RFB 003.008\n"));
        state = "sectypes";
      } else if (state === "sectypes") {
        if (buf.length < 1) return;
        var n = buf[0];
        if (buf.length < 1 + n) return;
        take(1);
        secTypes = Array.prototype.slice.call(take(n));
        if (secTypes.indexOf(1) < 0) return fail("server requires authentication (" + secTypes.join(",") + ")");
        send(new Uint8Array([1]));
        state = "secresult";
      } else if (state === "secresult") {
        if (buf.length < 4) return;
        var res = u32(take(4), 0);
        if (res !== 0) return fail("security handshake refused");
        send(new Uint8Array([1]));
        state = "init";
      } else if (state === "init") {
        if (buf.length < 24) return;
        var nameLen = u32(buf, 20);
        if (buf.length < 24 + nameLen) return;
        var head = take(24);
        fbW = u16(head, 0); fbH = u16(head, 2);
        bpp = head[4];
        bigEndian = head[6];
        rmax = u16(head, 8); gmax = u16(head, 10); bmax = u16(head, 12);
        rshift = head[14]; gshift = head[15]; bshift = head[16];
        take(nameLen);
        canvas.width = fbW; canvas.height = fbH;
        var enc = new Uint8Array(8); // SetEncodings: raw only
        enc[0] = 2; enc[2] = 0; enc[3] = 1;
        send(enc);
        state = "msg";
        setStatus(statusText("ready", "Connected. Click the screen to send input."), "ok");
        sendFBReq(false);
      } else if (state === "msg") {
        if (buf.length < 1) return;
        var type = buf[0];
        if (type === 0) {
          if (buf.length < 4) return;
          var hdr = take(4);
          rectsLeft = u16(hdr, 2);
          if (rectsLeft === 0) { sendFBReq(true); continue; }
          state = "rect";
        } else if (type === 2) {
          take(1);
        } else if (type === 1) {
          if (buf.length < 6) return;
          var cm = take(6);
          var count = u16(cm, 4);
          state = "colour:" + (count * 6);
        } else if (type === 3) {
          if (buf.length < 8) return;
          var sc = take(8);
          var len = u32(sc, 4);
          state = "cut:" + len;
        } else {
          return fail("unsupported server message " + type);
        }
      } else if (state.indexOf("colour:") === 0) {
        var cneed = parseInt(state.slice(7), 10);
        if (buf.length < cneed) return;
        take(cneed); state = "msg";
      } else if (state.indexOf("cut:") === 0) {
        var sneed = parseInt(state.slice(4), 10);
        if (buf.length < sneed) return;
        take(sneed); state = "msg";
      } else if (state === "rect") {
        if (buf.length < 12) return;
        var rh = take(12);
        rectX = u16(rh, 0); rectY = u16(rh, 2); rectW = u16(rh, 4); rectH = u16(rh, 6);
        var encType = u32(rh, 8);
        if (encType === 0) {
          state = "raw:" + (rectW * rectH * Math.max(1, bpp / 8));
        } else if (encType === 1) {
          state = "skip:4";
        } else {
          return fail("unsupported encoding " + encType);
        }
      } else if (state.indexOf("raw:") === 0) {
        var rawNeed = parseInt(state.slice(4), 10);
        if (buf.length < rawNeed) return;
        drawRect(take(rawNeed));
        rectsLeft -= 1;
        if (rectsLeft <= 0) { state = "msg"; sendFBReq(true); } else { state = "rect"; }
      } else if (state.indexOf("skip:") === 0) {
        var skipNeed = parseInt(state.slice(5), 10);
        if (buf.length < skipNeed) return;
        take(skipNeed);
        rectsLeft -= 1;
        if (rectsLeft <= 0) { state = "msg"; sendFBReq(true); } else { state = "rect"; }
      } else {
        return;
      }
    }
  }

  function pointerSend(mask, ev) {
    var r = canvas.getBoundingClientRect();
    if (!r.width || !r.height) return;
    var x = Math.max(0, Math.min(fbW - 1, Math.floor((ev.clientX - r.left) * fbW / r.width)));
    var y = Math.max(0, Math.min(fbH - 1, Math.floor((ev.clientY - r.top) * fbH / r.height)));
    lastX = x; lastY = y;
    var m = new Uint8Array(6);
    m[0] = 5; m[1] = mask & 255; m[2] = (x >> 8) & 255; m[3] = x & 255; m[4] = (y >> 8) & 255; m[5] = y & 255;
    send(m);
  }
  function buttonBit(ev) { return ev.button === 0 ? 1 : ev.button === 1 ? 2 : ev.button === 2 ? 4 : 0; }

  canvas.addEventListener("contextmenu", function (e) { e.preventDefault(); });
  canvas.addEventListener("pointerdown", function (ev) {
    ev.preventDefault(); canvas.focus();
    var b = buttonBit(ev); if (!b) return;
    buttons |= b;
    try { canvas.setPointerCapture(ev.pointerId); } catch (e) {}
    pointerSend(buttons, ev);
  });
  canvas.addEventListener("pointermove", function (ev) { pointerSend(buttons, ev); });
  canvas.addEventListener("pointerup", function (ev) {
    var b = buttonBit(ev); buttons &= ~b;
    pointerSend(buttons, ev);
  });
  canvas.addEventListener("pointercancel", function () { buttons = 0; });
  canvas.addEventListener("wheel", function (ev) {
    ev.preventDefault();
    var bit = ev.deltaY < 0 ? 8 : 16;
    pointerSend(bit, ev);
    pointerSend(0, ev);
  }, { passive: false });

  function keysymFor(e) {
    var k = e.key;
    if (k.length === 1) {
      var c = k.charCodeAt(0);
      if (c >= 0x20 && c <= 0x7e) return c;
      if (c >= 0xa0 && c <= 0xff) return c;
      return 0x01000000 + k.codePointAt(0);
    }
    var map = {
      Enter: 0xff0d, Backspace: 0xff08, Tab: 0xff09, Escape: 0xff1b, " ": 0x20,
      ArrowLeft: 0xff51, ArrowUp: 0xff52, ArrowRight: 0xff53, ArrowDown: 0xff54,
      Home: 0xff50, End: 0xff57, PageUp: 0xff55, PageDown: 0xff56, Insert: 0xff63, Delete: 0xffff,
      Shift: 0xffe1, Control: 0xffe3, Alt: 0xffe9, Meta: 0xffeb, CapsLock: 0xffe5
    };
    if (map[k]) return map[k];
    if (k.indexOf("F") === 0 && k.length >= 2 && k.length <= 3) {
      var n = parseInt(k.slice(1), 10);
      if (n >= 1 && n <= 12) return 0xffbe + n - 1;
    }
    return 0;
  }
  canvas.addEventListener("keydown", function (ev) {
    var ks = keysymFor(ev); if (!ks) return;
    ev.preventDefault();
    var m = new Uint8Array(8);
    m[0] = 4; m[1] = 1; m[4] = (ks >>> 24) & 255; m[5] = (ks >>> 16) & 255; m[6] = (ks >>> 8) & 255; m[7] = ks & 255;
    send(m);
  });
  canvas.addEventListener("keyup", function (ev) {
    var ks = keysymFor(ev); if (!ks) return;
    ev.preventDefault();
    var m = new Uint8Array(8);
    m[0] = 4; m[1] = 0; m[4] = (ks >>> 24) & 255; m[5] = (ks >>> 16) & 255; m[6] = (ks >>> 8) & 255; m[7] = ks & 255;
    send(m);
  });

  function connect() {
    if (ws) { try { ws.onclose = null; ws.close(); } catch (e) {} }
    buf = new Uint8Array(0); state = "version"; rectsLeft = 0; buttons = 0;
    setStatus(statusText("connecting", "Starting the virtual desktop…"), "");
    var proto = location.protocol === "https:" ? "wss:" : "ws:";
    ws = new WebSocket(proto + "//" + location.host + "/ws/vdesk");
    ws.binaryType = "arraybuffer";
    ws.onopen = function () {
      ws.send(JSON.stringify({ type: "open", csrf_token: csrf }));
    };
    ws.onmessage = function (ev) {
      if (typeof ev.data === "string") {
        try {
          var m = JSON.parse(ev.data);
          if (m.type === "ready") { setStatus(statusText("connecting", "Starting the virtual desktop…"), ""); }
          else if (m.type === "error") { fail(m.message || "error"); }
        } catch (e) {}
        return;
      }
      append(new Uint8Array(ev.data));
      try { process(); } catch (err) { fail(String(err)); }
    };
    ws.onclose = function () {
      if (statusEl && statusEl.className.indexOf("bg-red") < 0) setStatus(statusText("closed", "Connection closed"), "");
    };
    ws.onerror = function () { fail(""); };
  }
  if (recon) recon.addEventListener("click", connect);
  connect();
})();
