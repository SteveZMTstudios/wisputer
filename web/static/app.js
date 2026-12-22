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
      empty.textContent = "No operations are running.";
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
    return !pre || pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 12;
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
        // The user may have scrolled up while this request was in flight:
        // then leave the view untouched rather than pulling it around.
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

  // Page navigation: soft (fetch + DOM swap) for same-origin links and GET
  // forms so the current page stays visible with a top progress bar and a
  // dimmed/fading body instead of a blank browser spinner.
  var navBusy = false, navSeq = 0, navAbort = null, pendingNav = null;
  var CORE_SCRIPTS = /^\/(?:static\/)?(?:app\.js|vendor\/(?:htmx|xterm|tabler)\/)/;
  function isPageScript(src) { return !!src && !CORE_SCRIPTS.test(src); }
  function startNav() {
    var bar = document.getElementById("page-progress");
    if (bar) { bar.classList.remove("done"); bar.classList.add("on"); }
    document.body.classList.add("nav-busy");
  }
  function stopNav() {
    var bar = document.getElementById("page-progress");
    if (bar) {
      bar.classList.remove("on");
      bar.classList.add("done");
      setTimeout(function () { bar.classList.remove("done"); }, 260);
    }
    document.body.classList.remove("nav-busy");
    document.querySelectorAll(".page-body.nav-leaving").forEach(function (el) { el.classList.remove("nav-leaving"); });
  }
  window.addEventListener("pageshow", stopNav);
  window.addEventListener("beforeunload", function () {
    var bar = document.getElementById("page-progress");
    if (bar) bar.classList.add("on");
  });

  function syncStyles(doc) {
    var have = {};
    document.querySelectorAll('link[rel="stylesheet"][href]').forEach(function (l) { have[l.getAttribute("href")] = true; });
    doc.querySelectorAll('link[rel="stylesheet"][href]').forEach(function (l) {
      var href = l.getAttribute("href");
      if (!href || have[href]) return;
      var c = document.createElement("link");
      c.rel = "stylesheet"; c.href = href;
      document.head.appendChild(c);
      have[href] = true;
    });
  }
  function navHrefFor(pathname) {
    var best = "";
    document.querySelectorAll(".navbar-vertical .nav-link[href]").forEach(function (a) {
      var h = a.getAttribute("href");
      var match = h === "/" ? pathname === "/" : (pathname === h || pathname.indexOf(h + "/") === 0);
      if (match && h.length > best.length) best = h;
    });
    return best;
  }
  function syncSidebar(pathname) {
    var active = navHrefFor(pathname || location.pathname);
    document.querySelectorAll(".navbar-vertical .nav-link[href]").forEach(function (a) {
      a.classList.toggle("active", a.getAttribute("href") === active);
    });
  }
  function reexecutePageScripts(doc) {
    var wanted = [];
    doc.querySelectorAll("head script[src]").forEach(function (s) {
      var src = s.getAttribute("src");
      if (isPageScript(src) && wanted.indexOf(src) < 0) wanted.push(src);
    });
    // Remove the previous page's scripts so they run again against the new DOM.
    document.head.querySelectorAll("script[src]").forEach(function (s) {
      var src = s.getAttribute("src");
      if (isPageScript(src) && !/novnc\.bundle\.js/.test(src)) s.remove();
    });
    var chain = Promise.resolve();
    wanted.forEach(function (src) {
      if (/novnc\.bundle\.js/.test(src) && window.WisputerNoVNC) return;
      chain = chain.then(function () {
        return new Promise(function (resolve, reject) {
          var s = document.createElement("script");
          s.src = src; s.async = false; s.setAttribute("data-wp-page", "1");
          s.onload = function () { resolve(); };
          s.onerror = function () { reject(new Error("page script failed: " + src)); };
          document.head.appendChild(s);
        });
      });
    });
    // app.js owns the terminal/log initializers and is not reloaded on soft nav.
    if (window.wisputer) {
      if (window.wisputer.initTerminal) { try { window.wisputer.initTerminal(); } catch (e) {} }
      if (window.wisputer.initLogs) { try { window.wisputer.initLogs(); } catch (e) {} }
    }
    return chain;
  }
  function softNavigate(url, push, force) {
    if (navBusy) {
      if (!force) { pendingNav = { url: url, push: push }; return; }
      if (navAbort) { try { navAbort.abort(); } catch (e) {} }
    }
    var seq = ++navSeq;
    var ctrl = window.AbortController ? new AbortController() : null;
    navAbort = ctrl;
    navBusy = true;
    startNav();
    var finished = false;
    var watchdog = setTimeout(function () { if (ctrl) { try { ctrl.abort(); } catch (e) {} } }, 15000);
    function done(ok, target) {
      if (finished || seq !== navSeq) return;
      finished = true;
      clearTimeout(watchdog);
      navBusy = false;
      navAbort = null;
      stopNav();
      if (!ok) { location.assign(target || url); return; }
      if (pendingNav) {
        var p = pendingNav;
        pendingNav = null;
        softNavigate(p.url, p.push);
      }
    }
    (async function () {
      try {
        var opts = { credentials: "same-origin", cache: "no-store", headers: { "X-Requested-With": "wisputer-soft-nav" } };
        if (ctrl) opts.signal = ctrl.signal;
        var r = await fetch(url, opts);
        if (seq !== navSeq) return;
        if (r.redirected && new URL(r.url).pathname === "/login" && location.pathname !== "/login") {
          done(false, r.url);
          return;
        }
        var ct = r.headers.get("content-type") || "";
        if (!r.ok || ct.indexOf("text/html") < 0) throw new Error("not html");
        var html = await r.text();
        if (seq !== navSeq) return;
        var doc = new DOMParser().parseFromString(html, "text/html");
        var newBody = doc.querySelector(".page-body");
        if (!newBody) { done(false, r.url || url); return; }
        try { window.dispatchEvent(new Event("wisputer:leave")); } catch (e) {}
        var oldBody = document.querySelector(".page-body");
        if (oldBody && window.htmx) {
          oldBody.querySelectorAll("[hx-get],[hx-post],[hx-put],[hx-delete],[hx-trigger]").forEach(function (el) {
            try { htmx.trigger(el, "htmx:abort"); } catch (e) {}
          });
        }
        var modalRoot = document.getElementById("modal-root");
        if (modalRoot) modalRoot.innerHTML = "";
        syncStyles(doc);
        var imported = document.importNode(newBody, true);
        if (oldBody && oldBody.parentNode) oldBody.parentNode.replaceChild(imported, oldBody);
        else document.body.appendChild(imported);
        document.title = doc.title;
        var nt = doc.querySelector(".page-title"), pt = doc.querySelector(".page-pretitle");
        var ctEl = document.querySelector(".page-title"), cp = document.querySelector(".page-pretitle");
        if (nt && ctEl) ctEl.textContent = nt.textContent;
        if (pt && cp) cp.textContent = pt.textContent;
        var finalUrl = r.url || url;
        try {
          var u = new URL(finalUrl, location.href);
          syncSidebar(u.pathname);
          document.body.classList.toggle("zd-mode", u.pathname === "/desktop");
        } catch (e) {}
        if (window.htmx && window.htmx.process) { try { htmx.process(imported); } catch (e) {} }
        if (push !== false && new URL(finalUrl, location.href).href !== location.href) {
          history.pushState({ wisputer: 1 }, "", finalUrl);
        }
        window.scrollTo(0, 0);
        await reexecutePageScripts(doc);
        if (seq !== navSeq) return;
        done(true);
      } catch (e) {
        if (seq !== navSeq) return;
        if (e && e.name === "AbortError") { done(false, url); return; }
        done(false, url);
      }
    })();
  }
  window.addEventListener("popstate", function () {
    if (window.self !== window.top) return;
    softNavigate(location.href, false, true);
  });

  document.addEventListener("click", function (ev) {
    if (window.self !== window.top) {
      var topLink = ev.target.closest && ev.target.closest('a[href="/desktop"]');
      if (topLink && ev.button === 0 && !ev.metaKey && !ev.ctrlKey && !ev.shiftKey && !ev.altKey) {
        ev.preventDefault();
        try { window.top.location.assign(topLink.href); } catch (e) {}
      }
      return;
    }
    var a = ev.target.closest && ev.target.closest("a[href]");
    if (!a || ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    if (a.target && a.target !== "_self") return;
    if (a.hasAttribute("download") || a.hasAttribute("data-no-soft")) return;
    var rawHref = a.getAttribute("href") || "";
    if (rawHref.charAt(0) === "#" || rawHref.indexOf("javascript:") === 0) return;
    var u;
    try { u = new URL(a.href, location.href); } catch (e) { return; }
    if (u.origin !== location.origin) return;
    if (/\.(?:jpg|jpeg|png|webp|svg|pdf|deb|zip|gz|webm|ico)(?:$|\?)/i.test(u.pathname)) return;
    if (u.pathname.indexOf("/static/") === 0 || u.pathname.indexOf("/api/") === 0 || u.pathname.indexOf("/lang/") === 0) return;
    if (/\/download(?:\/|$)/.test(u.pathname) || /\/snapshot$/.test(u.pathname)) return;
    if (u.hash) return;
    ev.preventDefault();
    softNavigate(u.href);
  });
  document.addEventListener("submit", function (ev) {
    if (window.self !== window.top) return;
    if (ev.defaultPrevented) return;
    var f = ev.target;
    if (!f || !f.getAttribute) return;
    if (f.hasAttribute("data-no-soft") || f.hasAttribute("hx-post") || f.hasAttribute("hx-get")) return;
    var method = (f.getAttribute("method") || "get").toLowerCase();
    if (method !== "get") return;
    if (f.getAttribute("target") && f.getAttribute("target") !== "_self") return;
    ev.preventDefault();
    var u;
    try { u = new URL(f.getAttribute("action") || location.href, location.href); } catch (e) { return; }
    var fd = new FormData(f);
    fd.forEach(function (v, k) { if (typeof v === "string") u.searchParams.append(k, v); });
    softNavigate(u.href);
  });
  function isFragmentPoll(el) {
    var trigger = el && el.getAttribute && (el.getAttribute("hx-trigger") || "");
    return !!(el && el.closest && /(^|,)\s*(every|load)\b/.test(trigger));
  }
  document.addEventListener("htmx:beforeRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    if (el && el.closest && (el.closest(".modal") || isFragmentPoll(el))) return;
    if (window.self !== window.top) return;
    startNav();
  });
  document.addEventListener("htmx:afterRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    if (isFragmentPoll(el)) return;
    stopNav();
  });
  document.addEventListener("htmx:historyRestore", stopNav);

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
    // Soft navigation away from this page: close every terminal socket and
    // release the page so returning can initialize a fresh terminal.
    var onLeaveTerminal = function () {
      sessions.slice().forEach(function (s) {
        try { s.ws.close(); } catch (e) {}
        try { s.term.dispose(); } catch (e) {}
      });
      sessions = [];
      active = null;
      if (ro) { try { ro.disconnect(); } catch (e) {} }
      termState = null;
    };
    window.addEventListener("wisputer:leave", onLeaveTerminal, { once: true });
    termState = { newSession: newSession, sessions: sessions, max: maxSessions };
    setStatus(ds("ready", "ready"));
    newSession();
  }

  window.wisputer = { csrf: csrf, initTerminal: initTerminalIfNeeded, initLogs: initLogsPage, pinLogs: pinLogBottom, addActivity: addLocalActivity, removeActivity: removeLocalActivity, refreshActivities: refreshActivities };

  document.addEventListener("DOMContentLoaded", initTerminalIfNeeded);
})();
