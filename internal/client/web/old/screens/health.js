/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Health: how incentru is doing, in four rows (incentru, AI tools, your systems, updates), with
// a button for each problem incentru can fix itself, and a file to attach to a bug report.
(function () {
  "use strict";
  const { el, api, toast, ago, errorBox, t, tn } = window.App;

  // fixButton carries out one fix: a link to another screen, or an action incentru runs.
  function fixButton(fix, item, quiet, redraw, out) {
    const cls = "btn sm" + (quiet ? " quiet" : "");
    if (fix.link) return el("a", { class: cls, href: fix.link }, fix.label);
    const btn = el("button", { type: "button", class: cls }, fix.label);
    btn.addEventListener("click", async () => {
      if (fix.action === "install-update" && window.Settings) {
        btn.disabled = true;
        await window.Settings.installUpdate(item.subject, out);
        btn.disabled = false;
        return;
      }
      btn.disabled = true;
      const label = btn.textContent;
      btn.textContent = t("Working…");
      try {
        const v = await api("POST", "/api/health/fix", { action: fix.action, subject: item.subject || "" });
        if (v.message) toast(v.message);
        // Turning AI access back on also takes away the paused notice at the top of every page.
        if (fix.action === "resume") { window.App.route(); return; }
        redraw(v);
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
        btn.disabled = false;
        btn.textContent = label;
      }
    });
    return btn;
  }

  function itemRow(item, redraw) {
    const out = el("div", { class: "hl-out", "aria-live": "polite" });
    return el("div", { class: "hl-item" + (item.problem ? " bad" : "") },
      el("div", { class: "hrow" },
        el("span", { class: "hl-text t13" }, item.text),
        item.fix ? fixButton(item.fix, item, false, redraw, out) : null,
        item.more ? fixButton(item.more, item, true, redraw, out) : null),
      out);
  }

  function areaRow(a, redraw) {
    const mark = el("span", { class: "hl-mark" + (a.ok ? "" : " bad"), "aria-hidden": "true" }, a.ok ? "✓" : "!");
    return el("div", { class: "hl-area" },
      el("div", { class: "hl-head" }, mark,
        el("span", { class: "stack s2 flex1" },
          el("strong", {}, a.title, el("span", { class: "sr" }, a.ok ? t(": fine") : t(": needs attention"))),
          el("span", { class: "mute t13" }, a.summary))),
      (a.items || []).map((it) => itemRow(it, redraw)));
  }

  // card is the status card. It draws itself again after a fix or a new check.
  function card(view, opts) {
    const box = el("section", { class: "pnl pad stack s10 hl", "aria-labelledby": "hl-title" });
    let checking = false;
    function draw(v) {
      const problems = (v.areas || []).reduce((n, a) => n + (a.items || []).filter((i) => i.problem).length, 0);
      const again = el("button", { type: "button", class: "btn quiet sm" }, t("Check again"));
      again.addEventListener("click", async () => {
        if (checking) return;
        checking = true;
        again.disabled = true;
        again.textContent = t("Checking…");
        try { draw(await api("POST", "/api/health/check")); } catch (e) { toast(e.message, true); again.disabled = false; again.textContent = t("Check again"); }
        checking = false;
      });
      const when = ago(v.checked);
      box.replaceChildren(...[
        el("div", { class: "hrow" },
          el("h2", { id: "hl-title", class: "h2 flex1" }, t("How incentru is doing")),
          el("span", { class: "faint t125", role: "status" }, problems ? tn(problems, "{n} thing needs you", "{n} things need you") : t("All good"))),
        el("div", { class: "hl-areas" }, (v.areas || []).map((a) => areaRow(a, draw))),
        el("div", { class: "hrow faint t125" },
          when ? el("span", {}, t("Checked {when}", { when })) : el("span", {}, t("Not checked yet")),
          again,
          opts && opts.help ? el("a", { class: "btn quiet sm", href: "#health/help" }, t("Get help")) : null),
        opts && opts.extra ? opts.extra : null].filter(Boolean));
    }
    draw(view);
    return box;
  }

  // loading is the card's place while the first check runs.
  function loading() {
    return el("section", { class: "pnl pad stack s6 hl" },
      el("h2", { class: "h2" }, t("How incentru is doing")),
      el("p", { class: "faint t13" }, t("Checking your AI tools and systems…")));
  }

  // help offers the diagnostics file: what it holds, to read before downloading it.
  function help(report) {
    const pre = el("pre", { class: "detail hl-file" });
    const shown = el("details", {}, el("summary", { class: "t13" }, t("Show what's in it")), pre);
    shown.addEventListener("toggle", async () => {
      if (!shown.open || pre.textContent) return;
      pre.textContent = t("Loading…");
      try { pre.textContent = await window.App.apiText("/api/health/diagnostics"); } catch (e) { pre.textContent = e.message; }
    });
    const dl = el("button", { type: "button", class: "btn" }, t("Download the file"));
    dl.addEventListener("click", async () => {
      dl.disabled = true;
      try {
        const text = await window.App.apiText("/api/health/diagnostics");
        const day = new Date().toISOString().slice(0, 10).replaceAll("-", "");
        const a = el("a", { href: URL.createObjectURL(new Blob([text], { type: "text/plain" })), download: "incentru-diagnostics-" + day + ".txt" });
        document.body.append(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(a.href), 1000);
      } catch (e) {
        toast(e.message, true);
      }
      dl.disabled = false;
    });
    return el("section", { class: "pnl pad stack s10", id: "hl-help", "aria-labelledby": "hl-help-title" },
      el("h2", { id: "hl-help-title", class: "h2" }, t("Get help")),
      window.App.guideLinks({ heading: t("Guides") }),
      el("p", { class: "mute t13 max640" }, t("If something still doesn't work, download a short file about incentru on this computer and attach it to a report. It has no passwords, access keys, addresses, names or data from your systems.")),
      shown,
      el("div", { class: "hrow" }, dl,
        el("a", { class: "btn quiet", href: report, target: "_blank", rel: "noopener" }, t("Write a report"))),
      el("p", { class: "faint t125" }, t("The report opens on GitHub, where the people who make incentru read it. Attach the file there.")));
  }

  async function render(arg, ctx) {
    ctx.header({ title: t("Health") });
    const v = await api("GET", "/api/health");
    if (arg === "help") setTimeout(() => { const h = document.getElementById("hl-help"); if (h && ctx.current()) h.scrollIntoView({ block: "start" }); }, 0);
    return el("div", { class: "stack s14 hl-page" }, card(v), help(v.report));
  }

  window.Health = { card, loading };
  window.Screens.health = { render };
})();
