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
    try {
      if (rfb) { try { rfb.disconnect(); } catch (e) {} rfb = null; }
      host.replaceChildren();
      var noVNC = window.WisputerNoVNC;
      var RFB = noVNC && noVNC.RFB;
      if (!RFB) throw new Error("noVNC client did not load");
      var proto = location.protocol === "https:" ? "wss:" : "ws:";
      var url = proto + "//" + location.host + "/ws/vdesk?csrf=" + encodeURIComponent(csrf);
      rfb = new RFB(host, url, { wsProtocols: ["binary"] });
      rfb.scaleViewport = true;
      rfb.resizeSession = false;
      rfb.background = "#111";
      rfb.compressionLevel = 1;
      rfb.qualityLevel = 7;
      rfb.showDotCursor = false;
      rfb.addEventListener("connect", function () {
        connecting = false;
        setStatus(attr("ready", "Connected"), "ok");
        try { rfb.focus(); } catch (e) {}
      });
      rfb.addEventListener("disconnect", function (ev) {
        connecting = false;
        if (!ev || !ev.detail || !ev.detail.clean) {
          setStatus(attr("error", "Connection failed"), "err");
        } else {
          setStatus(attr("closed", "Connection closed"), "");
        }
      });
      rfb.addEventListener("credentialsrequired", function () {
        setStatus(attr("error", "Connection failed"), "err");
      });
    } catch (e) {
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
    if (rfb) { try { rfb.disconnect(); } catch (e) {} }
    rfb = null;
  }, { once: true });
  connect();
})();
