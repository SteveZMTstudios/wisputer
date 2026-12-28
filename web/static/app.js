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
    if (el && el.id === "proc-sort" && el.form) {
      if (el.form.requestSubmit) el.form.requestSubmit(); else el.form.submit();
    }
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
      if (ev.target.getAttribute("data-locked") === "true") return;
      var r = document.getElementById("modal-root");
      if (r) r.innerHTML = "";
    }
  });

  // Activity / notification center: server-side long operations plus local
  // in-browser operations (recording, pending HTMX actions).
  var localActivityKey = "wisputer.localActivities.v1";
  function readLocalActivities() {
    try {
      var raw = JSON.parse(window.localStorage.getItem(localActivityKey) || "{}");
      var now = Date.now();
      var out = {};
      Object.keys(raw).forEach(function (k) {
        if (raw[k] && (!raw[k].expires || raw[k].expires > now)) out[k] = raw[k];
      });
      return out;
    } catch (e) { return {}; }
  }
  function saveLocalActivities(map) {
    try { window.localStorage.setItem(localActivityKey, JSON.stringify(map)); } catch (e) {}
  }
  function addLocalActivity(id, label, href, ttlMs) {
    var map = readLocalActivities();
    map[id] = { id: id, label: label, href: href || "", expires: ttlMs ? Date.now() + ttlMs : 0 };
    saveLocalActivities(map);
    refreshActivities();
  }
  function removeLocalActivity(id) {
    var map = readLocalActivities();
    if (map[id]) {
      delete map[id];
      saveLocalActivities(map);
      refreshActivities();
    }
  }
  var currentActivities = [];
  function renderActivities(items) {
    currentActivities = items;
    var fab = document.getElementById("activity-fab");
    var count = document.getElementById("activity-count");
    var list = document.getElementById("activity-list");
    if (!fab || !count || !list) return;
    fab.hidden = items.length === 0;
    count.textContent = String(items.length);
    list.innerHTML = "";
    if (!items.length) {
      var empty = document.createElement("div");
      empty.className = "small text-secondary p-3";
      empty.textContent = "No running operations.";
      list.appendChild(empty);
      return;
    }
    items.forEach(function (it) {
      var row = it.href ? document.createElement("a") : document.createElement("div");
      row.className = "activity-item";
      if (it.href) row.href = it.href;
      var dot = document.createElement("span");
      dot.className = "badge bg-blue-lt me-2";
      dot.textContent = it.kind || "op";
      var label = document.createElement("span");
      label.textContent = it.label || it.id;
      row.appendChild(dot);
      row.appendChild(label);
      list.appendChild(row);
    });
  }
  function refreshActivities() {
    if (window.self !== window.top) return;
    var local = readLocalActivities();
    var localItems = Object.keys(local).map(function (k) { return local[k]; });
    fetch("/api/activity", { credentials: "same-origin" }).then(function (r) { return r.ok ? r.json() : null; }).then(function (res) {
      var serverItems = (res && res.data && res.data.items) || [];
      renderActivities(serverItems.concat(localItems));
    }).catch(function () {
      renderActivities(localItems);
    });
  }
  window.wisputer = {
    csrf: csrf, initTerminal: initTerminalIfNeeded,
    addActivity: addLocalActivity, removeActivity: removeLocalActivity
  };
  document.addEventListener("DOMContentLoaded", function () {
    if (window.self !== window.top) return;
    var fab = document.getElementById("activity-fab");
    var panel = document.getElementById("activity-panel");
    var closeBtn = document.getElementById("activity-close");
    if (fab && panel) fab.addEventListener("click", function () { panel.hidden = !panel.hidden; });
    if (closeBtn && panel) closeBtn.addEventListener("click", function () { panel.hidden = true; });
    refreshActivities();
    setInterval(refreshActivities, 3000);
  });
  document.body.addEventListener("htmx:beforeRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    var verb = (ev.detail && ev.detail.requestConfig && ev.detail.requestConfig.verb) || "";
    if (el && verb && verb.toLowerCase() !== "get") {
      var id = "htmx-" + (el.getAttribute("data-activity-id") || Math.random().toString(36).slice(2));
      el.setAttribute("data-activity-id", id.slice(5));
      var title = el.getAttribute("data-activity-label") || document.title || "Operation";
      addLocalActivity(id, title, "", 60000);
    }
  });
  function finishHtmxActivity(ev) {
    var el = ev.detail && ev.detail.elt;
    if (!el) return;
    var id = el.getAttribute("data-activity-id");
    if (id) removeLocalActivity("htmx-" + id);
  }
  document.body.addEventListener("htmx:afterRequest", finishHtmxActivity);
  document.body.addEventListener("htmx:requestError", finishHtmxActivity);

  // Logs: fetch only while the log viewer is at the bottom, and replace the
  // content without resetting the user's scroll position when they are not.
  function logAtBottom(pre) {
    return !pre || Math.ceil(pre.scrollTop + pre.clientHeight) >= pre.scrollHeight - 36;
  }
  function pinLogBottom() {
    var pre = document.getElementById("log-pre");
    if (pre) pre.scrollTop = pre.scrollHeight;
  }
  var logFetching = false;
  function pollLogs() {
    if (logFetching) return;
    var body = document.getElementById("log-body");
    if (!body) return;
    var pre = document.getElementById("log-pre");
    if (pre && !logAtBottom(pre)) return;
    logFetching = true;
    var oldTop = pre ? pre.scrollTop : 0;
    fetch(body.getAttribute("data-log-url"), { credentials: "same-origin", cache: "no-store" })
      .then(function (r) { return r.ok ? r.text() : null; })
      .then(function (html) {
        logFetching = false;
        if (!html) return;
        var curPre = document.getElementById("log-pre");
        var stayBottom = logAtBottom(curPre);
        if (curPre && !stayBottom) return;
        body.innerHTML = html;
        var nextPre = document.getElementById("log-pre");
        if (nextPre) nextPre.scrollTop = stayBottom ? nextPre.scrollHeight : oldTop;
      }).catch(function () { logFetching = false; });
  }
  var logTimer = null;
  function initLogsPage() {
    pinLogBottom();
    if (logTimer) { clearInterval(logTimer); logTimer = null; }
    if (document.getElementById("log-body")) logTimer = setInterval(pollLogs, 4000);
  }
  document.addEventListener("DOMContentLoaded", initLogsPage);

  // Preserve scroll position / stick to bottom for live APT package job logs.
  var pkgJobScroll = { pinBottom: true, scrollTop: 0 };
  document.body.addEventListener("htmx:beforeSwap", function (ev) {
    var target = ev.detail && ev.detail.target;
    if (!target || target.id !== "package-job-live") return;
    var pre = document.getElementById("package-job-log");
    if (pre) {
      pkgJobScroll.pinBottom = logAtBottom(pre);
      pkgJobScroll.scrollTop = pre.scrollTop;
    } else {
      pkgJobScroll.pinBottom = true;
    }
  });
  document.body.addEventListener("htmx:afterSwap", function (ev) {
    var pre = document.getElementById("package-job-log");
    if (!pre) return;
    var target = ev.detail && ev.detail.target;
    if (target && (target.id === "modal-root" || target.id === "package-job-live")) {
      requestAnimationFrame(function () {
        if (target.id === "modal-root" || pkgJobScroll.pinBottom) {
          pre.scrollTop = pre.scrollHeight;
        } else {
          pre.scrollTop = pkgJobScroll.scrollTop;
        }
      });
    }
  });

  // Page navigation feedback. The actual navigation is a normal document
  // load (so scripts, listeners and sockets are guaranteed to be torn down);
  // Chromium's cross-document View Transitions keep the old page visible while
  // the next document loads, and the progress bar covers other browsers.
  var navTimer = null;
  function startNav() {
    var bar = document.getElementById("page-progress");
    if (bar) { bar.classList.remove("done"); bar.classList.add("on"); }
    document.body.classList.add("nav-busy");
    navTimer = setTimeout(stopNav, 12000);
  }
  function stopNav() {
    var bar = document.getElementById("page-progress");
    if (bar) {
      bar.classList.remove("on");
      bar.classList.add("done");
      setTimeout(function () { bar.classList.remove("done"); }, 260);
    }
    document.body.classList.remove("nav-busy");
    clearTimeout(navTimer);
  }
  window.addEventListener("pageshow", stopNav);
  window.addEventListener("pagehide", function (ev) {
    if (ev && ev.persisted) return;
    try { window.dispatchEvent(new Event("wisputer:leave")); } catch (e) {}
  });
  window.addEventListener("beforeunload", function () {
    var bar = document.getElementById("page-progress");
    if (bar) bar.classList.add("on");
  });
  function isFragmentPoll(el) {
    var trigger = el && el.getAttribute && (el.getAttribute("hx-trigger") || "");
    return !!(el && el.closest && /(^|,)\s*(every|load)\b/.test(trigger));
  }
  document.addEventListener("click", function (ev) {
    var toggler = ev.target.closest && ev.target.closest(".navbar-toggler");
    if (toggler) {
      var target = document.querySelector(toggler.getAttribute("data-bs-target") || "#sidebar-menu");
      if (target) {
        var open = !target.classList.contains("show");
        target.classList.toggle("show", open);
        toggler.setAttribute("aria-expanded", open ? "true" : "false");
      }
      return;
    }
    var a = ev.target.closest && ev.target.closest("a[href]");
    if (!a || ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    if (window.self !== window.top) {
      if (a.getAttribute("href") === "/desktop") {
        ev.preventDefault();
        try { window.top.location.assign(a.href); } catch (e) {}
      }
      return;
    }
    if (a.target && a.target !== "_self") return;
    if (a.hasAttribute("download")) return;
    var raw = a.getAttribute("href") || "";
    if (raw.charAt(0) === "#" || raw.indexOf("javascript:") === 0) return;
    var u;
    try { u = new URL(a.href, location.href); } catch (e) { return; }
    if (u.origin !== location.origin) return;
    if (/\.(?:jpg|jpeg|png|webp|svg|pdf|deb|zip|gz|webm|ico)(?:$|\?)/i.test(u.pathname)) return;
    if (u.pathname.indexOf("/static/") === 0 || u.pathname.indexOf("/api/") === 0 || u.pathname.indexOf("/lang/") === 0) return;
    if (/\/download(?:\/|$)/.test(u.pathname) || /\/snapshot$/.test(u.pathname)) return;
    startNav();
  });
  document.addEventListener("submit", function (ev) {
    if (window.self !== window.top) return;
    if (ev.defaultPrevented) return;
    var f = ev.target;
    if (!f || !f.getAttribute) return;
    if (f.getAttribute("target") && f.getAttribute("target") !== "_self") return;
    startNav();
  });
  document.addEventListener("htmx:beforeRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    if (el && el.closest && (el.closest(".modal") || isFragmentPoll(el))) return;
    if (window.self !== window.top) return;
    startNav();
  });
  document.addEventListener("htmx:afterRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    if (isFragmentPoll(el)) return;
    if (el && el.closest && el.closest(".modal")) return;
    if (window.self !== window.top) return;
    stopNav();
  });
  document.addEventListener("htmx:historyRestore", stopNav);
  document.addEventListener("htmx:sendError", stopNav);
  document.addEventListener("htmx:timeout", stopNav);
  document.addEventListener("htmx:sendAbort", stopNav);

  // Sidebar expand/collapse (persisted per browser).
  function applySidebar() {
    var collapsed = false;
    try { collapsed = window.localStorage.getItem("wisputer.sidebar.collapsed") === "1"; } catch (e) {}
    document.body.classList.toggle("sidebar-collapsed", collapsed);
    var btn = document.getElementById("sidebar-toggle");
    if (btn) btn.setAttribute("aria-expanded", collapsed ? "false" : "true");
  }
  applySidebar();
  document.addEventListener("DOMContentLoaded", function () {
    applySidebar();
    var btn = document.getElementById("sidebar-toggle");
    if (btn) btn.addEventListener("click", function () {
      var collapsed = !document.body.classList.contains("sidebar-collapsed");
      document.body.classList.toggle("sidebar-collapsed", collapsed);
      try { window.localStorage.setItem("wisputer.sidebar.collapsed", collapsed ? "1" : "0"); } catch (e) {}
      btn.setAttribute("aria-expanded", collapsed ? "false" : "true");
    });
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
      if (st) st.textContent = ds("noxterm", "xterm.js not loaded");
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
            if (m.type === "exit") { s.gotExit = true; term.write("\r\n[" + ds("exit", "session ended, exit code") + " " + m.code + "]\r\n"); setStatus(ds("exit", "session ended")); setTimeout(function () { closeSession(s); }, 700); }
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
        if (ws.readyState !== WebSocket.OPEN) return;
        if (termModCtrl && data.length === 1) {
          var code = data.toUpperCase().charCodeAt(0);
          if (code >= 64 && code <= 95) data = String.fromCharCode(code - 64);
          setTermMod("ctrl", false);
        } else if (termModAlt && data.length >= 1) {
          data = "\x1b" + data;
          setTermMod("alt", false);
        }
        ws.send(JSON.stringify({ type: "input", data: data }));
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
        var tab = document.createElement("div");
        tab.className = "nav-link" + (active === s ? " active" : "");
        tab.setAttribute("role", "tab");
        tab.tabIndex = 0;
        var lbl = document.createElement("span");
        lbl.textContent = s.name + (s.closed ? " (" + ds("disconnected", "disconnected") + ")" : "");
        tab.addEventListener("click", function (e) { e.preventDefault(); select(s); });
        tab.addEventListener("keydown", function (e) {
          if (e.key === "Enter" || e.key === " ") { e.preventDefault(); select(s); }
        });
        var x = document.createElement("button");
        x.type = "button";
        x.className = "term-tab-close";
        x.setAttribute("aria-label", ds("close", "Close") + " " + s.name);
        x.textContent = "×";
        x.addEventListener("click", function (e) { e.preventDefault(); e.stopPropagation(); closeSession(s); });
        tab.appendChild(lbl);
        tab.appendChild(x);
        li.appendChild(tab);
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

    var termModCtrl = false;
    var termModAlt = false;
    function setTermMod(which, on) {
      if (which === "ctrl") {
        termModCtrl = on;
        var cb = document.getElementById("term-mod-ctrl");
        if (cb) cb.classList.toggle("active", on);
      } else if (which === "alt") {
        termModAlt = on;
        var ab = document.getElementById("term-mod-alt");
        if (ab) ab.classList.toggle("active", on);
      }
    }
    var touchBar = document.getElementById("term-touch-bar");
    if (touchBar) {
      touchBar.addEventListener("click", function (ev) {
        var modBtn = ev.target.closest("[data-term-mod]");
        if (modBtn) {
          var m = modBtn.getAttribute("data-term-mod");
          setTermMod(m, m === "ctrl" ? !termModCtrl : !termModAlt);
          if (active) active.term.focus();
          return;
        }
        var btn = ev.target.closest("[data-term-key]");
        if (!btn || !active || active.ws.readyState !== WebSocket.OPEN) return;
        var k = btn.getAttribute("data-term-key");
        var seqMap = { esc: "\x1b", tab: "\t", up: "\x1b[A", down: "\x1b[B", right: "\x1b[C", left: "\x1b[D", ctrlc: "\x03" };
        if (k === "paste") {
          if (navigator.clipboard && navigator.clipboard.readText) {
            navigator.clipboard.readText().then(function (txt) {
              if (txt && active && active.ws.readyState === WebSocket.OPEN) {
                active.ws.send(JSON.stringify({ type: "input", data: txt }));
                active.term.focus();
              }
            }).catch(function () {});
          }
          return;
        }
        if (seqMap[k]) {
          active.ws.send(JSON.stringify({ type: "input", data: seqMap[k] }));
          active.term.focus();
        }
      });
    }

    var newBtn = document.getElementById("term-new");
    if (newBtn) newBtn.addEventListener("click", function (e) { e.preventDefault(); newSession(); });
    var closeBtn = document.getElementById("term-close");
    if (closeBtn) closeBtn.addEventListener("click", function (e) { e.preventDefault(); if (active) closeSession(active); });

    function onTerminalResize() {
      if (active && active.fit) { try { active.fit.fit(); } catch (e) {} }
    }
    window.addEventListener("resize", onTerminalResize);
    // Watch the wrapper size (sidebar collapse, font load) and refit.
    if (window.ResizeObserver) {
      var ro = new ResizeObserver(function () { if (active && active.fit) { try { active.fit.fit(); } catch (e) {} } });
      ro.observe(wrapEl);
    }
    // Soft navigation away from this page: close every terminal socket and
    // release the page so returning can initialize a fresh terminal.
    var onLeaveTerminal = function () {
      sessions.slice().forEach(function (s) {
        try { s.ws.close(); } catch (e) {}
        try { s.term.dispose(); } catch (e) {}
      });
      sessions = [];
      active = null;
      window.removeEventListener("resize", onTerminalResize);
      if (ro) { try { ro.disconnect(); } catch (e) {} }
      termState = null;
    };
    window.addEventListener("wisputer:leave", onLeaveTerminal, { once: true });
    termState = { newSession: newSession, sessions: sessions, max: maxSessions };
    setStatus(ds("ready", "ready"));
    newSession();
  }

  // Global toast helper shared across all pages.
  window.wisputerToast = function (text, tone) {
    var el = document.getElementById("file-toast");
    if (!el) {
      el = document.createElement("div");
      el.id = "file-toast";
      el.className = "file-toast";
      el.setAttribute("role", "status");
      document.body.appendChild(el);
    }
    el.className = "file-toast show" + (tone ? " tone-" + tone : "");
    el.textContent = text;
    clearTimeout(el._timer);
    el._timer = setTimeout(function () { el.classList.remove("show"); }, 2400);
  };

  // Global theme management (light / dark / auto) synchronized with desktop iframes.
  function applyThemePref(pref) {
    if (pref !== "light" && pref !== "dark" && pref !== "auto") pref = "auto";
    try { localStorage.setItem("wisputer.theme", pref); } catch (e) {}
    var dark = pref === "dark" || (pref === "auto" && window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.setAttribute("data-bs-theme", dark ? "dark" : "light");
    document.documentElement.setAttribute("data-wisputer-theme-pref", pref);
    var sw = document.getElementById("theme-switcher");
    if (sw) {
      sw.querySelectorAll("[data-theme-set]").forEach(function (b) {
        var active = b.getAttribute("data-theme-set") === pref;
        b.classList.toggle("active", active);
        b.setAttribute("aria-pressed", active ? "true" : "false");
      });
    }
  }
  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("[data-theme-set]");
    if (!btn) return;
    applyThemePref(btn.getAttribute("data-theme-set"));
  });
  window.addEventListener("message", function (ev) {
    if (ev.origin !== window.location.origin || !ev.data || ev.data.type !== "wisputer-theme") return;
    if (ev.data.theme === "dark" || ev.data.theme === "light") {
      document.documentElement.setAttribute("data-bs-theme", ev.data.theme);
    }
  });
  if (window.matchMedia) {
    var mqlTheme = window.matchMedia("(prefers-color-scheme: dark)");
    var onSysTheme = function () {
      var pref = "auto";
      try { pref = localStorage.getItem("wisputer.theme") || "auto"; } catch (e) {}
      if (pref === "auto") applyThemePref("auto");
    };
    if (mqlTheme.addEventListener) mqlTheme.addEventListener("change", onSysTheme);
  }
  document.addEventListener("DOMContentLoaded", function () {
    var pref = "auto";
    try { pref = localStorage.getItem("wisputer.theme") || "auto"; } catch (e) {}
    applyThemePref(pref);
  });

  // Dashboard inline SVG sparkline ring buffer (30 samples = 60 s at 2 s poll).
  var cpuHistory = [];
  function renderSparkline() {
    var sample = document.getElementById("dash-sample");
    var svg = document.getElementById("spark-cpu");
    if (!sample || !svg) return;
    var val = parseFloat(sample.getAttribute("data-cpu") || "0");
    if (!isNaN(val)) {
      cpuHistory.push(Math.max(0, Math.min(100, val)));
      if (cpuHistory.length > 30) cpuHistory.shift();
    }
    if (cpuHistory.length < 2) return;
    var w = 120, h = 28, pad = 2;
    var pts = cpuHistory.map(function (v, i) {
      var x = (i / (cpuHistory.length - 1)) * w;
      var y = h - pad - (v / 100) * (h - pad * 2);
      return x.toFixed(1) + "," + y.toFixed(1);
    });
    var area = "0," + h + " " + pts.join(" ") + " " + w + "," + h;
    svg.innerHTML =
      '<polygon points="' + area + '" fill="currentColor" fill-opacity="0.14"/>' +
      '<polyline points="' + pts.join(" ") + '" fill="none" stroke="var(--tblr-primary, #206bc4)" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round"/>';
  }
  document.body.addEventListener("htmx:afterSwap", function (ev) {
    if (ev.target && ev.target.id === "dash-body") renderSparkline();
  });
  document.addEventListener("DOMContentLoaded", renderSparkline);

  window.wisputer = { csrf: csrf, initTerminal: initTerminalIfNeeded, initLogs: initLogsPage, pinLogs: pinLogBottom, addActivity: addLocalActivity, removeActivity: removeLocalActivity, refreshActivities: refreshActivities, toast: window.wisputerToast };

  document.addEventListener("DOMContentLoaded", initTerminalIfNeeded);
})();
