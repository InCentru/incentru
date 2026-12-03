/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Start: the three setup steps and this machine's state.
(function () {
  "use strict";
  const { el, icon, api, codeRow, toast } = window.App;

  // The questions to ask the AI tool about the demo's invented people.
  const QUESTIONS = [
    "Who in Example Org has no manager?",
    "Set Jonas Berg's manager to Omar Haddad, and open a helpdesk ticket for Daniel Mensah's access review.",
    "Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same department and show me the plan; once I approve, set the managers and add a note to each ticket saying who now owns it.",
  ];

  function clockOf(ts) {
    const d = new Date(ts);
    return isNaN(d) ? "" : d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }

  // demoPanel is the sample systems: a button to start them, or, while they run, where they are,
  // what to ask and what each system really receives. It polls every 2 seconds while shown.
  function demoPanel(ctx) {
    const box = el("section", { class: "pnl pad stack s10", "aria-labelledby": "try" });
    let timer = null;
    let last = "";
    const act = (method, path, ok) => async (e) => {
      const b = e.currentTarget;
      b.disabled = true;
      try {
        await api(method, path);
        if (ok) toast(ok);
        window.App.route(); // the steps and the connection count change with the demo
      } catch (err) {
        toast(err.message, true);
      } finally {
        b.disabled = false;
      }
    };
    function draw(d) {
      const key = JSON.stringify(d);
      if (key === last) return;
      last = key;
      const head = el("h2", { id: "try", class: "h2" }, d.running ? "The demo is running" : "Just looking?");
      if (!d.running) {
        box.replaceChildren(head,
          el("p", { class: "mute t13" }, "Try it with Example Org's sample directory and helpdesk, with invented people. They run on this machine while the Client runs; nothing touches your systems."),
          d.problem ? window.App.errorBox(d.problem) : null,
          el("div", { class: "hrow" },
            el("button", { type: "button", class: "btn pri", on: { click: act("POST", "/api/demo/start", "The demo is running") } }, "Start the demo"),
            d.connections ? el("button", { type: "button", class: "btn", on: { click: act("DELETE", "/api/demo", "The demo connections are removed") } }, "Remove the demo connections") : null));
        return;
      }
      const lines = d.lines || [];
      const log = el("div", { class: "term tall", "aria-live": "off" },
        lines.length ? lines.map((l) => clockOf(l.time) + "  " + l.text).join("\n") : "No requests yet.");
      box.replaceChildren(head,
        el("div", {},
          el("p", { class: "row" }, el("span", { class: "mono grow" }, d.directory_name), el("span", { class: "val" }, "LDAP directory on ", el("span", { class: "mono" }, d.directory_address))),
          el("p", { class: "row" }, el("span", { class: "mono grow" }, d.api_name), el("span", { class: "val" }, "helpdesk API on ", el("span", { class: "mono" }, d.api_address)))),
        el("p", { class: "mute t13" }, "Connect your AI tool (", el("a", { href: "#ai-tools", class: "ul" }, "AI tools"), "), then ask it:"),
        el("div", { class: "stack s6" }, QUESTIONS.map((q) => el("p", { class: "li" }, icon("chevron", 13), el("span", {}, q)))),
        el("p", { class: "mute t13" }, "The AI sees placeholders such as [name 1], never the people. What each system really receives:"),
        log,
        el("div", { class: "hrow" },
          el("button", { type: "button", class: "btn", on: { click: act("POST", "/api/demo/stop", "The demo is stopped") } }, "Stop"),
          el("button", { type: "button", class: "btn", on: { click: act("DELETE", "/api/demo", "The demo is removed") } }, "Stop and remove")));
      log.scrollTop = log.scrollHeight;
    }
    async function poll() {
      if (!ctx.current() || !box.isConnected) { clearInterval(timer); return; }
      try { draw(await api("GET", "/api/demo")); } catch (e) { /* the next poll tries again */ }
    }
    return {
      box,
      async load() {
        draw(await api("GET", "/api/demo"));
        timer = setInterval(poll, 2000);
      },
    };
  }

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
    const setup = el("section", { class: "pnl", "aria-labelledby": "setup" },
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
    rows.push(["Changes", o.approve_changes ? "You approve each one in Approvals" : (o.locks || "Your AI tool decides whether to ask")]);
    rows.push(["Kept in", el("span", { class: "mono" }, o.state_dir)]);
    const machine = el("section", { class: "pnl pad stack s6", "aria-labelledby": "mach" },
      el("h2", { id: "mach", class: "h2" }, "This machine"),
      el("div", {}, rows.map(([k, v]) => el("p", { class: "row" }, el("span", { class: "mute grow" }, k), el("span", { class: "val" }, v)))));

    const demo = demoPanel(ctx);
    await demo.load();

    const closes = el("p", { class: "note" }, icon("lock", 13),
      el("span", {}, "Real values appear here only for you, from what AI tools received as placeholders (AI sessions), on this machine."));

    return el("div", { class: "cols" }, el("div", { class: "w-wide stack" }, setup, demo.box), el("aside", { class: "w-side stack" }, machine, closes));
  }

  window.Screens.start = { render };
})();
