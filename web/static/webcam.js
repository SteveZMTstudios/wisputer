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
  var clockEl = document.getElementById("webcam-clock");
  var tsToggle = document.getElementById("webcam-timestamp");
  var recordBtn = document.getElementById("webcam-record");
  var canvas = document.getElementById("webcam-canvas");
  var streaming = false;
  var recorder = null;
  var recordTimer = null;
  var chunks = [];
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
  function clockText() {
    var d = new Date();
    function p(n) { return n < 10 ? "0" + n : "" + n; }
    return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
  }
  function drawOverlay() {
    if (!canvas || !img.naturalWidth) return;
    canvas.width = img.naturalWidth;
    canvas.height = img.naturalHeight;
    var ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
    if (tsToggle && !tsToggle.checked) return;
    var text = clockText();
    ctx.font = "bold 20px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";
    ctx.textAlign = "right";
    ctx.textBaseline = "top";
    var pad = 10;
    var w = ctx.measureText(text).width + pad * 2;
    var h = 34;
    ctx.fillStyle = "rgba(0,0,0,0.55)";
    ctx.fillRect(canvas.width - w - 8, 8, w, h);
    ctx.fillStyle = "#fff";
    ctx.fillText(text, canvas.width - 8 - pad, 8 + 7);
  }
  function updateClock() {
    if (!clockEl) return;
    var show = !!(tsToggle && tsToggle.checked);
    clockEl.hidden = !show;
    clockEl.textContent = clockText();
  }
  setInterval(updateClock, 250);
  updateClock();
  if (tsToggle) tsToggle.addEventListener("change", updateClock);
  function startRecording() {
    if (!streaming || !canvas || !canvas.captureStream || !window.MediaRecorder) {
      setStatus("Recording requires a live stream and browser MediaRecorder support.", "err");
      return;
    }
    var stream = canvas.captureStream(10);
    chunks = [];
    try {
      recorder = new MediaRecorder(stream, { mimeType: MediaRecorder.isTypeSupported("video/webm;codecs=vp8") ? "video/webm;codecs=vp8" : "video/webm" });
    } catch (e) {
      try { recorder = new MediaRecorder(stream); } catch (e2) { setStatus(String(e2), "err"); return; }
    }
    recorder.ondataavailable = function (ev) { if (ev.data && ev.data.size) chunks.push(ev.data); };
    recorder.onstop = function () {
      var blob = new Blob(chunks, { type: "video/webm" });
      var a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = "webcam-" + clockText().replace(/[-: ]/g, "") + ".webm";
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(function () { URL.revokeObjectURL(a.href); }, 2000);
    };
    drawOverlay();
    recorder.start(1000);
    recordTimer = setInterval(drawOverlay, 100);
    if (recordBtn) recordBtn.querySelector("span").textContent = "Stop recording";
    setStatus(t("recording", "Recording…"), "ok");
    if (window.wisputer && window.wisputer.addActivity) window.wisputer.addActivity("webcam-recording", "Webcam recording", "/webcam", 0);
  }
  function stopRecording() {
    if (recordTimer) { clearInterval(recordTimer); recordTimer = null; }
    if (recorder && recorder.state !== "inactive") recorder.stop();
    recorder = null;
    if (recordBtn) recordBtn.querySelector("span").textContent = "Start recording";
    if (streaming) setStatus(t("streaming", "Live"), "ok");
    if (window.wisputer && window.wisputer.removeActivity) window.wisputer.removeActivity("webcam-recording");
  }
  if (recordBtn) recordBtn.addEventListener("click", function () {
    if (recorder && recorder.state !== "inactive") stopRecording(); else startRecording();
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
