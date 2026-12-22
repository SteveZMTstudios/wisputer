/* Web desktop window manager: dock, draggable windows, launcher. */
(function () {
  "use strict";
  var root = document.getElementById("wisdesk");
  if (!root) return;
  document.body.classList.add("desk-mode");

  var area = document.getElementById("desk-area");
  var dock = document.getElementById("desk-dock");
  var empty = document.getElementById("desk-empty");
  var launcherMenu = document.getElementById("desk-launcher-menu");
  var clock = document.getElementById("desk-clock");
  var wins = {};
  var zTop = 10;
  var cascade = 0;

  function pad(n) { return n < 10 ? "0" + n : "" + n; }
  function tickClock() {
    if (!clock) return;
    var d = new Date();
    clock.textContent = pad(d.getHours()) + ":" + pad(d.getMinutes());
  }
  tickClock();
  setInterval(tickClock, 15000);

  function iconMarkup(name) {
    var src = document.querySelector('.desk-dock-item[data-icon="' + name + '"] svg');
    return src ? src.outerHTML : "";
  }

  function focusWin(el) {
    if (!el) return;
    zTop += 1;
    el.style.zIndex = String(zTop);
    Object.keys(wins).forEach(function (k) {
      var w = wins[k];
      var item = dock.querySelector('.desk-dock-item[data-app="' + k + '"]');
      if (item) item.classList.toggle("is-active", w === el);
    });
  }

  function openApp(app, meta) {
    if (launcherMenu) launcherMenu.classList.add("d-none");
    if (!app || !meta || !meta.url) return;
    if (wins[app]) {
      var old = wins[app];
      old.classList.remove("is-min");
      focusWin(old);
      return;
    }
    var el = document.createElement("div");
    el.className = "desk-window";
    el.setAttribute("data-app", app);
    var a = (area.clientWidth || 900);
    var b = (area.clientHeight || 520);
    var w = Math.max(360, Math.min(1100, a - 60));
    var h = Math.max(300, Math.min(760, b - 50));
    var left = Math.max(8, Math.min(a - w, 28 + cascade * 26));
    var top = Math.max(8, Math.min(b - h, 18 + cascade * 22));
    cascade = (cascade + 1) % 6;
    el.style.left = left + "px";
    el.style.top = top + "px";
    el.style.width = w + "px";
    el.style.height = h + "px";
    el.style.zIndex = String(++zTop);

    var head = document.createElement("div");
    head.className = "desk-win-head";
    var title = document.createElement("span");
    title.className = "desk-win-title";
    title.textContent = meta.title || app;
    var btnMin = document.createElement("button");
    btnMin.type = "button"; btnMin.className = "desk-win-btn"; btnMin.title = root.getAttribute("data-t-min") || "Minimize";
    btnMin.textContent = "–"; btnMin.setAttribute("data-win", "min");
    var btnMax = document.createElement("button");
    btnMax.type = "button"; btnMax.className = "desk-win-btn"; btnMax.title = root.getAttribute("data-t-max") || "Maximize";
    btnMax.textContent = "□"; btnMax.setAttribute("data-win", "max");
    var btnClose = document.createElement("button");
    btnClose.type = "button"; btnClose.className = "desk-win-btn desk-close"; btnClose.title = root.getAttribute("data-t-close") || "Close";
    btnClose.textContent = "×"; btnClose.setAttribute("data-win", "close");
    head.appendChild(title); head.appendChild(btnMin); head.appendChild(btnMax); head.appendChild(btnClose);

    var body = document.createElement("div");
    body.className = "desk-win-body";
    var ifr = document.createElement("iframe");
    ifr.src = meta.url;
    ifr.title = meta.title || app;
    body.appendChild(ifr);

    el.appendChild(head); el.appendChild(body);
    area.appendChild(el);
    wins[app] = el;
    if (empty) empty.style.display = "none";
    focusWin(el);

    el.addEventListener("pointerdown", function () { focusWin(el); });
    btnClose.addEventListener("click", function (ev) {
      ev.stopPropagation();
      delete wins[app];
      el.remove();
      var item = dock.querySelector('.desk-dock-item[data-app="' + app + '"]');
      if (item) item.classList.remove("is-active");
      if (!Object.keys(wins).length && empty) empty.style.display = "";
    });
    btnMin.addEventListener("click", function (ev) {
      ev.stopPropagation();
      el.classList.remove("is-max");
      el.classList.toggle("is-min");
    });
    btnMax.addEventListener("click", function (ev) {
      ev.stopPropagation();
      el.classList.remove("is-min");
      el.classList.toggle("is-max");
    });
    head.addEventListener("dblclick", function () {
      el.classList.remove("is-min");
      el.classList.toggle("is-max");
    });

    var drag = null;
    head.addEventListener("pointerdown", function (ev) {
      if (ev.target.closest(".desk-win-btn")) return;
      if (el.classList.contains("is-max")) return;
      drag = { x: ev.clientX, y: ev.clientY, left: el.offsetLeft, top: el.offsetTop };
      head.setPointerCapture(ev.pointerId);
    });
    head.addEventListener("pointermove", function (ev) {
      if (!drag) return;
      var nx = drag.left + (ev.clientX - drag.x);
      var ny = drag.top + (ev.clientY - drag.y);
      var maxX = (area.clientWidth || 1000) - 60;
      var maxY = (area.clientHeight || 600) - 34;
      el.style.left = Math.max(0, Math.min(maxX, nx)) + "px";
      el.style.top = Math.max(0, Math.min(maxY, ny)) + "px";
    });
    head.addEventListener("pointerup", function (ev) {
      if (drag) { drag = null; try { head.releasePointerCapture(ev.pointerId); } catch (e) {} }
    });
    head.addEventListener("pointercancel", function () { drag = null; });
  }

  function metaFor(el) {
    return { title: el.getAttribute("data-title") || "App", url: el.getAttribute("data-url") || "" };
  }

  dock.addEventListener("click", function (ev) {
    var item = ev.target.closest(".desk-dock-item");
    if (!item) return;
    var app = item.getAttribute("data-app");
    if (app === "launcher") {
      if (!launcherMenu) return;
      if (!launcherMenu.childElementCount) {
        Array.prototype.forEach.call(dock.querySelectorAll(".desk-dock-item[data-url]"), function (src) {
          var b = document.createElement("button");
          b.type = "button"; b.className = "desk-launch-item";
          b.setAttribute("data-app", src.getAttribute("data-app"));
          b.innerHTML = (src.querySelector("svg") || {}).outerHTML || "";
          var span = document.createElement("span");
          span.textContent = src.getAttribute("data-title") || "";
          b.appendChild(span);
          launcherMenu.appendChild(b);
        });
      }
      launcherMenu.classList.toggle("d-none");
      return;
    }
    openApp(app, metaFor(item));
  });

  if (launcherMenu) {
    launcherMenu.addEventListener("click", function (ev) {
      var b = ev.target.closest(".desk-launch-item");
      if (!b) return;
      var app = b.getAttribute("data-app");
      var src = dock.querySelector('.desk-dock-item[data-app="' + app + '"]');
      if (src) openApp(app, metaFor(src));
    });
    document.addEventListener("click", function (ev) {
      if (!launcherMenu.classList.contains("d-none") && !ev.target.closest("#desk-launcher-menu") && !ev.target.closest(".desk-launcher")) {
        launcherMenu.classList.add("d-none");
      }
    });
  }
  window.addEventListener("resize", function () {
    // Maxed windows follow the viewport through CSS; nothing else to do.
  });
})();
