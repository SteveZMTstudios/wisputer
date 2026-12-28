/* Remote webcam page: MJPEG over a signed-in same-origin request. */
(function () {
  "use strict";
  function L(zh, en) { return (document.documentElement.lang || "").toLowerCase().indexOf("zh") === 0 ? zh : en; }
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
  var sizeSel = document.getElementById("webcam-size");
  var fpsSel = document.getElementById("webcam-fps");
  var micToggle = document.getElementById("webcam-mic");
  var latencyEl = document.getElementById("webcam-latency");
  var streaming = false;
  var recorder = null;
  var recordTimer = null;
  var clockTimer = null;
  var audioCtx = null, audioDest = null, audioController = null, audioNode = null;
  var audioFifo = new Float32Array(0), audioReadPos = 0;
  var AUDIO_RATE = 16000;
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
  function selectedSize() { return (sizeSel && sizeSel.value) || "640x480"; }
  function selectedFps() { return (fpsSel && fpsSel.value) || "10"; }
  function updateLatency() {
    if (!latencyEl) return;
    var t0 = performance.now();
    fetch("/static/icons/device-desktop.svg?r=" + Date.now(), { cache: "no-store" })
      .then(function (r) { return r.arrayBuffer(); }).then(function () {
        var rtt = performance.now() - t0;
        var est = Math.round(rtt / 2 + (1000 / Number(selectedFps())) * 1.5);
        latencyEl.textContent = L("延迟：", "Latency: ") + est + " ms";
      }).catch(function () { latencyEl.textContent = L("延迟：不可用", "Latency: N/A"); });
  }
  function appendPcm(bytes) {
    // Decode little-endian s16 mono and append as float samples to the FIFO.
    var n = Math.floor(bytes.length / 2);
    if (!n) return;
    var view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    var merged = new Float32Array(audioFifo.length + n);
    merged.set(audioFifo, 0);
    for (var i = 0; i < n; i++) merged[audioFifo.length + i] = view.getInt16(i * 2, true) / 32768;
    if (merged.length > 32000) {
      var drop = merged.length - 32000;
      merged = merged.subarray(drop);
      audioReadPos = Math.max(0, audioReadPos - drop);
    }
    audioFifo = merged;
  }
  var audioStatusEl = document.getElementById("webcam-audio-status");
  function setAudioStatus(text, tone) {
    if (!audioStatusEl) return;
    if (!text) { audioStatusEl.hidden = true; return; }
    audioStatusEl.hidden = false;
    audioStatusEl.textContent = text;
    audioStatusEl.className = "badge " + (tone === "ok" ? "bg-green-lt" : tone === "err" ? "bg-red-lt" : "bg-orange-lt");
  }
  function stopAudio() {
    if (audioController) { try { audioController.abort(); } catch (e) {} audioController = null; }
    if (audioNode) { try { audioNode.disconnect(); } catch (e) {} audioNode = null; }
    if (audioDest) { try { audioDest.stream.getTracks().forEach(function (tr) { tr.stop(); }); } catch (e) {} audioDest = null; }
    if (audioCtx) { try { audioCtx.close(); } catch (e) {} audioCtx = null; }
    audioFifo = new Float32Array(0); audioReadPos = 0;
    setAudioStatus("", "");
  }
  function startAudio() {
    stopAudio();
    if (!micToggle || !micToggle.checked) return;
    if (!(window.AudioContext || window.webkitAudioContext) || !window.fetch) {
      setAudioStatus(L("麦克风不可用", "Mic unavailable"), "warn");
      return;
    }
    try {
      var Ctx = window.AudioContext || window.webkitAudioContext;
      audioCtx = new Ctx();
      if (audioCtx.state === "suspended") audioCtx.resume().catch(function () {});
      audioDest = audioCtx.createMediaStreamDestination();
      audioNode = audioCtx.createScriptProcessor(2048, 1, 1);
      audioNode.onaudioprocess = function (ev) {
        var out = ev.outputBuffer.getChannelData(0);
        var step = AUDIO_RATE / (audioCtx ? audioCtx.sampleRate : 48000);
        var maxIdx = audioFifo.length - 1;
        if (maxIdx <= 0) { out.fill(0); return; }
        var written = 0;
        for (var i = 0; i < out.length; i++) {
          var idx = audioReadPos + i * step;
          if (idx >= maxIdx) {
            out[i] = 0;
            continue;
          }
          var i0 = Math.floor(idx), frac = idx - i0;
          var a = audioFifo[i0], b = audioFifo[i0 + 1];
          out[i] = a + (b - a) * frac;
          written = i + 1;
        }
        audioReadPos += written * step;
        var consumed = Math.floor(audioReadPos);
        if (consumed > 0) {
          audioFifo = consumed >= audioFifo.length ? new Float32Array(0) : audioFifo.slice(consumed);
          audioReadPos = Math.max(0, audioReadPos - consumed);
        }
      };
      audioNode.connect(audioCtx.destination);
      audioNode.connect(audioDest);
      setAudioStatus(L("麦克风连接中", "Mic connecting"), "warn");
      audioController = new AbortController();
      fetch("/webcam/audio?t=" + Date.now(), { credentials: "same-origin", signal: audioController.signal, cache: "no-store" }).then(function (r) {
        if (!r.ok || !r.body) throw new Error("audio HTTP " + r.status);
        setAudioStatus(L("麦克风已开启", "Mic on"), "ok");
        var reader = r.body.getReader();
        function pump() {
          reader.read().then(function (res) {
            if (res.done) { setAudioStatus("", ""); return; }
            if (res.value && res.value.length) appendPcm(res.value);
            pump();
          }).catch(function () { setAudioStatus("", ""); });
        }
        pump();
      }).catch(function (err) {
        if (err && err.name === "AbortError") return;
        setAudioStatus(L("麦克风不可用", "Mic unavailable"), "err");
      });
    } catch (e) { stopAudio(); setAudioStatus(L("麦克风错误", "Mic error"), "err"); }
  }
  function start() {
    if (recorder && recorder.state !== "inactive") stopRecording();
    streaming = true;
    stopAudio();
    setStatus(t("connecting", "Opening\u2026"), "");
    updateLatency();
    img.src = "/webcam/stream?size=" + encodeURIComponent(selectedSize()) + "&fps=" + encodeURIComponent(selectedFps()) + "&t=" + Date.now();
    startAudio();
  }
  function stop() {
    streaming = false;
    img.removeAttribute("src");
    stopAudio();
    if (recorder && recorder.state !== "inactive") stopRecording();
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
  function startRecording() {
    if (!streaming || !canvas || !canvas.captureStream || !window.MediaRecorder) {
      setStatus(L("请在支持 MediaRecorder 的浏览器中开始直播后再录制。", "Start the live view in a browser with MediaRecorder support to record."), "err");
      return;
    }
    var stream = canvas.captureStream(Number(selectedFps()) || 10);
    if (audioDest) {
      try { audioDest.stream.getAudioTracks().forEach(function (tr) { stream.addTrack(tr); }); } catch (e) {}
    }
    var myChunks = [];
    try {
      recorder = new MediaRecorder(stream, { mimeType: MediaRecorder.isTypeSupported("video/webm;codecs=vp8") ? "video/webm;codecs=vp8" : "video/webm" });
    } catch (e) {
      try { recorder = new MediaRecorder(stream); } catch (e2) { setStatus(String(e2), "err"); return; }
    }
    recorder.ondataavailable = function (ev) { if (ev.data && ev.data.size) myChunks.push(ev.data); };
    recorder.onstop = function () {
      var blob = new Blob(myChunks, { type: "video/webm" });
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
    if (recordBtn) recordBtn.querySelector("span").textContent = L("停止录制", "Stop recording");
    setStatus(t("recording", "Recording\u2026"), "ok");
    if (window.wisputer && window.wisputer.addActivity) window.wisputer.addActivity("webcam-recording", L("摄像头录制", "Webcam recording"), "/webcam", 2 * 60 * 60 * 1000);
  }
  function stopRecording() {
    if (recordTimer) { clearInterval(recordTimer); recordTimer = null; }
    if (recorder && recorder.state !== "inactive") recorder.stop();
    recorder = null;
    if (recordBtn) recordBtn.querySelector("span").textContent = L("开始录制", "Start recording");
    if (streaming) setStatus(t("streaming", "Live"), "ok");
    if (window.wisputer && window.wisputer.removeActivity) window.wisputer.removeActivity("webcam-recording");
  }
  clockTimer = setInterval(updateClock, 250);
  updateClock();
  if (tsToggle) tsToggle.addEventListener("change", updateClock);
  if (recordBtn) recordBtn.addEventListener("click", function () {
    if (recorder && recorder.state !== "inactive") stopRecording(); else startRecording();
  });
  if (startBtn) startBtn.addEventListener("click", start);
  if (stopBtn) stopBtn.addEventListener("click", stop);
  if (micToggle) micToggle.addEventListener("change", function () {
    var wasRecording = !!(recorder && recorder.state !== "inactive");
    if (wasRecording) stopRecording();
    if (streaming) startAudio(); else stopAudio();
    if (wasRecording) startRecording();
  });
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
  function resumeAudioOnClick() {
    if (audioCtx && audioCtx.state === "suspended") audioCtx.resume().catch(function () {});
  }
  document.addEventListener("click", resumeAudioOnClick);
  window.addEventListener("pagehide", function (ev) {
    if (ev && ev.persisted) return;
    clearInterval(clockTimer);
    document.removeEventListener("click", resumeAudioOnClick);
    try { stopAudio(); img.removeAttribute("src"); } catch (e) {}
    if (recorder && recorder.state !== "inactive") {
      recorder.onstop = null;
      try { recorder.stop(); } catch (e) {}
      recorder = null;
    }
    if (window.wisputer && window.wisputer.removeActivity) window.wisputer.removeActivity("webcam-recording");
  });
  start();
})();
