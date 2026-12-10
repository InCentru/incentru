/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// AI tools: how to add incentru to each tool, the instructions for AI tools, and today's activity.
(function () {
  "use strict";
  const { el, api, copyButton, codeRow, ago, toast, aiToolMark, t, tn, tx } = window.App;

  // The project folder typed for a tool, kept while the screen is open.
  let projectPath = "";

  // setUp asks the Client to set the tool up and shows what it did in out.
  async function setUp(btn, out, body) {
    btn.disabled = true;
    try {
      const r = await api("POST", "/api/mcp/setup", body);
      out.replaceChildren(...(r.messages || []).map((m) => el("p", { class: "li" }, window.App.icon("check", 13), el("span", {}, m))));
      toast((r.messages || [])[0] || t("Done"));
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
      title: t("AI tools"), sub: t("Use whichever you like. They all reach your systems only through incentru."),
      actions: used > 0 ? [el("span", { class: "pill" }, el("span", { class: "dot ok", "aria-hidden": "true" }), tn(used, "{n} tool used it today", "{n} tools used it today"))] : [],
    });

    let current = tools[0];
    const picker = el("div", { class: "tools", role: "group", "aria-label": t("AI tool") });
    const detail = el("div", { class: "stack s14" });
    const draw = () => {
      picker.replaceChildren(...tools.map((x) => {
        const b = el("button", { type: "button", class: "tb", "aria-pressed": String(x === current) }, aiToolMark(x.id, "sm"), " ", x.name);
        b.addEventListener("click", () => { current = x; draw(); });
        return b;
      }));
      if (!current) { detail.replaceChildren(); return; }
      const tool = current;
      const pre = el("pre", { class: "term" }, tool.snippet);
      const out = el("div", { class: "stack s6", role: "status" });
      const folder = el("input", { class: "in", type: "text", value: projectPath, placeholder: t("Full path to a project folder"), "aria-label": t("Project folder"), spellcheck: false });
      const rules = el("input", { type: "checkbox", checked: true });
      const rulesLabel = el("span", {});
      const addBtn = el("button", { type: "button", class: "btn pri" }, t("Add to {tool}", { tool: tool.name }));
      const sync = () => {
        projectPath = folder.value.trim();
        const inProject = projectPath !== "";
        rulesLabel.textContent = inProject
          ? t("Also put the instructions in {file} in that folder", { file: tool.project_rules })
          : tool.rules_file ? t("Also put the instructions in {file}", { file: tool.rules_file }) : "";
        rules.parentNode.hidden = !inProject && !tool.rules_file;
        addBtn.disabled = inProject ? !tool.project_file : !tool.can_write;
      };
      folder.addEventListener("input", sync);
      addBtn.addEventListener("click", () => {
        const project = folder.value.trim();
        setUp(addBtn, out, { id: tool.id, project, rules: rules.checked && (project !== "" || !!tool.rules_file) });
      });
      const where = tool.can_write
        ? (tool.file ? t("Adds it to {file} for every project.", { file: tool.file }) : t("Runs the command below for you, for every project."))
        : t("This tool can’t be set up for every project from here: add it in a project folder, or copy the setup below.");
      const setupBox = el("div", { class: "inbox" },
        el("p", { class: "mute t13" }, where),
        tool.project_file ? el("label", { class: "stack s6" }, el("span", { class: "faint t125" }, ...tx("In one project instead ({file})", { file: el("span", { class: "mono t12" }, tool.project_file) })), folder) : null,
        el("label", { class: "check" }, rules, rulesLabel),
        el("div", { class: "hrow" }, addBtn),
        out);
      const parts = [
        el("p", { class: "mute t13 mt4" }, tool.how),
        setupBox,
        el("p", { class: "faint t125" }, ...(tool.file ? tx("Or by hand: {file}", { file: el("span", { class: "mono t12" }, tool.file) }) : [t("Or by hand")])),
        pre,
        el("div", { class: "hrow" }, copyButton(tool.snippet, { node: pre }),
          el("span", { class: "faint t125" }, t("Then ask it: “What can you reach through incentru?”"))),
      ];
      if (tool.command) {
        parts.push(el("p", { class: "faint t125" }, t("Or run this once in a terminal.")), codeRow(tool.command));
      }
      sync();
      detail.replaceChildren(...parts);
    };
    draw();

    const instr = el("pre", { class: "term tall", tabindex: "0", role: "region", "aria-label": t("Instructions for your AI tool") }, mcp.instructions || "");
    // Adds the guide to the chosen tool's rules file: in the project folder typed above, or the
    // one the tool reads in every project.
    const rulesOut = el("div", { class: "stack s6", role: "status" });
    const rulesBtn = el("button", { type: "button", class: "btn" }, t("Add to the tool’s instructions file"));
    rulesBtn.addEventListener("click", () => {
      if (!current) return;
      setUp(rulesBtn, rulesOut, { id: current.id, project: projectPath, rules_only: true });
    });
    const setup = el("section", { class: "pnl pad-l w-main stack s14", "aria-labelledby": "add" },
      el("h2", { id: "add", class: "h2" }, t("Add incentru to your tool")),
      el("p", { class: "mute t13" }, ...tx("incentru works with any AI tool. Your tool starts {command} on this computer and talks to it there. Pick yours for the exact setup.", { command: el("span", { class: "mono" }, "incentru mcp") })),
      picker, detail,
      el("div", { class: "inbox mt6" },
        el("p", { class: "w500" }, t("Instructions for your AI tool")),
        el("p", { class: "mute t13" }, t("A short guide any AI tool can follow: reach these systems through incentru, pass placeholders back unchanged, check a change before making it. Add it to the instructions file of the tool chosen above: in the project folder typed there, or the one it reads in every project.")),
        instr,
        el("div", { class: "hrow" }, copyButton(mcp.instructions || "", { node: instr }), rulesBtn),
        rulesOut));

    const fig = (n, label) => el("p", { class: "fig" }, el("b", {}, String(n)), el("span", { class: "faint t12" }, label));
    const toolRows = (today.tools || []).map((u) => el("p", { class: "row" }, el("span", { class: "grow" }, u.tool ? [aiToolMark(u.tool, "xs"), " "] : null, u.tool),
      el("span", { class: "faint t125" }, [ago(u.last), tn(u.requests, "{n} request", "{n} requests")].filter(Boolean).join(" · "))));
    const activity = el("section", { class: "pnl pad stack", "aria-labelledby": "today" },
      el("h2", { id: "today", class: "h2" }, t("Today, through incentru")),
      el("div", { class: "hrow" }, fig(today.requests, tn(today.requests, "request", "requests")), fig(today.changes, tn(today.changes, "change", "changes")),
        fig(today.hidden, tn(today.hidden, "value hidden", "values hidden")), fig(today.texts || 0, tn(today.texts || 0, "text held back", "texts held back"))),
      toolRows.length ? el("div", {}, toolRows) : el("p", { class: "faint t13" }, t("No AI tool has used incentru yet today.")),
      el("p", { class: "faint t125" }, ...tx("Counts only. {link}; the log stays in {path}.", { link: el("a", { href: "#activity", class: "ul" }, t("See every request")), path: el("span", { class: "mono t12" }, (act && act.log_path) || "activity.log") })));

    const gets = el("section", { class: "pnl pad", "aria-labelledby": "tools" },
      el("h2", { id: "tools", class: "h2" }, t("What every tool gets")),
      el("p", { class: "gl" }, t("Always")),
      el("div", {},
        el("p", { class: "row" }, el("span", { class: "grow" }, t("List systems and test them"))),
        el("p", { class: "row" }, el("span", { class: "grow" }, t("Look up fields and search")), el("span", { class: "faint t125" }, t("values hidden")))),
      el("p", { class: "gl" }, t("For each system")),
      el("div", {},
        el("p", { class: "row" }, el("span", { class: "grow" }, conns && conns.length ? tn(reads, "{n} reading action", "{n} reading actions") : t("Reading actions")),
          el("span", { class: "faint t125" }, t("values hidden"))),
        el("p", { class: "row" }, el("span", { class: "grow" }, conns && conns.length ? tn(changes, "{n} changing action", "{n} changing actions") : t("Changing actions")),
          el("span", { class: "ask t125" }, el("span", { class: "dot warn", "aria-hidden": "true" }),
            (window.App.overview() || {}).approve_changes ? t("you approve each one here") : t("your AI tool decides whether to ask")))),
      el("p", { class: "faint t125 mt8" }, t("The same for every tool and model. Never: passwords, keys, or a way to read them.")));

    return el("div", { class: "cols stretch" }, setup, el("aside", { class: "w-side stack" }, activity, gets));
  }

  window.Screens["ai-tools"] = { render };
})();
