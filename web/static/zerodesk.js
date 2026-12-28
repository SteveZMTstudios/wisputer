/* Desktop shell adapted from ZeroDesk CP0 (Desktop/Window, Dock, TopBar,
   Launchpad; MIT). It manages draggable/resizable traffic-light windows over
   the existing wisputer admin pages and does not copy ZeroDesk control code. */
(function () {
  "use strict";
  var root = document.getElementById("zd");
  if (!root) return;
  document.body.classList.add("zd-mode");
  var zdAbort = window.AbortController ? new AbortController() : null;
  var zdListenOpts = zdAbort ? { signal: zdAbort.signal } : undefined;
  var t = function (name, fallback) {
    var v = root.getAttribute("data-t-" + name);
    return v === null ? fallback : v;
  };
  var area = document.getElementById("zd-windows");
  var dock = document.getElementById("zd-dock");
  var launchpad = document.getElementById("zd-launchpad");
  var lpSearch = document.getElementById("zd-lp-search");
  var lpGrid = document.getElementById("zd-lp-grid");
  var lpCats = document.getElementById("zd-lp-cats");
  var activeCat = "all";
  var lpCloseTimer = null;
  var launchpadReturnFocus = null;
  var APP_CATS = {
    dashboard: "system", apps: "system", services: "system", settings: "system",
    files: "utilities", terminal: "utilities", store: "utilities", packages: "utilities",
    processes: "utilities", logs: "utilities", vdesk: "utilities", webcam: "media"
  };
  var lpEmpty = document.getElementById("zd-lp-empty");
  var clockEl = document.getElementById("zd-clock");
  var MENUBAR = 28;
  var DOCK = 80;
  var MIN_W = 360;
  var MIN_H = 240;
  var zTop = 10;
  var cascade = 0;
  var windows = {};
  var dockItems = Array.prototype.slice.call(dock.querySelectorAll(".zd-dock-item[data-url]"));

  // macOS 26 / ZeroDesk liquid-glass app icon tile (full-bleed art clipped to
  // the fitted continuous-corner shapes, with a specular rim and soft shadow).
  var iconSeq = 0;
  function iconSvg(art) {
    var mode = root.classList.contains("zd-dark") ? "dark" : "light";
    var tilePath = document.querySelector("#zd-icon-tile path");
    if (!tilePath) return "";
    var id = "zdic" + (++iconSeq);
    return '<svg class="zd-app-icon" viewBox="0 0 100 100" width="100%" height="100%" role="img" aria-hidden="true">' +
      '<defs><clipPath id="' + id + '"><path d="' + tilePath.getAttribute("d") + '"/></clipPath></defs>' +
      '<image href="/static/zd-icons/' + art + '-' + mode + '.webp" x="9.88" y="9.88" width="80.24" height="80.24" preserveAspectRatio="xMidYMid slice" clip-path="url(#' + id + ')"/>' +
      '<use href="#zd-icon-rim-path" fill="none" stroke="url(#zd-icon-rim)" stroke-width="1.1"/>' +
      '</svg>';
  }
  function paintIcons() {
    dock.querySelectorAll(".zd-dock-item[data-icon]").forEach(function (it) {
      var slot = it.querySelector(".zd-dock-icon");
      if (slot) slot.innerHTML = iconSvg(it.getAttribute("data-icon"));
    });
  }

  // Synchronize ZeroDesk appearance with global wisputer theme preference and open window iframes.
  var darkQuery = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  function getThemePref() {
    try { return localStorage.getItem("wisputer.theme") || "auto"; } catch (e) { return "auto"; }
  }
  function isDarkNow() {
    var pref = getThemePref();
    if (pref === "dark") return true;
    if (pref === "light") return false;
    return !!(darkQuery && darkQuery.matches);
  }
  function broadcastThemeToWindows(dark) {
    var theme = dark ? "dark" : "light";
    document.querySelectorAll(".zd-window iframe").forEach(function (fr) {
      try { fr.contentWindow.postMessage({ type: "wisputer-theme", theme: theme }, window.location.origin); } catch (e) {}
    });
  }
  function applyScheme() {
    var dark = isDarkNow();
    root.classList.toggle("zd-dark", dark);
    document.documentElement.setAttribute("data-bs-theme", dark ? "dark" : "light");
    paintIcons();
    broadcastThemeToWindows(dark);
    if (typeof apps !== "undefined" && apps && apps.length) {
      apps.forEach(function (a) {
        var slot = dock.querySelector('.zd-dock-item[data-app="' + a.id + '"] .zd-dock-icon');
        if (slot) a.icon = slot.innerHTML;
      });
      if (lpGrid) renderLaunchpad();
    }
  }
  var themeToggleBtn = document.getElementById("zd-theme-toggle");
  if (themeToggleBtn) {
    themeToggleBtn.addEventListener("click", function () {
      var next = isDarkNow() ? "light" : "dark";
      try { localStorage.setItem("wisputer.theme", next); } catch (e) {}
      applyScheme();
    });
  }
  applyScheme();
  if (darkQuery && darkQuery.addEventListener) darkQuery.addEventListener("change", function () {
    if (getThemePref() === "auto") applyScheme();
  });

  // Clock and status items.
  function pad(n) { return n < 10 ? "0" + n : "" + n; }
  function tickClock() {
    var d = new Date();
    var lang = root.getAttribute("data-lang") || "en";
    var weekday, date;
    if (lang === "zh") {
      weekday = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"][d.getDay()];
      date = (d.getMonth() + 1) + "月" + d.getDate() + "日 " + weekday;
    } else {
      date = d.toLocaleDateString(lang === "ja" ? "ja-JP" : "en-US", { weekday: "short", month: "short", day: "numeric" });
    }
    if (!clockEl) return;
    clockEl.textContent = "";
    var ds = document.createElement("span"); ds.className = "zd-clock-date"; ds.textContent = date;
    clockEl.appendChild(ds);
    clockEl.appendChild(document.createTextNode(pad(d.getHours()) + ":" + pad(d.getMinutes())));
  }
  var clockTimer = null;
  tickClock();
  clockTimer = setInterval(tickClock, 1000);

  fetch("/api/system", { credentials: "same-origin" }).then(function (r) { return r.json(); }).then(function (res) {
    var d = res && res.data; if (!d || !d.overview) return;
    var ov = d.overview;
    var ip = "";
    if (ov.network && ov.network.ifaces) {
      for (var i = 0; i < ov.network.ifaces.length; i++) {
        var n = ov.network.ifaces[i];
        if (n.name === "lo") continue;
        if (n.addrs && n.addrs.length) {
          for (var j = 0; j < n.addrs.length; j++) {
            if (n.addrs[j].indexOf(":") < 0 && n.addrs[j].indexOf("127.") !== 0) { ip = n.addrs[j]; break; }
          }
        }
        if (ip) break;
      }
    }
    if (ip) document.getElementById("zd-ip").textContent = ip;
    var b = ov.batteries && ov.batteries[0];
    if (b && b.capacity) {
      var pct = Math.max(0, Math.min(100, b.capacity));
      document.getElementById("zd-battery").hidden = false;
      document.getElementById("zd-batt-pct").textContent = pct + "%";
      document.getElementById("zd-batt-fill").setAttribute("width", String(Math.max(1.5, 19.5 * pct / 100)));
    }
  }).catch(function () {});

  // Menus.
  var menuPop = document.getElementById("zd-menu-main");
  function closeMenus() {
    if (menuPop) menuPop.classList.remove("open");
    root.querySelectorAll(".zd-menu-button.open").forEach(function (b) { b.classList.remove("open"); });
  }
  root.querySelectorAll("[data-menu]").forEach(function (btn) {
    btn.addEventListener("click", function (ev) {
      ev.stopPropagation();
      var open = menuPop.classList.contains("open");
      closeMenus();
      if (!open) { menuPop.classList.add("open"); btn.classList.add("open"); }
    });
  });
  function onDocumentClick(ev) {
    if (ev.target.closest("#zd-menu-main")) return;
    closeMenus();
  }
  document.addEventListener("click", onDocumentClick, zdListenOpts);

  // Dock item metadata for Launchpad.
  var apps = dockItems.map(function (el) {
    return {
      id: el.getAttribute("data-app"),
      title: el.getAttribute("data-title") || el.getAttribute("data-app"),
      url: el.getAttribute("data-url"),
      icon: (el.querySelector(".zd-dock-icon") || {}).innerHTML || ""
    };
  }).filter(function (a) { return a.id && a.url; });
  var appById = {};
  apps.forEach(function (a) { appById[a.id] = a; });

  function dockFor(id) { return dock.querySelector('.zd-dock-item[data-app="' + id + '"]'); }
  function syncDock() {
    apps.forEach(function (a) {
      var el = dockFor(a.id);
      var w = windows[a.id];
      if (!el) return;
      el.classList.toggle("is-open", !!w);
      el.classList.toggle("is-min", !!(w && w.minimized));
    });
  }

  function focusWindow(id) {
    var w = windows[id]; if (!w) return null;
    Object.keys(windows).forEach(function (k) { windows[k].el.classList.toggle("active", k === id); });
    zTop += 1;
    w.el.style.zIndex = String(zTop);
    syncDock();
    return w;
  }

  function trafficButton(cls, label, svg) {
    var b = document.createElement("button");
    b.type = "button"; b.className = cls; b.setAttribute("aria-label", label); b.title = label;
    b.innerHTML = svg;
    return b;
  }

  function makeWindow(app) {
    var aw = Math.max(320, area.clientWidth || window.innerWidth);
    var ah = Math.max(240, area.clientHeight || window.innerHeight - MENUBAR);
    var w = Math.max(MIN_W, Math.min(940, Math.round(aw * 0.86)));
    var h = Math.max(MIN_H, Math.min(650, Math.round((ah - DOCK) * 0.86)));
    var step = (cascade++ % 6) - 2;
    var x = Math.max(8, Math.min(aw - w - 8, Math.round((aw - w) / 2) + step * 26));
    var y = Math.max(MENUBAR + 6, Math.min(ah - DOCK - h - 6, MENUBAR + Math.round((ah - MENUBAR - DOCK - h) / 2) + step * 18));
    var state = { id: app.id, el: document.createElement("section"), x: x, y: y, w: w, h: h, max: false, minimized: false, iframe: null };

    var el = state.el;
    el.className = "zd-window zd-opening"; el.setAttribute("role", "dialog"); el.setAttribute("aria-label", app.title);
    el.tabIndex = -1;
    var surface = document.createElement("div"); surface.className = "zd-surface";
    var bar = document.createElement("header"); bar.className = "zd-titlebar";
    var traffic = document.createElement("div"); traffic.className = "zd-traffic";
    var closeSvg = '<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 2.5l5 5M7.5 2.5l-5 5" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/></svg>';
    var minSvg = '<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 5h5" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/></svg>';
    var maxSvg = '<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.6 7.4V2.6h4.8v4.8z" fill="none" stroke="currentColor" stroke-width="1.1"/></svg>';
    var bClose = trafficButton("close-light", t("close", "Close"), closeSvg);
    var bMin = trafficButton("min-light", t("min", "Minimize"), minSvg);
    var bMax = trafficButton("max-light", t("max", "Zoom"), maxSvg);
    traffic.appendChild(bClose); traffic.appendChild(bMin); traffic.appendChild(bMax);
    var title = document.createElement("div"); title.className = "zd-title"; title.textContent = app.title;
    bar.appendChild(traffic); bar.appendChild(title);

    var body = document.createElement("div"); body.className = "zd-window-body";
    var ifr = document.createElement("iframe");
    ifr.src = app.url; ifr.title = app.title;
    ifr.style.opacity = "0";
    ifr.style.transition = "opacity 120ms ease";
    setTimeout(function () { if (ifr.style.opacity === "0") ifr.style.opacity = "1"; }, 4000);
    ifr.addEventListener("load", function () {
      try {
        var doc = ifr.contentDocument; if (!doc || !doc.head) return;
        doc.documentElement.setAttribute("data-bs-theme", isDarkNow() ? "dark" : "light");
        var t = doc.querySelector(".page-title");
        if (t && t.textContent) title.textContent = t.textContent;
        if (!doc.getElementById("zd-embed-style")) {
          var st = doc.createElement("style"); st.id = "zd-embed-style";
          st.textContent = ".navbar-vertical,.page-wrapper>header,.page-wrapper>footer{display:none!important}.page-wrapper{margin-left:0!important}.page-body{padding:0!important}.page-body>.container-xl{padding:0!important;max-width:none!important}.page-title,.page-pretitle{display:none!important}.page-body .container-xl{animation:none!important}a[href=\"/desktop\"]{display:none!important}";
          doc.head.appendChild(st);
        }
      } catch (e) { /* same-origin iframe; ignore if not ready */ }
      ifr.style.opacity = "1";
    });
    body.appendChild(ifr);
    state.iframe = ifr;
    surface.appendChild(bar); surface.appendChild(body);
    el.appendChild(surface);

    ["n", "s", "e", "w", "ne", "nw", "se", "sw"].forEach(function (dir) {
      var rz = document.createElement("div"); rz.className = "zd-resize " + dir; rz.setAttribute("data-dir", dir);
      el.appendChild(rz);
    });
    area.appendChild(el);
    windows[app.id] = state;
    applyGeometry(state);
    focusWindow(app.id);
    syncDock();
    el.focus();
    setTimeout(function () { el.classList.remove("zd-opening"); }, 380);

    // Traffic light actions.
    bClose.addEventListener("click", function (ev) { ev.stopPropagation(); closeWindow(app.id); });
    bMin.addEventListener("click", function (ev) { ev.stopPropagation(); minimizeWindow(app.id); });
    bMax.addEventListener("click", function (ev) { ev.stopPropagation(); toggleMax(state); });
    el.addEventListener("pointerdown", function () { focusWindow(app.id); });
    bar.addEventListener("dblclick", function (ev) {
      if (ev.target.closest("button")) return;
      toggleMax(state);
    });
    makeDraggable(state, bar);
    bindResize(state, el);
    return state;
  }

  function applyGeometry(w) {
    if (w.max) {
      w.el.style.translate = "0px 0px";
      w.el.style.width = (area.clientWidth || window.innerWidth) + "px";
      w.el.style.height = Math.max(MIN_H, (area.clientHeight || window.innerHeight - MENUBAR) - DOCK) + "px";
    } else {
      w.el.style.translate = w.x + "px " + w.y + "px";
      w.el.style.width = w.w + "px";
      w.el.style.height = w.h + "px";
    }
  }

  function toggleMax(w) {
    w.max = !w.max;
    w.el.classList.add("zd-animating");
    w.el.classList.toggle("maximized", w.max);
    w.el.classList.remove("minimized");
    w.minimized = false;
    applyGeometry(w); focusWindow(w.id); syncDock();
    setTimeout(function () { w.el.classList.remove("zd-animating"); }, 480);
  }

  function minimizeWindow(id) {
    var w = windows[id]; if (!w) return;
    w.minimized = true;
    w.el.classList.remove("maximized");
    w.el.classList.add("minimized");
    syncDock();
  }

  function closeWindow(id) {
    var w = windows[id]; if (!w) return;
    w.el.classList.add("zd-closing");
    delete windows[id];
    syncDock();
    setTimeout(function () { if (w.el.parentNode) w.el.parentNode.removeChild(w.el); }, 190);
  }

  function openWindow(app) {
    closeMenus();
    if (!launchpad.classList.contains("hidden")) toggleLaunchpad(false);
    launchpadReturnFocus = null;
    var w = windows[app.id];
    if (w) {
      if (w.minimized) {
        w.el.classList.add("zd-animating");
        w.minimized = false;
        w.el.classList.remove("minimized");
        setTimeout(function () { w.el.classList.remove("zd-animating"); }, 460);
      }
      focusWindow(app.id);
      try { w.el.focus(); } catch (e) {}
      return;
    }
    makeWindow(app);
  }

  function makeDraggable(w, handle) {
    var drag = null;
    handle.addEventListener("pointerdown", function (ev) {
      if (ev.button !== 0 || w.max || ev.target.closest("button")) return;
      drag = { sx: ev.clientX, sy: ev.clientY, ox: w.x, oy: w.y, id: ev.pointerId };
      handle.setPointerCapture(ev.pointerId);
      ev.preventDefault();
    });
    handle.addEventListener("pointermove", function (ev) {
      if (!drag || ev.pointerId !== drag.id) return;
      w.x = Math.max(-w.w + 100, Math.min((area.clientWidth || window.innerWidth) - 100, drag.ox + ev.clientX - drag.sx));
      w.y = Math.max(MENUBAR, Math.min((area.clientHeight || window.innerHeight - MENUBAR) - 36, drag.oy + ev.clientY - drag.sy));
      w.el.style.translate = w.x + "px " + w.y + "px";
    });
    var end = function (ev) {
      if (!drag || (ev && ev.pointerId !== undefined && ev.pointerId !== drag.id)) return;
      drag = null;
      try { handle.releasePointerCapture(ev.pointerId); } catch (e) {}
    };
    handle.addEventListener("pointerup", end);
    handle.addEventListener("pointercancel", end);
  }

  function bindResize(w, el) {
    el.querySelectorAll(".zd-resize").forEach(function (handle) {
      var resize = null;
      handle.addEventListener("pointerdown", function (ev) {
        if (ev.button !== 0 || w.max) return;
        ev.stopPropagation(); ev.preventDefault();
        resize = { dir: handle.getAttribute("data-dir"), sx: ev.clientX, sy: ev.clientY, x: w.x, y: w.y, w: w.w, h: w.h, id: ev.pointerId };
        handle.setPointerCapture(ev.pointerId);
        focusWindow(w.id);
      });
      handle.addEventListener("pointermove", function (ev) {
        if (!resize || ev.pointerId !== resize.id) return;
        var dx = ev.clientX - resize.sx, dy = ev.clientY - resize.sy, dir = resize.dir;
        var rx = resize.x, ry = resize.y, rw = resize.w, rh = resize.h;
        if (dir.indexOf("e") >= 0) rw = Math.max(MIN_W, resize.w + dx);
        if (dir.indexOf("s") >= 0) rh = Math.max(MIN_H, resize.h + dy);
        if (dir.indexOf("w") >= 0) {
          rw = Math.max(MIN_W, resize.w - dx);
          rx = resize.x + (resize.w - rw);
        }
        if (dir.indexOf("n") >= 0) {
          rh = Math.max(MIN_H, resize.h - dy);
          ry = resize.y + (resize.h - rh);
        }
        w.x = rx; w.y = Math.max(MENUBAR, ry); w.w = rw; w.h = rh;
        applyGeometry(w);
      });
      var end = function (ev) {
        if (!resize || (ev && ev.pointerId !== undefined && ev.pointerId !== resize.id)) return;
        resize = null;
        try { handle.releasePointerCapture(ev.pointerId); } catch (e) {}
      };
      handle.addEventListener("pointerup", end);
      handle.addEventListener("pointercancel", end);
    });
  }

  // Dock clicks and magnification (DockItem REACH behavior).
  dock.addEventListener("click", function (ev) {
    var item = ev.target.closest(".zd-dock-item");
    if (!item) return;
    if (item.hasAttribute("data-action")) {
      if (item.getAttribute("data-action") === "launchpad") toggleLaunchpad();
      return;
    }
    var id = item.getAttribute("data-app"), app = appById[id];
    if (!app) return;
    var wasOpen = !!windows[id] && !windows[id].minimized;
    openWindow(app);
    if (!wasOpen) {
      item.classList.remove("bouncing");
      void item.offsetWidth;
      item.classList.add("bouncing");
      setTimeout(function () { item.classList.remove("bouncing"); }, 420);
    }
  });

  function magnify(clientX) {
    if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      resetDockMagnify();
      return;
    }
    var items = Array.prototype.slice.call(dock.querySelectorAll(".zd-dock-item"));
    var base = window.innerWidth < 768 ? 44 : 50;
    var reach = base * 6;
    var rects = items.map(function (it) { return it.getBoundingClientRect(); });
    items.forEach(function (it, i) {
      var r = rects[i];
      var center = r.left + r.width / 2;
      var d = Math.abs(clientX - center);
      var scale = 1;
      if (d < reach) {
        var f = 1 - d / reach;
        scale = 1 + 0.9 * Math.sin(f * Math.PI / 2);
      }
      var px = (base * scale).toFixed(1) + "px";
      it.style.width = px;
      var icon = it.querySelector(".zd-dock-icon");
      if (icon) { icon.style.width = px; icon.style.height = px; }
    });
  }
  function resetDockMagnify() {
    dock.querySelectorAll(".zd-dock-item").forEach(function (it) {
      it.style.width = "";
      var icon = it.querySelector(".zd-dock-icon");
      if (icon) { icon.style.width = ""; icon.style.height = ""; }
    });
  }
  dock.addEventListener("pointermove", function (ev) { if (ev.pointerType && ev.pointerType !== "mouse") return; magnify(ev.clientX); });
  dock.addEventListener("pointerleave", resetDockMagnify);

  // Launchpad.
  function renderLaunchpad() {
    var q = (lpSearch.value || "").trim().toLowerCase();
    lpGrid.innerHTML = "";
    var shown = 0;
    apps.forEach(function (a) {
      if (q && a.title.toLowerCase().indexOf(q) < 0) return;
      if (activeCat !== "all" && (APP_CATS[a.id] || "other") !== activeCat) return;
      var tile = document.createElement("button");
      tile.type = "button"; tile.className = "zd-lp-tile"; tile.setAttribute("data-app", a.id);
      tile.innerHTML = '<span class="zd-lp-icon">' + a.icon + '</span><span class="zd-lp-label"></span>';
      tile.querySelector(".zd-lp-label").textContent = a.title;
      tile.addEventListener("click", function () { toggleLaunchpad(false); openWindow(a); });
      lpGrid.appendChild(tile);
      shown += 1;
    });
    lpEmpty.classList.toggle("hidden", shown > 0);
  }
  function setLaunchpadCat(cat) {
    activeCat = cat || "all";
    if (lpCats) {
      lpCats.querySelectorAll(".zd-lp-chip").forEach(function (b) {
        b.classList.toggle("on", b.getAttribute("data-cat") === activeCat);
      });
    }
    renderLaunchpad();
  }
  function toggleLaunchpad(force) {
    closeMenus();
    var isShown = !launchpad.classList.contains("hidden") && !launchpad.classList.contains("zd-lp-closing");
    var show = force === undefined ? !isShown : force;
    if (lpCloseTimer) { clearTimeout(lpCloseTimer); lpCloseTimer = null; }
    if (show) {
      launchpad.classList.remove("hidden", "zd-lp-closing");
      lpSearch.value = "";
      setLaunchpadCat("all");
      launchpadReturnFocus = document.activeElement;
      setTimeout(function () { lpSearch.focus(); }, 30);
    } else {
      launchpad.classList.add("zd-lp-closing");
      lpCloseTimer = setTimeout(function () {
        launchpad.classList.add("hidden");
        launchpad.classList.remove("zd-lp-closing");
        lpCloseTimer = null;
        if (launchpadReturnFocus && launchpadReturnFocus.focus) { try { launchpadReturnFocus.focus(); } catch (e) {} }
      }, 170);
    }
  }
  if (lpSearch) {
    lpSearch.addEventListener("input", function () { renderLaunchpad(); });
    lpSearch.addEventListener("keydown", function (ev) {
      if (ev.key === "Enter") {
        var first = lpGrid.querySelector(".zd-lp-tile");
        if (first) first.click();
      }
    });
  }
  if (lpCats) {
    lpCats.addEventListener("click", function (ev) {
      var b = ev.target.closest(".zd-lp-chip");
      if (b) setLaunchpadCat(b.getAttribute("data-cat"));
    });
  }
  root.querySelectorAll('[data-action="launchpad"]').forEach(function (b) {
    b.addEventListener("click", function (ev) { ev.stopPropagation(); toggleLaunchpad(); });
  });
  root.addEventListener("click", function (ev) {
    var link = ev.target.closest ? ev.target.closest("a[data-app]") : null;
    if (!link) return;
    var id = link.getAttribute("data-app");
    var app = appById[id];
    if (!app) return;
    ev.preventDefault();
    var href = link.getAttribute("href") || app.url;
    var existing = windows[id];
    openWindow({ id: app.id, title: app.title, url: href, icon: app.icon });
    if (existing && existing.iframe && href.indexOf("#") >= 0) {
      try { existing.iframe.contentWindow.location.hash = href.slice(href.indexOf("#")); } catch (e) {}
    }
  });
  launchpad.addEventListener("pointerdown", function (ev) {
    if (ev.target === launchpad || ev.target.classList.contains("zd-lp-scroll")) toggleLaunchpad(false);
  });
  document.addEventListener("keydown", function (ev) {
    if (ev.key === "Escape") {
      if (!launchpad.classList.contains("hidden")) { toggleLaunchpad(false); return; }
      closeMenus();
    }
  }, zdListenOpts);

  window.addEventListener("resize", function () {
    Object.keys(windows).forEach(function (id) {
      var w = windows[id];
      if (w.max) applyGeometry(w);
      else {
        w.x = Math.min(w.x, Math.max(0, (area.clientWidth || window.innerWidth) - 60));
        w.y = Math.min(w.y, Math.max(MENUBAR, (area.clientHeight || window.innerHeight - MENUBAR) - 36));
        applyGeometry(w);
      }
    });
  }, zdListenOpts);

  window.addEventListener("wisputer:leave", function () {
    clearInterval(clockTimer);
    if (darkQuery && darkQuery.removeEventListener) darkQuery.removeEventListener("change", applyScheme);
    if (zdAbort) { try { zdAbort.abort(); } catch (e) {} }
    document.body.classList.remove("zd-mode");
  }, { once: true });
})();
