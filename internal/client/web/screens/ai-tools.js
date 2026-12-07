/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// AI tools: how to add incentru to each tool, the instructions for AI tools, and today's activity.
(function () {
  "use strict";
  const { el, api, copyButton, codeRow, plural, ago, toast, aiToolMark } = window.App;

  // The project folder typed for a tool, kept while the screen is open.
  let projectPath = "";

  // setUp asks the Client to set the tool up and shows what it did in out.
  async function setUp(btn, out, body) {
    btn.disabled = true;
    try {
      const r = await api("POST", "/api/mcp/setup", body);
      out.replaceChildren(...(r.messages || []).map((m) => el("p", { class: "li" }, window.App.icon("check", 13), el("span", {}, m))));
      toast((r.messages || [])[0] || "Done");
    } catch (e) {
      out.replaceChildren(window.App.errorBox(e.message));
    } finally {
      btn.disabled = false;
    }
  }

  async function render(arg, ctx) {
    const [mcp, act, conns] = await Promise.all([
      api("GET", "/api/mcp"),
      api("GET", "/api/activity").catch(() => null),
      api("GET", "/api/connections").catch(() => []),
    ]);
    const tools = mcp.tools || [];
    const today = (act && act.today) || { requests: 0, changes: 0, hidden: 0, texts: 0, tools: [] };
    const used = (today.tools || []).length;

    // Reads and changes offered across the connections, for "What every tool gets".
    let reads = 0, changes = 0;
    await Promise.all((conns || []).map(async (c) => {
      try {
        const d = await api("GET", "/api/connections/" + encodeURIComponent(c.name));
        for (const a of d.actions || []) { if (a.kind === "read") reads++; else changes++; }
      } catch (e) { /* counted as none */ }
    }));

    ctx.header({
      title: "AI tools", sub: "Use whichever you like. They all reach your systems only through incentru.",
      actions: used > 0 ? [el("span", { class: "pill" }, el("span", { class: "dot ok", "aria-hidden": "true" }), plural(used, "tool") + " used it today")] : [],
    });

    let current = tools[0];
    const picker = el("div", { class: "tools", role: "group", "aria-label": "AI tool" });
    const detail = el("div", { class: "stack s14" });
    const draw = () => {
      picker.replaceChildren(...tools.map((t) => {
        const b = el("button", { type: "button", class: "tb", "aria-pressed": String(t === current) }, aiToolMark(t.id, "sm"), " ", t.name);
        b.addEventListener("click", () => { current = t; draw(); });
        return b;
      }));
      if (!current) { detail.replaceChildren(); return; }
      const t = current;
      const pre = el("pre", { class: "term" }, t.snippet);
      const out = el("div", { class: "stack s6" });
      const folder = el("input", { class: "in", type: "text", value: projectPath, placeholder: "Full path to a project folder", "aria-label": "Project folder", spellcheck: false });
      const rules = el("input", { type: "checkbox", checked: true });
      const rulesLabel = el("span", {});
      const addBtn = el("button", { type: "button", class: "btn pri" }, "Add to " + t.name);
      const sync = () => {
        projectPath = folder.value.trim();
        const inProject = projectPath !== "";
        rulesLabel.textContent = inProject
          ? "Also put the instructions in " + t.project_rules + " in that folder"
          : t.rules_file ? "Also put the instructions in " + t.rules_file : "";
        rules.parentNode.hidden = !inProject && !t.rules_file;
        addBtn.disabled = inProject ? !t.project_file : !t.can_write;
      };
      folder.addEventListener("input", sync);
      addBtn.addEventListener("click", () => {
        const project = folder.value.trim();
        setUp(addBtn, out, { id: t.id, project, rules: rules.checked && (project !== "" || !!t.rules_file) });
      });
      const where = t.can_write
        ? (t.file ? "Adds it to " + t.file + " for every project." : "Runs the command below for you, for every project.")
        : "This tool can’t be set up for every project from here: add it in a project folder, or copy the setup below.";
      const setupBox = el("div", { class: "inbox" },
        el("p", { class: "mute t13" }, where),
        t.project_file ? el("label", { class: "stack s6" }, el("span", { class: "faint t125" }, "In one project instead (", el("span", { class: "mono t12" }, t.project_file), ")"), folder) : null,
        el("label", { class: "check" }, rules, rulesLabel),
        el("div", { class: "hrow" }, addBtn),
        out);
      const parts = [
        el("p", { class: "mute t13 mt4" }, t.how),
        setupBox,
        el("p", { class: "faint t125" }, "Or by hand", t.file ? [": ", el("span", { class: "mono t12" }, t.file)] : null),
        pre,
        el("div", { class: "hrow" }, copyButton(t.snippet, { node: pre }),
          el("span", { class: "faint t125" }, "Then ask it: “What can you reach through incentru?”")),
      ];
      if (t.command) {
        parts.push(el("p", { class: "faint t125" }, "Or run this once in a terminal."), codeRow(t.command));
      }
      sync();
      detail.replaceChildren(...parts);
    };
    draw();

    const instr = el("pre", { class: "term tall" }, mcp.instructions || "");
    // Adds the guide to the chosen tool's rules file: in the project folder typed above, or the
    // one the tool reads in every project.
    const rulesOut = el("div", { class: "stack s6" });
    const rulesBtn = el("button", { type: "button", class: "btn" }, "Add to a rules file");
    rulesBtn.addEventListener("click", () => {
      if (!current) return;
      setUp(rulesBtn, rulesOut, { id: current.id, project: projectPath, rules_only: true });
    });
    const setup = el("section", { class: "pnl pad-l w-main stack s14", "aria-labelledby": "add" },
      el("h2", { id: "add", class: "h2" }, "Add incentru to your tool"),
      el("p", { class: "mute t13" }, "incentru is a standard MCP server: the tool starts ", el("span", { class: "mono" }, "incentru mcp"),
        " and talks to it over standard input and output. Pick yours for the exact setup."),
      picker, detail,
      el("div", { class: "inbox mt6" },
        el("p", { class: "w500" }, "Instructions for your AI tool"),
        el("p", { class: "mute t13" }, "A short guide any AI tool can follow: reach these systems through incentru, pass placeholders back unchanged, check a change before making it. Add it to the rules file of the tool chosen above: in the project folder typed there, or the one it reads in every project."),
        instr,
        el("div", { class: "hrow" }, copyButton(mcp.instructions || "", { node: instr }), rulesBtn),
        rulesOut));

    const fig = (n, label) => el("p", { class: "fig" }, el("b", {}, String(n)), el("span", { class: "faint t12" }, label));
    const toolRows = (today.tools || []).map((t) => el("p", { class: "row" }, el("span", { class: "grow" }, t.tool ? [aiToolMark(t.tool, "xs"), " "] : null, t.tool),
      el("span", { class: "faint t125" }, [ago(t.last), plural(t.requests, "request")].filter(Boolean).join(" · "))));
    const activity = el("section", { class: "pnl pad stack", "aria-labelledby": "today" },
      el("h2", { id: "today", class: "h2" }, "Today, through incentru"),
      el("div", { class: "hrow" }, fig(today.requests, "requests"), fig(today.changes, today.changes === 1 ? "change" : "changes"),
        fig(today.hidden, "values hidden"), fig(today.texts || 0, today.texts === 1 ? "text held back" : "texts held back")),
      toolRows.length ? el("div", {}, toolRows) : el("p", { class: "faint t13" }, "No AI tool has used incentru yet today."),
      el("p", { class: "faint t125" }, "Counts only. ", el("a", { href: "#activity", class: "ul" }, "See every request"), "; the log stays in ", el("span", { class: "mono t12" }, (act && act.log_path) || "activity.log"), "."));

    const gets = el("section", { class: "pnl pad", "aria-labelledby": "tools" },
      el("h2", { id: "tools", class: "h2" }, "What every tool gets"),
      el("p", { class: "gl" }, "Always"),
      el("div", {},
        el("p", { class: "row" }, el("span", { class: "grow" }, "List connections and test them")),
        el("p", { class: "row" }, el("span", { class: "grow" }, "Discover fields and search"), el("span", { class: "faint t125" }, "masked"))),
      el("p", { class: "gl" }, "Per connection"),
      el("div", {},
        el("p", { class: "row" }, el("span", { class: "grow" }, conns && conns.length ? plural(reads, "reading action") : "Reading actions"),
          el("span", { class: "faint t125" }, "masked")),
        el("p", { class: "row" }, el("span", { class: "grow" }, conns && conns.length ? plural(changes, "changing action") : "Changing actions"),
          el("span", { class: "ask t125" }, el("span", { class: "dot warn", "aria-hidden": "true" }),
            (window.App.overview() || {}).approve_changes ? "you approve each one here" : "your AI tool decides whether to ask"))),
      el("p", { class: "faint t125 mt8" }, "The same for every tool and model. Never: passwords, keys, or a way to read them."));

    return el("div", { class: "cols stretch" }, setup, el("aside", { class: "w-side stack" }, activity, gets));
  }

  window.Screens["ai-tools"] = { render };
})();
