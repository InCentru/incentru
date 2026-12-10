/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Home: whether everything is ready, the changes waiting for the person, and the requests they
// can paste into their AI tool for each system they have connected.
(function () {
  "use strict";
  const { el, api, toast, copy, logoMark, plural, errorBox } = window.App;
  const enc = encodeURIComponent;

  const fill = (text, system) => String(text).split("{system}").join(system);
  const lowerFirst = (s) => (s ? s.charAt(0).toLowerCase() + s.slice(1) : s);

  // statusLine is one sentence saying whether the person can start, and what is missing if not.
  function statusLine(o, systems) {
    if (o.paused) return null;
    let text;
    let link = null;
    if (!systems) {
      text = "Almost ready: connect a system.";
      link = el("a", { class: "btn sm", href: "#connect" }, "Connect a system");
    } else if (!o.ai_used) {
      text = "Almost ready: connect your AI tool.";
      link = el("a", { class: "btn sm", href: "#ai-tools" }, "Connect an AI tool");
    } else {
      text = "Ready: " + (o.ai_tool || "your AI tool") + " connected, " + plural(systems, "system") + " connected.";
    }
    const s = window.App.setup(o);
    const finish = !o.first_run_closed && !s.complete
      ? el("a", { class: "faint t125", href: "#start" }, "Finish setup (" + s.count + " of 3 done)") : null;
    return el("section", { class: "pnl pad hrow home-status", role: "status" },
      el("span", { class: "flex1" }, el("strong", {}, text)), link, finish);
  }

  // waiting lists the changes waiting for the person, each written out as one sentence.
  function waiting(v, actionTitle, redraw) {
    const pending = (v.changes || []).filter((c) => c.state === "pending");
    if (!pending.length) return null;
    const rows = pending.map((c) => {
      const what = lowerFirst(actionTitle(c)) || "make a change";
      const names = (c.names || []).length ? ": " + c.names.join(", ") : "";
      const who = c.ai_tool_name || c.ai_tool || "Your AI tool";
      const sentence = who.charAt(0).toUpperCase() + who.slice(1) + " wants to " + what +
        (c.connection ? " in " + c.connection : "") + names;
      const approve = el("button", { type: "button", class: "btn pri sm" }, "Approve");
      const reject = el("button", { type: "button", class: "btn sm" }, "Reject");
      const decide = (choice, btn) => btn.addEventListener("click", async () => {
        approve.disabled = reject.disabled = true;
        try {
          await api("POST", "/api/approvals/" + enc(c.id), { decision: choice });
          toast(choice === "approve" ? "Approved: your AI tool can go ahead once." : "Rejected: nothing was changed.");
          redraw();
        } catch (e) {
          toast(e.message, true);
          approve.disabled = reject.disabled = false;
        }
      });
      decide("approve", approve);
      decide("reject", reject);
      return el("div", { class: "rl" },
        el("span", { class: "flex1 t13" }, sentence),
        el("span", { class: "hrow" }, approve, reject, el("a", { class: "btn quiet sm", href: "#approvals/" + enc(c.id) }, "Details")));
    });
    return el("section", { class: "pnl pad stack s6", "aria-labelledby": "home-wait" },
      el("h2", { id: "home-wait", class: "h2" }, "Waiting for you"),
      el("p", { class: "mute t13" }, "Nothing changes until you approve it."),
      rows);
  }

  // asks is one panel per connected system with the requests the person can copy.
  function asks(conns, byKey, o, approvalsOn) {
    const tool = o.ai_tool || "your AI tool";
    const panels = conns.map((c) => {
      const info = byKey.get(c.connector) || {};
      const tasks = (info.tasks && info.tasks.length) ? info.tasks
        : [{ key: "any", title: "Ask what it can do", request: "What can you do in {system}?" }];
      const rows = tasks.map((t) => {
        const text = fill(t.request, c.name);
        const node = el("span", { class: "mute t13 home-req" }, text);
        const btn = el("button", { type: "button", class: "btn sm" }, "Copy");
        btn.addEventListener("click", async () => {
          await copy(text, btn, node);
          toast("Copied. Paste it into " + tool + ".");
        });
        return el("div", { class: "rl home-task" },
          el("span", { class: "flex1 stack s2" },
            el("span", { class: "t13" }, el("strong", {}, t.title)),
            node,
            t.changes && approvalsOn ? el("span", { class: "faint t125" }, "Changes something: you approve it first.") : null),
          btn);
      });
      return el("section", { class: "pnl pad stack s6", "aria-label": c.name },
        el("div", { class: "hrow" }, logoMark(c.logo || info.logo, info.name || c.connector, "sm"), el("strong", {}, c.name)),
        rows);
    });
    return el("section", { class: "stack s10", "aria-labelledby": "home-ask" },
      el("h2", { id: "home-ask", class: "h2" }, "Things you can ask"),
      el("p", { class: "mute t13" }, "Copy a request and paste it into " + tool + ". Change the names to your own."),
      panels);
  }

  // firstSystem invites a person with no system yet to connect one or to try the demo.
  function firstSystem(demo) {
    const out = el("div", { "aria-live": "polite" });
    const parts = [el("a", { class: "btn pri", href: "#connect" }, "Connect a system")];
    if (demo && !demo.connections) {
      const tryBtn = el("button", { type: "button", class: "btn" }, "Try it with Example Org");
      tryBtn.addEventListener("click", async () => {
        tryBtn.disabled = true;
        try {
          await api("POST", "/api/demo/start");
          window.App.connectionsChanged();
          window.App.route();
        } catch (e) {
          out.replaceChildren(errorBox(e.message));
          tryBtn.disabled = false;
        }
      });
      parts.push(tryBtn);
    }
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "home-first" },
      el("h2", { id: "home-first", class: "h2" }, "Connect your first system"),
      el("p", { class: "mute t13 max640" }, "Pick the system your AI should work with, such as your website, staff directory or helpdesk. Or try it first with Example Org: a sample staff directory and helpdesk with invented people."),
      el("div", { class: "hrow" }, parts), out);
  }

  async function render(_arg, ctx) {
    ctx.header({ title: "Home" });
    const o = window.App.overview() || {};
    const [conns, connectors, approvals, demo] = await Promise.all([
      api("GET", "/api/connections").catch(() => []),
      api("GET", "/api/connectors").catch(() => []),
      o.approvals_pending ? api("GET", "/api/approvals?names=1").catch(() => ({ changes: [] })) : Promise.resolve({ changes: [], on: o.approve_changes }),
      api("GET", "/api/demo").catch(() => null),
    ]);
    const byKey = new Map((connectors || []).map((c) => [c.key, c]));
    const connectorOf = new Map((conns || []).map((c) => [c.name, c.connector]));
    const actionTitle = (c) => {
      const info = byKey.get(connectorOf.get(c.connection));
      const a = info && (info.actions || []).find((x) => x.key === c.action);
      return (a && a.title) || window.App.humanize(c.action || "");
    };
    const approvalsOn = approvals.on || o.approve_changes;
    return el("div", { class: "stack s14 home" },
      statusLine(o, (conns || []).length),
      waiting(approvals, actionTitle, () => window.App.route()),
      (conns || []).length ? asks(conns, byKey, o, approvalsOn) : firstSystem(demo),
      window.App.advice(() => true, 3));
  }

  window.Screens.home = { render };
})();
