/* Remote webcam page: MJPEG over a signed-in same-origin request. */
(function () {
  "use strict";
  var root = document.getElementById("webcam-root");
  if (!root) return;
  var img = document.getElementById("webcam-img");
  var statusEl = document.getElementById("webcam-status");
  var startBtn = document.getElementById("webcam-start");
  var stopBtn = document.getElementById("webcam-stop");
  var snapshotLink = document.getElementById("webcam-snapshot");
  var fsBtn = document.getElementById("webcam-fullscreen");
  var streaming = false;
  if (!img || root.getAttribute("data-available") !== "true") return;
  function t(name, fallback) {
    var v = root.getAttribute("data-s-" + name);
    return v === null ? fallback : v;
  }
  function setStatus(text, tone) {
    if (!statusEl) return;
    statusEl.textContent = text;
    statusEl.className = "badge " + (tone === "ok" ? "bg-green-lt" : tone === "err" ? "bg-red-lt" : "bg-secondary-lt");
  }
  function start() {
    streaming = true;
    setStatus(t("connecting", "Opening…"), "");
    img.src = "/webcam/stream?t=" + Date.now();
  }
  function stop() {
    streaming = false;
    img.removeAttribute("src");
    setStatus(t("idle", "Stopped"), "");
  }
  img.addEventListener("load", function () {
    if (img.naturalWidth > 0) setStatus(t("streaming", "Live"), "ok");
  });
  img.addEventListener("error", function () {
    if (img.getAttribute("src")) {
      streaming = false;
      setStatus(t("error", "Camera unavailable"), "err");
    }
  });
  if (startBtn) startBtn.addEventListener("click", start);
  if (stopBtn) stopBtn.addEventListener("click", stop);
  if (snapshotLink) snapshotLink.addEventListener("click", function (ev) {
    if (!streaming) return;
    ev.preventDefault();
    setStatus(t("snapshot-first", "Stop the live view before taking a snapshot."), "");
  });
  if (fsBtn) fsBtn.addEventListener("click", function () {
    var stage = img.closest(".webcam-stage") || img;
    if (!document.fullscreenElement && stage.requestFullscreen) stage.requestFullscreen().catch(function () {});
    else if (document.exitFullscreen) document.exitFullscreen().catch(function () {});
  });
  start();
})();
