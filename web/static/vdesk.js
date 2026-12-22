/* Virtual desktop viewer: noVNC RFB client over the authenticated wisputer WebSocket. */
(function () {
  "use strict";
  var root = document.getElementById("vdesk-root");
  if (!root) return;
  var host = document.getElementById("vdesk-host");
  var statusEl = document.getElementById("vdesk-status");
  var reconnect = document.getElementById("vdesk-reconnect");
  var fullscreenBtn = document.getElementById("vdesk-fullscreen");
  var csrf = root.getAttribute("data-csrf") || "";
  var rfb = null;
  var connecting = false;
  var connectTimer = null;

  function attr(key, fallback) {
    var v = root.getAttribute("data-s-" + key);
    return v === null ? fallback : v;
  }
  function setStatus(text, tone) {
    if (!statusEl) return;
    statusEl.textContent = text;
    statusEl.className = "badge " + (tone === "ok" ? "bg-green-lt" : tone === "err" ? "bg-red-lt" : "bg-secondary-lt");
  }

  async function connect() {
    if (connecting) return;
    connecting = true;
    setStatus(attr("connecting", "Starting…"), "");
    var prev = rfb;
    rfb = null;
    if (prev) { try { prev.disconnect(); } catch (e) {} }
    host.replaceChildren();
    try {
      var noVNC = window.WisputerNoVNC;
      var RFB = noVNC && noVNC.RFB;
      if (!RFB) throw new Error("noVNC client did not load");
      var proto = location.protocol === "https:" ? "wss:" : "ws:";
      var url = proto + "//" + location.host + "/ws/vdesk?csrf=" + encodeURIComponent(csrf);
      var conn = new RFB(host, url, { wsProtocols: ["binary"] });
      rfb = conn;
      if (connectTimer) clearTimeout(connectTimer);
      connectTimer = setTimeout(function () {
        if (rfb !== conn) return;
        connecting = false;
        setStatus(attr("error", "Connection failed"), "err");
        try { conn.disconnect(); } catch (e) {}
      }, 12000);
      conn.scaleViewport = true;
      conn.resizeSession = false;
      conn.background = "#111";
      conn.compressionLevel = 1;
      conn.qualityLevel = 7;
      // wayvnc does not send a cursor shape without a server-side overlay, so
      // render noVNC's local dot cursor; otherwise remote desktops appear to
      // have no pointer at all.
      conn.showDotCursor = true;
      conn.addEventListener("connect", function () {
        if (rfb !== conn) return;
        if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
        connecting = false;
        setStatus(attr("ready", "Connected"), "ok");
        try { conn.focus(); } catch (e) {}
      });
      conn.addEventListener("disconnect", function (ev) {
        if (rfb !== conn) return;
        if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
        connecting = false;
        if (!ev || !ev.detail || !ev.detail.clean) {
          setStatus(attr("error", "Connection failed"), "err");
        } else {
          setStatus(attr("closed", "Connection closed"), "");
        }
      });
      conn.addEventListener("credentialsrequired", function () {
        if (rfb !== conn) return;
        setStatus(attr("error", "Connection failed"), "err");
      });
    } catch (e) {
      if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
      connecting = false;
      setStatus(attr("error", "Connection failed") + (e && e.message ? ": " + e.message : ""), "err");
    }
  }

  if (reconnect) reconnect.addEventListener("click", function () { connect(); });
  if (fullscreenBtn) {
    fullscreenBtn.addEventListener("click", function () {
      var el = host;
      if (!document.fullscreenElement && el.requestFullscreen) {
        el.requestFullscreen().catch(function () {});
      } else if (document.exitFullscreen) {
        document.exitFullscreen().catch(function () {});
      }
    });
  }
  window.addEventListener("wisputer:leave", function () {
    if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
    if (rfb) { try { rfb.disconnect(); } catch (e) {} }
    rfb = null;
  }, { once: true });
  connect();
})();
