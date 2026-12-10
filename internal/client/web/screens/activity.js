/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Activity: each request AI tools made through incentru, and what the locks refused. The log
// holds no values: only which tool, which connection and action, and counts.
(function () {
  "use strict";
  const { el, api, plural, ago, humanize, connectionMark } = window.App;

  let days = 1;
  let tool = "";
  let conn = "";

  // recordLine says whether the log and the lock refusal record still hold together: each entry
  // is linked to the one before, so a changed entry shows.
  function recordLine(records) {
    const label = { activity: "The log", "lock-refusals": "The lock refusal record" };
    const broken = records.filter((r) => !r.intact);
    if (broken.length) {
      return el("p", { class: "faint t125" }, broken.map((r) =>
        (label[r.name] || r.name) + " was changed: " + r.problem + ". ").join(""),
        "Run ", el("span", { class: "mono t12" }, "incentru activity check"), " for the entries around it.");
    }
    const log = records.find((r) => r.name === "activity");
    if (!log || !log.entries) return null;
    return el("p", { class: "faint t125" },
      "Each entry is linked to the one before; the log is intact (" + plural(log.entries, "entry", "entries") + ").");
  }

  function entryRow(e) {
    const what = [e.connection ? [connectionMark(e.connection, "xs"), " ", e.connection] : null, e.connection && e.action ? " · " : null, e.action];
    const tags = [];
    if (e.reveal) tags.push("shown to you");
    if (e.change) tags.push("change");
    if (e.dry_run) tags.push("dry run");
    const approval = (e.approval_by
      ? { requested: "held for the organisation's approval", approved: "approved in InCentru Cloud", rejected: "rejected in InCentru Cloud", expired: "approval expired" }
      : { requested: "held for your approval", approved: "approved", rejected: "rejected", expired: "approval expired" })[e.approval];
    if (approval) tags.push(approval);
    if (e.refused) tags.push("refused");
    else if (!e.ok && !["requested", "rejected", "expired"].includes(e.approval)) tags.push("failed");
    const counts = [];
    if (e.hidden) counts.push(plural(e.hidden, "value") + " hidden");
    if (e.texts) counts.push(plural(e.texts, "text") + " held back");
    if (e.summaries) counts.push(e.summaries + " summarised");
    if (e.revealed) counts.push(plural(e.revealed, "value") + " shown");
    return el("div", { class: "rl" },
      el("span", { class: "faint t125 mono" }, ago(e.time)),
      el("span", { class: "who" }, el("span", { class: "mono t13" }, e.tool), (e.connection || e.action) ? el("span", { class: "mute t125" }, "  ", what) : null),
      tags.map((t) => el("span", { class: "tag" }, t)),
      counts.length ? el("span", { class: "faint t125" }, counts.join(", ")) : null);
  }

  async function render(arg, ctx) {
    const v = await api("GET", "/api/activity?days=" + days);
    ctx.header({ title: "History", sub: "Every request your AI tools made on this computer. No names or other values are kept here.", actions: [window.App.historySwitch("activity")] });
    const entries = v.entries || [];
    const tools = [...new Set(entries.map((e) => e.tool))].sort();
    const conns = [...new Set(entries.map((e) => e.connection).filter(Boolean))].sort();
    if (!tools.includes(tool)) tool = "";
    if (!conns.includes(conn)) conn = "";

    const seg = el("span", { class: "seg", role: "group", "aria-label": "Days" },
      [[1, "Today"], [7, "7 days"], [30, "30 days"]].map(([n, label]) =>
        el("button", { type: "button", "aria-pressed": String(days === n), on: { click: () => { days = n; window.App.route(); } } }, label)));
    const pick = (label, values, current, set) => {
      const s = el("select", { class: "in", "aria-label": label },
        el("option", { value: "" }, "Every " + label.toLowerCase()),
        values.map((x) => el("option", { value: x, selected: x === current }, x)));
      s.addEventListener("change", () => { set(s.value); draw(); });
      return s;
    };
    const list = el("div", {});
    const count = el("p", { class: "faint t125" });
    const draw = () => {
      const shown = entries.filter((e) => (!tool || e.tool === tool) && (!conn || e.connection === conn));
      list.replaceChildren(...(shown.length ? shown.map(entryRow) : [el("p", { class: "faint t13" }, "No requests in this time.")]));
      count.textContent = plural(shown.length, "request") + (v.more ? ", the latest " + entries.length + " only" : "");
    };
    draw();

    const t = v.today || {};
    const fig = (n, label) => el("p", { class: "fig" }, el("b", {}, String(n || 0)), el("span", { class: "faint t12" }, label));
    const main = el("section", { class: "pnl pad stack s10 w-main", "aria-labelledby": "acts" },
      el("div", { class: "hrow" }, el("h2", { id: "acts", class: "h2 grow" }, "Requests"), seg),
      el("div", { class: "fgrid" }, pick("Tool", tools, tool, (x) => { tool = x; }), pick("Connection", conns, conn, (x) => { conn = x; })),
      count, list,
      el("p", { class: "faint t125" }, "The log is ", el("span", { class: "mono t12" }, v.log_path), "."),
      recordLine(v.records || []));

    const refusals = v.refusals || [];
    const side = el("aside", { class: "w-side stack" },
      el("section", { class: "pnl pad stack", "aria-labelledby": "atoday" },
        el("h2", { id: "atoday", class: "h2" }, "Today"),
        el("div", { class: "hrow" }, fig(t.requests, "requests"), fig(t.changes, "changes"), fig(t.hidden, "values hidden"), fig(t.reveals, "shown to you"))),
      el("section", { class: "pnl pad stack s10", "aria-labelledby": "aref" },
        el("h2", { id: "aref", class: "h2" }, "Refused by a safety rule"),
        refusals.length
          ? el("div", {}, refusals.map((r) => el("div", { class: "rl" },
            el("span", { class: "faint t125 mono" }, ago(r.time)),
            el("span", { class: "who t13" }, r.what),
            el("span", { class: "tag" }, humanize(r.lock)))))
          : el("p", { class: "faint t13" }, "Nothing was refused in this time."),
        el("a", { href: "#settings", class: "ul t125" }, "See the safety rules")));
    return el("div", { class: "cols stretch" }, main, side);
  }

  window.Screens.activity = { render };
})();
