/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Start: the three setup steps and this machine's state.
(function () {
  "use strict";
  const { el, icon, api, codeRow } = window.App;

  const listFmt = (names) => {
    if (names.length <= 1) return names.join("");
    return names.slice(0, -1).join(", ") + " and " + names[names.length - 1];
  };

  function mark(done, n) {
    return done
      ? el("span", { class: "num done", "aria-label": "Done" }, icon("check", 13, 2.4))
      : el("span", { class: "num", "aria-label": "To do" }, String(n));
  }

  async function render(arg, ctx) {
    const [o, conns, act] = await Promise.all([
      window.App.refreshOverview(),
      api("GET", "/api/connections"),
      api("GET", "/api/activity").catch(() => null),
    ]);
    const today = (act && act.today) || { requests: 0, tools: [] };
    const done = [
      o.connections > 0,
      !!o.masking_chosen,
      today.requests > 0 || (today.tools || []).length > 0,
    ];
    const next = done.indexOf(false);
    ctx.header({ title: "Start", sub: "incentru " + o.version + " on this machine" });

    const addSystem = () => window.Screens.addConnection.open((c) => { location.hash = "#connections/" + encodeURIComponent(c.name); });
    const go = (hash) => () => { location.hash = hash; };
    const btn = (label, i, fn) => el("button", { type: "button", class: "btn" + (next === i ? " pri" : ""), on: { click: fn } }, label);

    const names = (conns || []).map((c) => c.name);
    const step1 = el("li", { class: "step" + (next === 0 ? " now" : "") }, mark(done[0], 1),
      el("span", { class: "flex1" },
        el("span", { class: "w500" }, "Add a system"), el("br"),
        el("span", { class: "mute t13" }, done[0]
          ? listFmt(names) + (names.length === 1 ? " is connected." : " are connected.")
          : "Connect a directory, an API or a database that you want an AI to work with.")),
      done[0] ? btn("See connections", 0, go("#connections")) : btn("Add a system", 0, addSystem));

    const step2 = el("li", { class: "step" + (next === 1 ? " now" : "") }, mark(done[1], 2),
      el("span", { class: "flex1" },
        el("span", { class: "w500" }, "Choose what AI sees"), el("br"),
        el("span", { class: "mute t13" }, done[1]
          ? o.masking
          : "Values are hidden, except plain fields such as status and counts. This is the default.")),
      btn(done[1] ? "Change" : "Choose", 1, go("#what-ai-sees")));

    const toolLink = el("a", { href: "#ai-tools", class: "faint t125 ul" }, "The exact setup for your tool");
    const step3 = el("li", { class: "step" + (next === 2 ? " now" : "") }, mark(done[2], 3),
      el("span", { class: "flex1 stack s10" },
        el("span", {},
          el("span", { class: "w500" }, "Connect your AI tool"), el("br"),
          el("span", { class: "mute t13" }, "Any tool that speaks MCP can use incentru: Cursor, VS Code, Codex, Gemini CLI, a local model. Point it at this command and it starts incentru when it needs it.")),
        codeRow("incentru mcp", "max560"), toolLink));

    const doneCount = done.filter(Boolean).length;
    const setup = el("section", { class: "pnl w-wide", "aria-labelledby": "setup" },
      el("div", { class: "intro" },
        el("h2", { id: "setup", class: "h2 xl" }, "Let any AI work with your systems without seeing their data"),
        el("p", { class: "mute max640" }, "Your AI asks, incentru does the work on this machine, and the AI gets the shape of the answer with names, emails and ids hidden behind placeholders. Your passwords and keys never leave this machine."),
        el("p", { class: "faint t125 mt4" }, doneCount + " of 3 done")),
      el("ol", { class: "steps" }, step1, step2, step3));

    const rows = [
      ["Connections", String(o.connections)],
      ["AI sees", o.masking],
    ];
    if (o.masking_floor) rows.push(["Least it hides", o.masking_floor]);
    rows.push(["Changes", o.locks || "The AI asks you first"]);
    rows.push(["Kept in", el("span", { class: "mono" }, o.state_dir)]);
    const machine = el("section", { class: "pnl pad stack s6", "aria-labelledby": "mach" },
      el("h2", { id: "mach", class: "h2" }, "This machine"),
      el("div", {}, rows.map(([k, v]) => el("p", { class: "row" }, el("span", { class: "mute grow" }, k), el("span", { class: "val" }, v)))));

    const look = el("section", { class: "pnl pad stack s10", "aria-labelledby": "try" },
      el("h2", { id: "try", class: "h2" }, "Just looking?"),
      el("p", { class: "mute t13" }, "Try it with a sample directory of invented people. Nothing touches your systems."),
      codeRow("incentru demo"));

    const closes = el("p", { class: "note" }, icon("lock", 13),
      el("span", {}, "Real values appear here only for you, from what AI tools received as placeholders (AI sessions). It closes when you stop ", el("span", { class: "mono t12" }, "incentru client"), "."));

    return el("div", { class: "cols" }, setup, el("aside", { class: "w-side stack" }, machine, look, closes));
  }

  window.Screens.start = { render };
})();
