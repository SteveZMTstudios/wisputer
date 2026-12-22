/* File manager interactions: context menu, touch long-press, clipboard and dialogs. */
(function () {
  "use strict";
  var root = document.getElementById("file-manager");
  if (!root) return;
  var csrf = root.getAttribute("data-csrf") || "";
  var currentDir = root.getAttribute("data-path") || "";
  var clipKey = "wisputer.files.clipboard.v1";
  var ctx = document.getElementById("file-ctx");
  var ctxBackdrop = document.getElementById("file-ctx-backdrop");
  var modal = document.getElementById("file-modal");
  var modalBackdrop = document.getElementById("file-modal-backdrop");
  var modalTitle = document.getElementById("file-modal-title");
  var modalBody = document.getElementById("file-modal-body");
  var modalClose = document.getElementById("file-modal-close");
  var pasteBtn = document.getElementById("file-paste-btn");
  var newFolderBtn = document.getElementById("file-new-folder");
  var uploadBtn = document.getElementById("file-upload-btn");
  var pressTimer = null;
  var pressStart = null;
  var longPressed = false;
  var lastFocus = null;
  var fileAbort = window.AbortController ? new AbortController() : null;
  var fileOpts = fileAbort ? { signal: fileAbort.signal } : undefined;

  function label(name) {
    return root.getAttribute("data-t-" + name) || "";
  }
  function closeMenu() {
    if (!ctx) return;
    ctx.hidden = true;
    if (ctxBackdrop) ctxBackdrop.hidden = true;
    ctx.replaceChildren();
  }
  function openMenu(x, y, row) {
    if (!ctx) return;
    ctx.replaceChildren();
    buildMenu(row, ctx);
    ctx.hidden = false;
    if (ctxBackdrop) ctxBackdrop.hidden = false;
    ctx.style.left = "0px";
    ctx.style.top = "0px";
    var rect = ctx.getBoundingClientRect();
    if (window.matchMedia("(min-width: 768px)").matches) {
      var left = Math.max(8, Math.min(x, window.innerWidth - rect.width - 8));
      var top = Math.max(8, Math.min(y, window.innerHeight - rect.height - 8));
      ctx.style.left = left + "px";
      ctx.style.top = top + "px";
    }
    var first = ctx.querySelector("button");
    if (first) first.focus({ preventScroll: true });
  }
  function addItem(parent, text, action, danger) {
    var b = document.createElement("button");
    b.type = "button";
    b.className = "file-ctx-item" + (danger ? " text-danger" : "");
    b.setAttribute("role", "menuitem");
    b.textContent = text;
    b.addEventListener("click", function (ev) {
      ev.preventDefault();
      ev.stopPropagation();
      closeMenu();
      action();
    });
    parent.appendChild(b);
    return b;
  }
  function addRule(parent) {
    var hr = document.createElement("hr");
    hr.className = "file-ctx-rule";
    parent.appendChild(hr);
  }
  function openFolder(path) {
    window.location.href = "/files?path=" + encodeURIComponent(path);
  }
  function downloadFile(path) {
    var a = document.createElement("a");
    a.href = "/files/download?path=" + encodeURIComponent(path);
    a.download = "";
    document.body.appendChild(a);
    a.click();
    a.remove();
  }
  function buildMenu(row, parent) {
    var clip = getClipboard();
    if (row) {
      var name = row.getAttribute("data-name") || "";
      var path = row.getAttribute("data-path") || "";
      var isDir = row.getAttribute("data-is-dir") === "true";
      var isLink = row.getAttribute("data-is-link") === "true";
      if (isDir) addItem(parent, label("open"), function () { openFolder(path); });
      else if (!isLink) addItem(parent, label("download"), function () { downloadFile(path); });
      if (!isLink) {
        if (!isDir) addItem(parent, label("edit"), function () { window.location.href = "/files/edit?path=" + encodeURIComponent(path); });
        addItem(parent, label("copy"), function () { setClipboard({ mode: "copy", path: path, name: name }); toast(label("copied") + ": " + name); });
        addItem(parent, label("cut"), function () { setClipboard({ mode: "cut", path: path, name: name }); toast(label("cutdone") + ": " + name); });
        addItem(parent, label("rename"), function () { showRename(path, name); });
        addItem(parent, label("delete"), function () { showDelete(path, name); }, true);
      }
      addRule(parent);
      addItem(parent, label("properties"), function () { showProperties(row); });
    } else {
      addItem(parent, label("newfolder"), showNewFolder);
      addItem(parent, label("upload"), showUpload);
      if (clip && clip.path) addItem(parent, label("paste") + " “" + clip.name + "”", pasteFromClipboard);
      addRule(parent);
      addItem(parent, label("refresh"), function () { window.location.reload(); });
    }
  }
  function getClipboard() {
    try {
      var raw = window.localStorage.getItem(clipKey);
      if (!raw) return null;
      var c = JSON.parse(raw);
      if (!c || typeof c.path !== "string" || (c.mode !== "copy" && c.mode !== "cut")) return null;
      return c;
    } catch (e) { return null; }
  }
  function setClipboard(value) {
    try {
      if (value) window.localStorage.setItem(clipKey, JSON.stringify(value));
      else window.localStorage.removeItem(clipKey);
    } catch (e) {}
    updatePasteButton();
  }
  function updatePasteButton() {
    if (!pasteBtn) return;
    var clip = getClipboard();
    if (!clip || !clip.path) {
      pasteBtn.hidden = true;
      return;
    }
    pasteBtn.hidden = false;
    var span = pasteBtn.querySelector("span");
    if (span) span.textContent = label("paste") + " “" + clip.name + "”";
  }
  function toast(text) {
    var el = document.getElementById("file-toast");
    if (!el) {
      el = document.createElement("div");
      el.id = "file-toast";
      el.className = "file-toast";
      el.setAttribute("role", "status");
      document.body.appendChild(el);
    }
    el.textContent = text;
    el.classList.add("show");
    clearTimeout(el._timer);
    el._timer = setTimeout(function () { el.classList.remove("show"); }, 2200);
  }
  function field(form, name, value) {
    var input = document.createElement("input");
    input.type = "hidden";
    input.name = name;
    input.value = value;
    form.appendChild(input);
    return input;
  }
  function form(action, enctype) {
    var f = document.createElement("form");
    f.method = "post";
    f.action = action;
    if (enctype) f.enctype = enctype;
    field(f, "_csrf", csrf);
    return f;
  }
  function formActions(form, submitText, submitClass) {
    var div = document.createElement("div");
    div.className = "file-modal-actions";
    var cancel = document.createElement("button");
    cancel.type = "button";
    cancel.className = "btn btn-link link-secondary";
    cancel.textContent = label("cancel");
    cancel.addEventListener("click", closeModal);
    var submit = document.createElement("button");
    submit.type = "submit";
    submit.className = submitClass || "btn btn-primary";
    submit.textContent = submitText;
    div.appendChild(cancel);
    div.appendChild(submit);
    form.appendChild(div);
  }
  function openModal(title, content) {
    if (!modal) return;
    lastFocus = document.activeElement;
    modalTitle.textContent = title;
    modalBody.replaceChildren(content);
    modal.hidden = false;
    if (modalBackdrop) modalBackdrop.hidden = false;
    var focus = modal.querySelector("input:not([type=hidden]), button.btn-primary, button");
    if (focus) setTimeout(function () { focus.focus(); }, 20);
  }
  function closeModal() {
    if (!modal) return;
    modal.hidden = true;
    if (modalBackdrop) modalBackdrop.hidden = true;
    modalBody.replaceChildren();
    if (lastFocus && lastFocus.focus) { try { lastFocus.focus(); } catch (e) {} }
  }
  function labelledInput(id, text, value, placeholder) {
    var wrap = document.createElement("div");
    wrap.className = "mb-3";
    var l = document.createElement("label");
    l.className = "form-label";
    l.setAttribute("for", id);
    l.textContent = text;
    var inp = document.createElement("input");
    inp.className = "form-control";
    inp.id = id;
    inp.name = "name";
    inp.value = value || "";
    inp.placeholder = placeholder || "";
    inp.required = true;
    inp.autocomplete = "off";
    wrap.appendChild(l);
    wrap.appendChild(inp);
    return { wrap: wrap, input: inp };
  }
  function showRename(path, name) {
    var f = form("/files/rename");
    field(f, "path", path);
    var inp = labelledInput("file-rename-input", label("renamelabel"), name);
    f.appendChild(inp.wrap);
    formActions(f, label("confirm"), "btn btn-primary");
    openModal(label("rename") + " — " + name, f);
    setTimeout(function () { try { inp.input.focus(); inp.input.select(); } catch (e) {} }, 30);
  }
  function showDelete(path, name) {
    var f = form("/files/delete");
    field(f, "path", path);
    var p = document.createElement("p");
    p.textContent = label("deleteq") + " " + name + "?";
    f.appendChild(p);
    formActions(f, label("delete"), "btn btn-danger");
    openModal(label("delete"), f);
  }
  function showNewFolder() {
    var f = form("/files/mkdir");
    field(f, "path", currentDir);
    var inp = labelledInput("file-mkdir-input", label("newfolder"), "", label("copyname"));
    f.appendChild(inp.wrap);
    formActions(f, label("confirm"), "btn btn-primary");
    openModal(label("newfolder"), f);
  }
  function showUpload() {
    var f = form("/files/upload", "multipart/form-data");
    field(f, "path", currentDir);
    var wrap = document.createElement("div");
    wrap.className = "mb-3";
    var l = document.createElement("label");
    l.className = "form-label";
    l.setAttribute("for", "file-upload-input");
    l.textContent = label("uploadlabel");
    var inp = document.createElement("input");
    inp.className = "form-control";
    inp.type = "file";
    inp.id = "file-upload-input";
    inp.name = "file";
    inp.required = true;
    wrap.appendChild(l);
    wrap.appendChild(inp);
    f.appendChild(wrap);
    formActions(f, label("upload"), "btn btn-primary");
    openModal(label("upload"), f);
  }
  function showProperties(row) {
    var wrap = document.createElement("dl");
    wrap.className = "file-props";
    function add(name, value) {
      var dt = document.createElement("dt");
      dt.textContent = name;
      var dd = document.createElement("dd");
      dd.textContent = value;
      wrap.appendChild(dt);
      wrap.appendChild(dd);
    }
    var isDir = row.getAttribute("data-is-dir") === "true";
    var isLink = row.getAttribute("data-is-link") === "true";
    add(label("propsname"), row.getAttribute("data-name") || "");
    add(label("propspath"), row.getAttribute("data-path") || "");
    add(label("propstype"), isLink ? label("link") : (isDir ? label("folder") : label("file")));
    add(label("propssize"), isDir ? "—" : ((row.getAttribute("data-size") || "") + " (" + (row.getAttribute("data-size-bytes") || "0") + " B)"));
    add(label("propsmod"), row.getAttribute("data-modified") || "");
    add(label("propsmode"), row.getAttribute("data-mode") || "");
    var foot = document.createElement("div");
    foot.className = "file-modal-actions";
    var close = document.createElement("button");
    close.type = "button";
    close.className = "btn btn-secondary";
    close.textContent = label("confirm");
    close.addEventListener("click", closeModal);
    foot.appendChild(close);
    wrap.appendChild(foot);
    openModal(label("properties") + " — " + (row.getAttribute("data-name") || ""), wrap);
  }
  function pasteFromClipboard() {
    var clip = getClipboard();
    if (!clip || !clip.path) {
      setClipboard(null);
      toast(label("paste") + " — clipboard is empty");
      return;
    }
    if (clip.path === currentDir) { toast(label("paste")); return; }
    var f = form(clip.mode === "cut" ? "/files/move" : "/files/copy");
    field(f, "path", clip.path);
    field(f, "dest", currentDir);
    document.body.appendChild(f);
    f.submit();
  }

  // Pointer / touch long-press and mouse right-click open the same action menu.
  function cancelPress() {
    clearTimeout(pressTimer);
    pressTimer = null;
    pressStart = null;
  }
  root.addEventListener("pointerdown", function (ev) {
    if (ev.pointerType === "mouse" && ev.button !== 0) return;
    var row = ev.target.closest("[data-file-row]");
    if (!row) return;
    if (ev.target.closest("button, input, textarea, select")) return;
    pressStart = { x: ev.clientX, y: ev.clientY, row: row };
    clearTimeout(pressTimer);
    pressTimer = setTimeout(function () {
      if (!pressStart) return;
      longPressed = true;
      setTimeout(function () { longPressed = false; }, 900);
      var start = pressStart;
      cancelPress();
      openMenu(start.x, start.y, start.row);
    }, 550);
  });
  root.addEventListener("pointermove", function (ev) {
    if (!pressStart) return;
    if (Math.hypot(ev.clientX - pressStart.x, ev.clientY - pressStart.y) > 10) cancelPress();
  });
  root.addEventListener("pointerup", function () {
    var hadLongPress = longPressed;
    cancelPress();
    if (hadLongPress) setTimeout(function () { longPressed = false; }, 80);
  });
  root.addEventListener("pointercancel", function () { cancelPress(); longPressed = false; });
  root.addEventListener("click", function (ev) {
    if (longPressed && !ev.target.closest("[data-file-menu]")) {
      ev.preventDefault();
      ev.stopPropagation();
      longPressed = false;
      return;
    }
    var more = ev.target.closest("[data-file-menu]");
    if (!more) return;
    ev.preventDefault();
    ev.stopPropagation();
    var row = more.closest("[data-file-row]");
    var rect = more.getBoundingClientRect();
    ev.stopPropagation();
    openMenu(rect.left, rect.bottom + 4, row);
  }, true);
  root.addEventListener("contextmenu", function (ev) {
    if ((modal && !modal.hidden) || (ctx && !ctx.hidden)) return;
    if (ev.target.closest("input, textarea, select, button")) return;
    ev.preventDefault();
    var row = ev.target.closest("[data-file-row]");
    openMenu(ev.clientX, ev.clientY, row);
  });
  root.addEventListener("keydown", function (ev) {
    var row = ev.target.closest("[data-file-row]");
    if (!row) return;
    if (ev.key === "ContextMenu" || (ev.shiftKey && ev.key === "F10")) {
      ev.preventDefault();
      var rect = row.getBoundingClientRect();
      openMenu(rect.left + 24, rect.top + 24, row);
    } else if (ev.key === "Enter" && !ev.target.closest("button, a")) {
      if (row.getAttribute("data-is-dir") === "true") openFolder(row.getAttribute("data-path") || "");
      else showProperties(row);
    }
  });

  if (ctxBackdrop) ctxBackdrop.addEventListener("click", closeMenu);
  if (modalBackdrop) modalBackdrop.addEventListener("click", closeModal);
  if (modalClose) modalClose.addEventListener("click", closeModal);
  if (newFolderBtn) newFolderBtn.addEventListener("click", showNewFolder);
  if (uploadBtn) uploadBtn.addEventListener("click", showUpload);
  if (pasteBtn) pasteBtn.addEventListener("click", pasteFromClipboard);
  document.addEventListener("click", function (ev) {
    if (ctx && !ctx.hidden && !ctx.contains(ev.target) && !ev.target.closest("[data-file-menu]")) closeMenu();
    longPressed = false;
  }, fileOpts);
  document.addEventListener("keydown", function (ev) {
    if (ev.key !== "Escape") return;
    if (modal && !modal.hidden) { closeModal(); return; }
    if (ctx && !ctx.hidden) closeMenu();
  }, fileOpts);
  window.addEventListener("resize", closeMenu, fileOpts);
  window.addEventListener("scroll", function () { if (ctx && !ctx.hidden) closeMenu(); },
    fileAbort ? { signal: fileAbort.signal, capture: true } : true);
  window.addEventListener("wisputer:leave", function () {
    if (fileAbort) { try { fileAbort.abort(); } catch (e) {} }
    var toastEl = document.getElementById("file-toast");
    if (toastEl) { clearTimeout(toastEl._timer); toastEl.remove(); }
  }, { once: true });
  // A successful move redirects with &moved=1; only then clear a cut clipboard.
  try {
    var params = new URLSearchParams(window.location.search);
    if (params.get("moved") === "1") {
      var clip = getClipboard();
      if (clip && clip.mode === "cut") setClipboard(null);
      params.delete("moved");
      var qs = params.toString();
      window.history.replaceState(null, "", window.location.pathname + (qs ? "?" + qs : "") + window.location.hash);
    }
  } catch (e) {}
  updatePasteButton();
})();
