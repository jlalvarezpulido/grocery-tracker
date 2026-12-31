// Small progressive enhancements; every page works without JavaScript.
(function () {
  // Confirm before submitting destructive forms: <form data-confirm="...">
  document.addEventListener("submit", function (e) {
    var msg = e.target.getAttribute && e.target.getAttribute("data-confirm");
    if (msg && !window.confirm(msg)) e.preventDefault();
  });

  // Theme toggle: Auto (follow the OS) -> Dark -> Light -> Auto, remembered per browser.
  var toggle = document.getElementById("theme-toggle");
  if (toggle) {
    var labels = { auto: "◐ Auto", dark: "☾ Dark", light: "☀ Light" };
    var next = { auto: "dark", dark: "light", light: "auto" };
    var current = function () { return document.documentElement.getAttribute("data-theme") || "auto"; };
    var show = function () {
      toggle.textContent = labels[current()];
      toggle.title = "Theme: " + current() + " (click to change)";
    };
    toggle.hidden = false;
    show();
    toggle.addEventListener("click", function () {
      var t = next[current()];
      if (t === "auto") document.documentElement.removeAttribute("data-theme");
      else document.documentElement.setAttribute("data-theme", t);
      try { t === "auto" ? localStorage.removeItem("theme") : localStorage.setItem("theme", t); } catch (e) {}
      show();
    });
  }

  var rows = document.getElementById("item-rows");
  if (!rows) return;

  // Known product -> unit, from the datalist.
  var units = {};
  document.querySelectorAll("#product-list option").forEach(function (o) {
    units[o.value.toLowerCase()] = o.getAttribute("data-unit");
  });

  function blankRow() {
    var tr = rows.querySelector("tr.item").cloneNode(true);
    tr.querySelectorAll("input").forEach(function (i) { i.value = ""; i.readOnly = false; });
    return tr;
  }

  document.getElementById("add-row").addEventListener("click", function () {
    var tr = blankRow();
    rows.appendChild(tr);
    tr.querySelector('input[name="product"]').focus();
  });

  rows.addEventListener("click", function (e) {
    if (!e.target.classList.contains("remove-row")) return;
    var tr = e.target.closest("tr");
    if (rows.querySelectorAll("tr.item").length > 1) tr.remove();
    else tr.querySelectorAll("input").forEach(function (i) { i.value = ""; });
  });

  // When a known product is chosen, show its unit (and lock the field).
  rows.addEventListener("input", function (e) {
    if (e.target.name !== "product") return;
    var unit = e.target.closest("tr").querySelector('input[name="unit"]');
    var known = units[e.target.value.trim().toLowerCase()];
    if (known) { unit.value = known; unit.readOnly = true; }
    else if (unit.readOnly) { unit.value = ""; unit.readOnly = false; }
  });

  // Enter in the last row's price field adds a new row instead of submitting.
  rows.addEventListener("keydown", function (e) {
    if (e.key !== "Enter" || e.target.name !== "price") return;
    var tr = e.target.closest("tr");
    if (tr === rows.lastElementChild && e.target.value.trim() !== "") {
      e.preventDefault();
      document.getElementById("add-row").click();
    }
  });
})();
