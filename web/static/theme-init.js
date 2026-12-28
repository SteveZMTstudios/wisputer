/* Early theme initialization before CSS paints (CSP script-src 'self'). */
(function () {
  "use strict";
  try {
    var pref = localStorage.getItem("wisputer.theme") || "auto";
    var dark = pref === "dark" || (pref === "auto" && window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.setAttribute("data-bs-theme", dark ? "dark" : "light");
    document.documentElement.setAttribute("data-wisputer-theme-pref", pref);
  } catch (e) {}
})();
