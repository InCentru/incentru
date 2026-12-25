// Copyright 2026 The InCentru owners. SPDX-License-Identifier: Apache-2.0
// Filters the integrations on the home page and copies the install command. Without this script
// every integration shows and the category links lead to the category pages.
(function () {
  "use strict";

  function filter() {
    var bar = document.getElementById("filters");
    if (!bar) return;
    var q = document.getElementById("q");
    var cat = document.getElementById("category");
    // While something is searched for, each integration shows once, under its area.
    var browse = [document.getElementById("common"), document.getElementById("areas")];
    var areas = document.querySelectorAll(".area");
    var none = document.getElementById("none");
    var params = new URLSearchParams(location.search);
    q.value = params.get("q") || "";
    cat.value = params.get("category") || "";
    if (cat.value !== (params.get("category") || "")) cat.value = "";
    bar.hidden = false;

    function apply() {
      var words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
      var shown = 0;
      browse.forEach(function (el) { if (el) el.hidden = words.length > 0 || !!cat.value; });
      areas.forEach(function (area) {
        var here = 0;
        area.querySelectorAll(".card").forEach(function (card) {
          var text = (card.getAttribute("data-text") || "").toLowerCase();
          var ok = (!cat.value || card.getAttribute("data-category") === cat.value) &&
            words.every(function (w) { return text.indexOf(w) >= 0; });
          card.hidden = !ok;
          if (ok) here++;
        });
        area.hidden = !here;
        shown += here;
      });
      none.hidden = shown > 0;
      var next = new URLSearchParams();
      if (q.value) next.set("q", q.value);
      if (cat.value) next.set("category", cat.value);
      var s = next.toString();
      history.replaceState(null, "", location.pathname + (s ? "?" + s : "") + location.hash);
    }
    q.addEventListener("input", apply);
    cat.addEventListener("change", apply);
    apply();
  }

  function copy() {
    document.querySelectorAll("button[data-copy]").forEach(function (b) {
      var src = document.getElementById(b.getAttribute("data-copy"));
      if (!src || !navigator.clipboard) return;
      b.hidden = false;
      b.addEventListener("click", function () {
        navigator.clipboard.writeText(src.textContent.trim()).then(function () {
          b.textContent = "Copied";
          setTimeout(function () { b.textContent = "Copy"; }, 1500);
        });
      });
    });
  }

  filter();
  copy();
})();
