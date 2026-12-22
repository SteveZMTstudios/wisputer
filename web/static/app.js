/* wisputer browser glue: HTMX CSRF, modal dismissal, terminal page. No visual design. */
(function () {
  "use strict";

  function csrf() {
    var m = document.querySelector('meta[name="csrf-token"]');
    return m ? m.getAttribute("content") : "";
  }

  document.body.addEventListener("htmx:configRequest", function (ev) {
    var t = csrf();
    if (t) ev.detail.headers["X-CSRF-Token"] = t;
  });

  // Live region focus for dialogs rendered by HTMX into #modal-root.
  document.body.addEventListener("htmx:afterSwap", function (ev) {
    if (ev.target && ev.target.id === "modal-root") {
      var alertEl = ev.target.querySelector(".alert");
      if (alertEl && !ev.target.querySelector(".modal")) {
        var slot = document.getElementById("action-flash");
        if (slot) {
          slot.innerHTML = "";
          slot.appendChild(alertEl);
        }
        ev.target.innerHTML = "";
        return;
      }
      var input = ev.target.querySelector("input[autofocus], input[type=password]");
      if (input) input.focus();
    }
    initTerminalIfNeeded();
  });

  document.addEventListener("change", function (ev) {
    var el = ev.target;
    if (el && el.id === "proc-sort" && el.form) el.form.submit();
  });

  document.addEventListener("submit", function (ev) {
    var f = ev.target;
    if (f && f.getAttribute && f.getAttribute("data-confirm")) {
      if (!window.confirm(f.getAttribute("data-confirm"))) ev.preventDefault();
    }
  });

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("[data-close-modal]");
    if (btn) {
      var root = document.getElementById("modal-root");
      if (root) root.innerHTML = "";
      return;
    }
    if (ev.target && ev.target.classList && ev.target.classList.contains("modal-backdrop")) {
      var r = document.getElementById("modal-root");
      if (r) r.innerHTML = "";
    }
  });

  // Terminal page -----------------------------------------------------------------
  var termState = null;

  function initTerminalIfNeeded() {
    var el = document.getElementById("terminal-page");
    if (!el || termState) return;
    var maxSessions = parseInt(el.getAttribute("data-max") || "4", 10) || 4;
    function ds(name, fallback) {
      var v = el.getAttribute("data-s-" + name);
      return v === null ? fallback : v;
    }
    if (typeof window.Terminal === "undefined") {
      var st = document.getElementById("term-status");
      if (st) st.textContent = ds("noxterm", "xterm.js did not load");
      return;
    }
    var tabsEl = document.getElementById("term-tabs");
    var wrapEl = document.getElementById("term-container");
    var statusEl = document.getElementById("term-status");
    var sessions = [];
    var active = null;
    var seq = 0;

    function setStatus(text) { if (statusEl) statusEl.textContent = text; }

    function newSession() {
      if (sessions.length >= maxSessions) {
        setStatus(ds("limit", "terminal session limit reached") + " (" + maxSessions + ")");
        return;
      }
      var term = new window.Terminal({
        cursorBlink: true,
        fontSize: 14,
        fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
        scrollback: 3000,
        allowProposedApi: false
      });
      var fit = null;
      if (window.FitAddon && window.FitAddon.FitAddon) fit = new window.FitAddon.FitAddon();
      if (fit) term.loadAddon(fit);
      if (window.WebLinksAddon && window.WebLinksAddon.WebLinksAddon) {
        term.loadAddon(new window.WebLinksAddon.WebLinksAddon());
      }
      term.open(wrapEl);
      if (fit) { try { fit.fit(); } catch (e) {} }

      var proto = location.protocol === "https:" ? "wss:" : "ws:";
      var ws = new WebSocket(proto + "//" + location.host + "/ws/terminal");
      ws.binaryType = "arraybuffer";
      seq += 1;
      var s = { id: seq, name: ds("name", "Terminal") + " " + seq, term: term, fit: fit, ws: ws, ready: false, cols: term.cols, rows: term.rows };
      sessions.push(s);
      select(s);

      ws.onopen = function () {
        ws.send(JSON.stringify({ type: "open", csrf_token: csrf(), cols: term.cols, rows: term.rows }));
        s.ready = true;
      };
      ws.onmessage = function (ev) {
        if (typeof ev.data === "string") {
          try {
            var m = JSON.parse(ev.data);
            if (m.type === "exit") { s.gotExit = true; term.write("\r\n[" + ds("exit", "session ended, exit code") + " " + m.code + "]\r\n"); setStatus(ds("exit", "session ended")); }
          } catch (e) {}
          return;
        }
        term.write(new Uint8Array(ev.data));
      };
      ws.onclose = function () {
        if (s.ready && !s.gotExit) term.write("\r\n[" + ds("closed", "connection closed") + "]\r\n");
        s.closed = true;
        renderTabs();
      };
      ws.onerror = function () { setStatus(ds("error", "terminal connection error")); };

      term.onData(function (data) {
        if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "input", data: data }));
      });
      term.onResize(function (size) {
        s.cols = size.cols; s.rows = size.rows;
        if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "resize", cols: size.cols, rows: size.rows }));
      });
      term.attachCustomKeyEventHandler(function (ev) {
        if (ev.type === "keydown" && ev.ctrlKey && ev.shiftKey && ev.code === "KeyC") {
          var sel = term.getSelection();
          if (sel && navigator.clipboard) { navigator.clipboard.writeText(sel); ev.preventDefault(); return false; }
        }
        if (ev.type === "keydown" && ev.ctrlKey && ev.shiftKey && ev.code === "KeyV") {
          if (navigator.clipboard) {
            navigator.clipboard.readText().then(function (txt) {
              if (txt && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "input", data: txt }));
            });
            ev.preventDefault(); return false;
          }
        }
        return true;
      });
      renderTabs();
      term.focus();
    }

    function renderTabs() {
      if (!tabsEl) return;
      tabsEl.innerHTML = "";
      sessions.forEach(function (s) {
        var li = document.createElement("li");
        li.className = "nav-item";
        var a = document.createElement("a");
        a.href = "#";
        a.className = "nav-link" + (active === s ? " active" : "");
        a.textContent = s.name + (s.closed ? " (" + ds("disconnected", "disconnected") + ")" : "");
        a.addEventListener("click", function (e) { e.preventDefault(); select(s); });
        var x = document.createElement("button");
        x.type = "button";
        x.className = "btn btn-sm btn-ghost-secondary ms-1";
        x.setAttribute("aria-label", ds("close", "Close") + " " + s.name);
        x.textContent = "×";
        x.addEventListener("click", function (e) { e.preventDefault(); e.stopPropagation(); closeSession(s); });
        li.appendChild(a);
        li.appendChild(x);
        tabsEl.appendChild(li);
      });
    }

    function select(s) {
      active = s;
      sessions.forEach(function (x) {
        x.term.element.style.display = x === s ? "" : "none";
      });
      requestAnimationFrame(function () { resizeActive(); s.term.focus(); });
      renderTabs();
    }

    function closeSession(s) {
      try { s.ws.close(); } catch (e) {}
      try { s.term.dispose(); } catch (e) {}
      sessions = sessions.filter(function (x) { return x !== s; });
      if (active === s) active = sessions[sessions.length - 1] || null;
      if (active) select(active); else renderTabs();
    }

    function resizeActive() {
      if (!active) return;
      if (active.fit) { try { active.fit.fit(); } catch (e) {} }
      if (active.ws.readyState === WebSocket.OPEN) {
        active.ws.send(JSON.stringify({ type: "resize", cols: active.term.cols, rows: active.term.rows }));
      }
    }

    var newBtn = document.getElementById("term-new");
    if (newBtn) newBtn.addEventListener("click", function (e) { e.preventDefault(); newSession(); });
    var closeBtn = document.getElementById("term-close");
    if (closeBtn) closeBtn.addEventListener("click", function (e) { e.preventDefault(); if (active) closeSession(active); });

    window.addEventListener("resize", function () {
      if (active && active.fit) { try { active.fit.fit(); } catch (e) {} }
    });
    // Watch the wrapper size (sidebar collapse, font load) and refit.
    if (window.ResizeObserver) {
      var ro = new ResizeObserver(function () { if (active && active.fit) { try { active.fit.fit(); } catch (e) {} } });
      ro.observe(wrapEl);
    }
    termState = { newSession: newSession, sessions: sessions, max: maxSessions };
    setStatus(ds("ready", "ready"));
    newSession();
  }

  window.wisputer = { csrf: csrf, initTerminal: initTerminalIfNeeded };

  document.addEventListener("DOMContentLoaded", initTerminalIfNeeded);
})();
