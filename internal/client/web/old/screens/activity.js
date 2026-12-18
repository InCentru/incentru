/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Activity: each request AI tools made through incentru, and what the locks refused. The log
// holds no values: only which tool, which connection and action, and counts.
(function () {
  "use strict";
  const { el, api, ago, humanize, connectionMark, t, tn, tx } = window.App;

  let days = 1;
  let tool = "";
  let conn = "";

  // recordLine says whether the log and the lock refusal record still hold together: each entry
  // is linked to the one before, so a changed entry shows.
  function recordLine(records) {
    const broken = records.filter((r) => !r.intact);
    if (broken.length) {
      const changed = (r) => r.name === "activity" ? t("The log was changed: {problem}.", { problem: r.problem })
        : r.name === "lock-refusals" ? t("The safety rule refusal record was changed: {problem}.", { problem: r.problem })
          : t("{name} was changed: {problem}.", { name: r.name, problem: r.problem });
      return el("p", { class: "faint t125" }, broken.map(changed).join(" ") + " ",
        ...tx("Run {command} for the entries around it.", { command: el("span", { class: "mono t12" }, "incentru activity check") }));
    }
    const log = records.find((r) => r.name === "activity");
    if (!log || !log.entries) return null;
    return el("p", { class: "faint t125" },
      tn(log.entries, "Each entry is linked to the one before; the log is intact ({n} entry).", "Each entry is linked to the one before; the log is intact ({n} entries)."));
  }

  function entryRow(e, routines) {
    if (e.routine && /^routine /.test(e.action || "")) {
      const words = (routines || {})[e.routine_run] || "";
      return el("div", { class: "rl" },
        el("span", { class: "faint t125 mono" }, ago(e.time)),
        el("span", { class: "who" }, el("span", { class: "t13" }, t("Routine · {name}", { name: e.routine })), words ? el("span", { class: "mute t125" }, "  ", words) : null));
    }
    const what = [e.connection ? [connectionMark(e.connection, "xs"), " ", e.connection] : null, e.connection && e.action ? " · " : null, e.action];
    const tags = [];
    if (e.reveal) tags.push(t("shown to you"));
    if (e.change) tags.push(t("change"));
    if (e.dry_run) tags.push(t("test run"));
    const approval = (e.approval_by
      ? { requested: t("held for the organisation's approval"), approved: t("approved in InCentru Cloud"), rejected: t("rejected in InCentru Cloud"), expired: t("approval expired") }
      : { requested: t("held for your approval"), approved: t("approved"), rejected: t("rejected"), expired: t("approval expired") })[e.approval];
    if (approval) tags.push(approval);
    if (e.refused) tags.push(t("refused"));
    else if (!e.ok && !["requested", "rejected", "expired"].includes(e.approval)) tags.push(t("failed"));
    const counts = [];
    if (e.hidden) counts.push(tn(e.hidden, "{n} value hidden", "{n} values hidden"));
    if (e.texts) counts.push(tn(e.texts, "{n} text held back", "{n} texts held back"));
    if (e.summaries) counts.push(t("{n} summarised", { n: e.summaries }));
    if (e.revealed) counts.push(tn(e.revealed, "{n} value shown", "{n} values shown"));
    return el("div", { class: "rl" },
      el("span", { class: "faint t125 mono" }, ago(e.time)),
      el("span", { class: "who" }, el("span", { class: "mono t13" }, e.tool), (e.connection || e.action) ? el("span", { class: "mute t125" }, "  ", what) : null),
      tags.map((tag) => el("span", { class: "tag" }, tag)),
      counts.length ? el("span", { class: "faint t125" }, counts.join(", ")) : null,
      // A step of a task links to the task's run, where it can be seen whole and undone.
      e.run ? el("a", { class: "t125", href: "#run/" + encodeURIComponent(e.run) }, t("See the task")) : null);
  }

  async function render(arg, ctx) {
    const v = await api("GET", "/api/activity?days=" + days);
    ctx.header({ title: t("Activity"), sub: t("Every request your AI tools made on this computer. No names or other values are kept here."), actions: [window.App.historySwitch("activity")] });
    const entries = v.entries || [];
    const tools = [...new Set(entries.map((e) => e.tool))].sort();
    const conns = [...new Set(entries.map((e) => e.connection).filter(Boolean))].sort();
    if (!tools.includes(tool)) tool = "";
    if (!conns.includes(conn)) conn = "";

    const seg = el("span", { class: "seg", role: "group", "aria-label": t("Days") },
      [[1, t("Today")], [7, t("7 days")], [30, t("30 days")]].map(([n, label]) =>
        el("button", { type: "button", "aria-pressed": String(days === n), on: { click: () => { days = n; window.App.route(); } } }, label)));
    const pick = (label, allLabel, values, current, set) => {
      const s = el("select", { class: "in", "aria-label": label },
        el("option", { value: "" }, allLabel),
        values.map((x) => el("option", { value: x, selected: x === current }, x)));
      s.addEventListener("change", () => { set(s.value); draw(); });
      return s;
    };
    const list = el("div", {});
    const count = el("p", { class: "faint t125" });
    const draw = () => {
      const shown = entries.filter((e) => (!tool || e.tool === tool) && (!conn || e.connection === conn));
      list.replaceChildren(...(shown.length ? shown.map((e) => entryRow(e, v.routines)) : [el("p", { class: "faint t13" }, t("No requests in this time."))]));
      count.textContent = v.more
        ? tn(shown.length, "{n} request, the latest {total} only", "{n} requests, the latest {total} only", { total: entries.length })
        : tn(shown.length, "{n} request", "{n} requests");
    };
    draw();

    const today = v.today || {};
    const fig = (n, label) => el("p", { class: "fig" }, el("b", {}, String(n || 0)), el("span", { class: "faint t12" }, label));
    const main = el("section", { class: "pnl pad stack s10 w-main", "aria-labelledby": "acts" },
      el("div", { class: "hrow" }, el("h2", { id: "acts", class: "h2 grow" }, t("Requests")), seg),
      el("div", { class: "fgrid" }, pick(t("AI tool"), t("Every AI tool"), tools, tool, (x) => { tool = x; }), pick(t("System"), t("Every system"), conns, conn, (x) => { conn = x; })),
      count, list,
      el("p", { class: "faint t125" }, ...tx("The log is {path}.", { path: el("span", { class: "mono t12" }, v.log_path) })),
      recordLine(v.records || []));

    const refusals = v.refusals || [];
    const side = el("aside", { class: "w-side stack" },
      el("section", { class: "pnl pad stack", "aria-labelledby": "atoday" },
        el("h2", { id: "atoday", class: "h2" }, t("Today")),
        el("div", { class: "hrow" }, fig(today.requests, t("requests")), fig(today.changes, t("changes")), fig(today.hidden, t("values hidden")), fig(today.reveals, t("shown to you")))),
      el("section", { class: "pnl pad stack s10", "aria-labelledby": "aref" },
        el("h2", { id: "aref", class: "h2" }, t("Refused by a safety rule")),
        refusals.length
          ? el("div", {}, refusals.map((r) => el("div", { class: "rl" },
            el("span", { class: "faint t125 mono" }, ago(r.time)),
            el("span", { class: "who t13" }, r.what),
            el("span", { class: "tag" }, humanize(r.lock)))))
          : el("p", { class: "faint t13" }, t("Nothing was refused in this time.")),
        el("a", { href: "#settings", class: "ul t125" }, t("See the safety rules"))));
    return el("div", { class: "cols stretch" }, main, side);
  }

  window.Screens.activity = { render };
})();
