/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Setup: the first-run setup, four steps that end with a first request from an AI tool. Each step
// has its own address, so the browser's back button and a reload keep the place:
//   #start/tool                 1. your AI tool
//   #start/system[/<system>]    2. your first system
//   #start/privacy/<connection> 3. what your AI may see
//   #start/request/<connection> 4. your first request
// Finishing or skipping closes it; Settings opens it again.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, aiToolMark, copyButton, t, tn, tx, N_ } = window.App;

  const STEPS = [N_("Your AI tool"), N_("Your first system"), N_("What your AI may see"), N_("Your first request")];
  const RULED = ["personal", "identifier", "text", "organisational"];

  // The requests to try with the demo's invented people.
  const QUESTIONS = [
    N_("Who in Example Org has no manager?"),
    N_("Set Jonas Berg's manager to Omar Haddad, and open a helpdesk ticket for Daniel Mensah's access review."),
    N_("Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same department and show me the plan; once I approve, set the managers and add a note to each ticket saying who now owns it."),
  ];

  // Ready requests by the kind of system; {c} is the connection's name.
  const REQUESTS = [
    [["directory", "identity", "hr"], [
      N_("Using {c}, who has no manager?"),
      N_("Using {c}, list the accounts that haven't signed in for 90 days."),
      N_("Using {c}, show me everyone in the Sales group and their managers.")]],
    [["helpdesk", "issues", "assets"], [
      N_("Using {c}, which open tickets have waited longest for an answer?"),
      N_("Using {c}, sort this week's new tickets by topic."),
      N_("Using {c}, which open tickets have no one assigned?")]],
    [["website", "shop"], [
      N_("Using {c}, what changed this week?"),
      N_("Using {c}, list the orders from the last 7 days that are not shipped yet."),
      N_("Using {c}, which comments are waiting for approval?")]],
    [["chat"], [
      N_("Using {c}, what was discussed most this week?"),
      N_("Using {c}, which questions were left without an answer?"),
      N_("Using {c}, list the channels nobody wrote in for a month.")]],
    [["code"], [
      N_("Using {c}, which pull requests are waiting for a review?"),
      N_("Using {c}, list the open issues marked as bugs."),
      N_("Using {c}, what changed on the main branch this week?")]],
    [["database"], [
      N_("Using {c}, which tables are there and what does each hold?"),
      N_("Using {c}, how many records were added this month?"),
      N_("Using {c}, show me the ten newest records in the largest table.")]],
    [["mail"], [
      N_("Using {c}, which messages from this week still wait for a reply?"),
      N_("Using {c}, who wrote to us most this month?"),
      N_("Using {c}, sort the newest messages by topic.")]],
  ];
  const GENERAL = [N_("Using {c}, what can you do?"), N_("Using {c}, show me the newest records."), N_("Using {c}, which records changed this week?")];

  const enc = encodeURIComponent;
  const go = (hash) => { location.hash = hash; };
  // The gallery and the connection form draw their own header; inside the setup they don't.
  const quiet = (ctx) => ({ header: () => {}, current: ctx.current });

  // close finishes or skips the setup and goes to where.
  async function close(where, btn) {
    if (btn) btn.disabled = true;
    try {
      await api("PUT", "/api/first-run", { closed: true });
      await window.App.refreshOverview();
      go(where);
    } catch (e) {
      toast(e.message, true);
      if (btn) btn.disabled = false;
    }
  }

  function stepBar(now) {
    return el("ol", { class: "wiz", "aria-label": t("Setup steps") }, STEPS.map((label, i) =>
      el("li", { class: i === now ? "now" : i < now ? "done" : "", "aria-current": i === now ? "step" : null },
        i < now ? el("span", { class: "num done" }, icon("check", 13, 2.4)) : el("span", { class: "num" + (i === now ? " now" : "") }, String(i + 1)),
        el("span", {}, t(label)))));
  }

  // page is one step: the step bar, its panels, and Back and Continue at the bottom.
  function page(now, parts, back, next) {
    return el("div", { class: "stack wiz-page" }, stepBar(now), ...parts,
      el("div", { class: "hrow wiz-nav" },
        back ? el("a", { class: "btn quiet", href: back }, t("Back")) : null,
        el("span", { class: "flex1" }), next || null));
  }

  async function render(arg, ctx) {
    const o = await window.App.refreshOverview();
    const skip = el("button", { type: "button", class: "btn quiet" }, t("Skip setup"));
    skip.addEventListener("click", () => close("#home", skip));
    ctx.header({ title: t("Get started"), sub: t("Four short steps to your first request"), actions: o.first_run_closed ? [] : [skip] });
    const parts = (arg || "").split("/");
    const rest = parts.slice(1).join("/");
    switch (parts[0]) {
      case "system": return systemStep(rest, ctx);
      case "privacy": return rest ? privacyStep(rest) : systemStep("", ctx);
      case "request": return rest ? requestStep(rest, ctx) : systemStep("", ctx);
      default: return toolStep();
    }
  }

  // ---- 1. your AI tool

  async function toolStep() {
    const mcp = await api("GET", "/api/mcp");
    const tools = (mcp.tools || []).filter((tool) => tool.id !== "generic");
    const generic = (mcp.tools || []).find((tool) => tool.id === "generic");
    const found = tools.filter((tool) => tool.installed || tool.configured);
    const others = tools.filter((tool) => !tool.installed && !tool.configured);

    const row = (tool) => {
      const out = el("div", { class: "stack s6", "aria-live": "polite" });
      const state = el("span", { class: "faint t125" }, tool.configured ? t("Ready: incentru is added") : tool.installed ? t("Found on this computer") : t("Not found on this computer"));
      const restart = () => el("p", { class: "note" }, icon("chevron", 13), el("span", {}, t("Now restart {name}.", { name: tool.name }) + " " + (tool.restart || "")));
      let action;
      if (tool.can_write) {
        action = el("button", { type: "button", class: "btn" + (tool.configured ? "" : " pri") }, tool.configured ? t("Set up again") : t("Set up {name}", { name: tool.name }));
        action.addEventListener("click", async () => {
          action.disabled = true;
          try {
            await api("POST", "/api/mcp/setup", { id: tool.id, rules: false });
            state.textContent = t("Ready: incentru is added");
            action.className = "btn";
            action.textContent = t("Set up again");
            out.replaceChildren(el("p", { class: "li" }, icon("check", 13), el("span", {}, t("incentru is added to {name}.", { name: tool.name }))), restart());
          } catch (e) {
            out.replaceChildren(errorBox(e.message));
          } finally {
            action.disabled = false;
          }
        });
      } else {
        action = el("span", { class: "faint t125" }, t("Add it by hand"));
      }
      if (!tool.can_write) {
        out.append(el("p", { class: "mute t13" }, tool.how), el("div", { class: "hrow" }, el("pre", { class: "detail flex1" }, tool.snippet), copyButton(tool.snippet, { cls: "sm" })));
      }
      return el("div", { class: "trow stack s6" },
        el("div", { class: "hrow" }, aiToolMark(tool.name), el("span", { class: "flex1 stack s4" }, el("span", { class: "w500" }, tool.name), state), action), out);
    };

    const genericRow = generic ? el("div", { class: "trow stack s6" },
      el("span", { class: "w500" }, t("Another AI tool")),
      el("p", { class: "mute t13" }, t("Most AI tools have a place in their settings for tools they can use. Paste this there.")),
      el("div", { class: "hrow" }, el("pre", { class: "detail flex1" }, generic.snippet), copyButton(generic.snippet, { cls: "sm" }))) : null;

    const more = el("details", { class: "stack s10", open: found.length === 0 },
      el("summary", { class: "w500 t13" }, t("Other AI tools")), ...others.map(row), genericRow);

    const panel = el("section", { class: "pnl pad stack s14", "aria-labelledby": "s1" },
      el("h2", { id: "s1", class: "h2 xl" }, t("Which AI tool do you use?")),
      el("p", { class: "mute max640" }, t("incentru lets your AI tool work with your systems without seeing the people in them or your passwords. Pick your tool and incentru adds itself to it.")),
      found.length ? el("div", { class: "stack s10" }, ...found.map(row)) :
        el("p", { class: "t13" }, t("No AI tool was found on this computer. Pick yours below, or install one first.")),
      more,
      el("p", { class: "faint t125" }, ...tx("Moving from another computer? {link}.", { link: el("a", { class: "ul", href: "#data/import" }, t("Bring your setup in")) })));

    return page(0, [panel], null, el("a", { class: "btn pri", href: "#start/system" }, t("Continue")));
  }

  // ---- 2. your first system

  async function systemStep(key, ctx) {
    const next = (name) => "#start/privacy/" + enc(name);
    const opts = { base: "#start/system/", next };
    if (key) {
      const form = await window.Screens.connect.render(key, quiet(ctx), opts);
      return page(1, [form], "#start/system", null);
    }
    const conns = (await api("GET", "/api/connections").catch(() => [])) || [];
    const parts = [];
    if (conns.length) {
      parts.push(el("section", { class: "pnl pad stack s10", "aria-labelledby": "s2a" },
        el("h2", { id: "s2a", class: "h2" }, t("Use a system you have connected")),
        el("div", { class: "hrow" }, conns.map((c) => el("a", { class: "btn", href: next(c.name) }, c.name)))));
    }
    const tryBtn = el("button", { type: "button", class: "btn pri" }, t("Try it with Example Org"));
    const tryOut = el("div", { "aria-live": "polite" });
    tryBtn.addEventListener("click", async () => {
      tryBtn.disabled = true;
      tryBtn.textContent = t("Starting…");
      try {
        const d = await api("POST", "/api/demo/start");
        window.App.connectionsChanged();
        go(next(d.directory_name));
      } catch (e) {
        tryOut.replaceChildren(errorBox(e.message));
        tryBtn.disabled = false;
        tryBtn.textContent = t("Try it with Example Org");
      }
    });
    parts.push(el("section", { class: "pnl pad stack s10", "aria-labelledby": "s2b" },
      el("h2", { id: "s2b", class: "h2" }, t("No system at hand?")),
      el("p", { class: "mute t13 max640" }, t("Try it with Example Org: a sample staff directory and helpdesk with invented people. They run on this computer while the Client is open and touch nothing of yours.")),
      el("div", { class: "hrow" }, tryBtn), tryOut));
    const gallery = await window.Screens.connect.render(null, quiet(ctx), opts);
    parts.push(el("section", { class: "stack s14", "aria-labelledby": "s2c" },
      el("h2", { id: "s2c", class: "h2 xl" }, t("Connect your own system")),
      el("p", { class: "mute max640" }, t("Pick the system your AI should work with, such as your website, staff directory or helpdesk. incentru asks only for what it needs to sign in, and keeps it on this computer.")),
      gallery));
    return page(1, parts, "#start/tool", null);
  }

  // ---- 3. what your AI may see

  async function privacyStep(conn) {
    const m = await api("GET", "/api/masking");
    const presets = (m.presets || []).filter((p) => p.allowed);
    const sys = (m.connections || []).find((c) => c.name === conn) || {};
    const rec = sys.recommended || null;
    const keep = {
      level: m.level, plain: (m.plain || []).slice(), flows: m.flows || [], classes: m.classes || [],
      exceptions: (m.exceptions || []).map((e) => ({ field: e.field, rule: e.rule, connection: e.connection || "" })),
      classRules: (m.class_rules || []).map((r) => ({ class: r.class, rule: r.rule, connection: r.connection || "" })),
    };
    let chosen = (rec && presets.find((p) => p.key === rec.preset)) || presets.find((p) => p.key === "hide-people") || presets[0];
    const suggested = chosen;

    // body is the saved settings with this connection following the chosen preset.
    const body = () => {
      let rules = keep.classRules.filter((r) => r.connection !== conn);
      let exceptions = keep.exceptions;
      if (rec && chosen && chosen.key === rec.preset) {
        rules = rules.concat(rec.class_rules.map((r) => ({ class: r.class, rule: r.rule, connection: conn })));
        const fields = new Set(rec.exceptions.map((e) => e.field));
        exceptions = exceptions.filter((e) => e.connection !== conn || !fields.has(e.field))
          .concat(rec.exceptions.map((e) => ({ field: e.field, rule: e.rule, connection: conn })));
      } else if (chosen) {
        rules = rules.concat(RULED.map((c) => ({ class: c, rule: chosen.rules[c], connection: conn })));
      }
      return { level: keep.level, plain: keep.plain, exceptions, flows: keep.flows, classes: keep.classes, class_rules: rules };
    };

    const choices = el("div", { class: "hrow" });
    const drawChoices = () => choices.replaceChildren(...presets.map((p) => {
      const b = el("button", { type: "button", class: "lv", "aria-pressed": String(p === chosen) },
        el("span", { class: "t" }, p.title, p === suggested ? el("span", { class: "tag" }, t("recommended")) : null),
        el("span", { class: "d" }, p.help));
      b.addEventListener("click", () => { chosen = p; drawChoices(); preview(); });
      return b;
    }));
    drawChoices();

    const cmp = el("div", { class: "cmp", role: "table", "aria-label": t("What stays on this computer and what your AI gets") });
    const previewNote = el("p", { class: "faint t125" });
    let record = null, seq = 0;
    try {
      const s = await api("POST", "/api/connections/" + enc(conn) + "/sample", { action: "" });
      // the fullest record shows the most of what the AI gets
      for (const r of (s && s.records) || []) if (!record || Object.keys(r).length > Object.keys(record).length) record = r;
    } catch (e) { /* the preview uses an invented record */ }
    const show = (v) => (typeof v === "string" ? v : JSON.stringify(v));
    const cell = (out) => {
      if (out === undefined || out === null) return el("span", { class: "faint t125 italic" }, t("left out"));
      if (typeof out === "string" && /^\[[^\]]*\]$/.test(out)) return el("span", { class: "ph" }, out);
      if (out && typeof out === "object" && typeof out.text === "string") return el("span", { class: "ph" }, out.text);
      if (out && typeof out === "object" && typeof out.untrusted_text === "string") return el("span", { class: "mono" }, out.untrusted_text);
      // a list the AI gets in part: the first values and how many more there are
      if (out && typeof out === "object" && Array.isArray(out.rows)) {
        const items = out.rows.flat().map(show);
        const more = (out.count || 0) - out.rows.length;
        return el("span", { class: "mono" }, more > 0 ? t("{items} and {more} more", { items: items.join(", "), more }) : items.join(", "));
      }
      return el("span", { class: "mono" }, show(out));
    };
    async function preview() {
      const n = ++seq;
      try {
        const p = await api("POST", "/api/masking/preview", Object.assign(body(), { connection: conn }, record ? { record } : {}));
        if (n !== seq) return;
        const rows = [el("div", { class: "tr", role: "row" },
          el("span", { class: "hd", role: "columnheader" }, t("Field")), el("span", { class: "hd", role: "columnheader" }, t("Stays on this computer")),
          el("span", { class: "hd", "aria-hidden": "true" }), el("span", { class: "hd", role: "columnheader" }, t("Your AI gets")))];
        for (const [field, src] of Object.entries(p.example || {})) {
          rows.push(el("div", { class: "tr", role: "row" },
            el("span", { class: "mono", role: "cell" }, field), el("span", { class: "mono mute", role: "cell" }, show(src)),
            el("span", { class: "faint", "aria-hidden": "true" }, "→"), el("span", { role: "cell" }, cell((p.masked || {})[field]))));
        }
        cmp.replaceChildren(...rows);
        previewNote.textContent = record ? t("One record from {system}, read on this computer just now.", { system: conn }) : t("An invented record, as {system} might hold it.", { system: conn });
      } catch (e) {
        if (n === seq) cmp.replaceChildren(errorBox(e.message));
      }
    }
    await preview();

    const save = el("button", { type: "button", class: "btn pri" }, t("Continue"));
    save.addEventListener("click", async () => {
      save.disabled = true;
      try {
        await api("PUT", "/api/masking", body());
        await window.App.refreshOverview();
        go("#start/request/" + enc(conn));
      } catch (e) {
        toast(e.message, true);
        save.disabled = false;
      }
    });

    const panel = el("section", { class: "pnl pad stack s14", "aria-labelledby": "s3" },
      el("h2", { id: "s3", class: "h2 xl" }, t("What may your AI see from {system}?", { system: conn })),
      el("p", { class: "mute max640" }, t("incentru hides the rest on this computer before anything reaches your AI. Hidden values are replaced by stand-ins such as [name 1], so your AI can still work with them. You can change this any time under Privacy.")),
      choices,
      el("div", { class: "stack s6" }, el("h3", { class: "lab" }, t("What your AI gets")), previewNote, cmp));
    return page(2, [panel], "#start/system", save);
  }

  // ---- 4. your first request

  async function requestStep(conn, ctx) {
    const [demo, conns, connectors] = await Promise.all([
      api("GET", "/api/demo").catch(() => ({})),
      api("GET", "/api/connections").catch(() => []),
      api("GET", "/api/connectors").catch(() => []),
    ]);
    const isDemo = demo && (demo.directory_name === conn || demo.api_name === conn);
    let list = QUESTIONS.map((q) => t(q));
    if (!isDemo) {
      const c = (conns || []).find((x) => x.name === conn) || {};
      const k = (connectors || []).find((x) => x.key === c.connector) || {};
      const hit = REQUESTS.find(([cats]) => cats.includes(k.category));
      list = (hit ? hit[1] : GENERAL).map((q) => t(q).replace("{c}", conn));
    }

    const asks = el("div", { class: "stack s10" }, list.map((q) =>
      el("div", { class: "hrow trow" }, el("span", { class: "flex1" }, q), copyButton(q, { cls: "sm" }))));

    const finish = el("button", { type: "button", class: "btn" }, t("Finish without trying"));
    finish.addEventListener("click", () => close("#home", finish));
    const live = el("div", { class: "stack s10", "aria-live": "polite" },
      el("p", { class: "li faint" }, icon("flow", 13), el("span", {}, t("Waiting for your AI tool… Paste one of the requests above into it."))));

    const parts = [el("section", { class: "pnl pad stack s14", "aria-labelledby": "s4" },
      el("h2", { id: "s4", class: "h2 xl" }, t("Ask your AI something")),
      el("p", { class: "mute max640" }, t("Open your AI tool, start a new chat and paste one of these. Your AI asks incentru, and incentru answers with the people and private details hidden.")),
      asks),
    el("section", { class: "pnl pad stack s10", "aria-labelledby": "s4b" },
      el("h2", { id: "s4b", class: "h2" }, t("Your AI's requests")), live)];

    const log = isDemo ? el("div", { class: "term tall", "aria-live": "off" }, t("No requests yet.")) : null;
    if (log) {
      parts.push(el("section", { class: "pnl pad stack s10", "aria-labelledby": "s4c" },
        el("h2", { id: "s4c", class: "h2" }, t("What Example Org's systems receive")),
        el("p", { class: "mute t13" }, t("incentru does the work on this computer with the names themselves. Your AI only sees stand-ins such as [name 1]. You can stop the demo under Settings.")), log));
    }

    // count is how many requests AI tools have made: the sessions' calls, or today's activity
    // when the sessions are not kept.
    const count = async () => {
      const s = await api("GET", "/api/sessions").catch(() => null);
      if (s && !s.locked && (s.sessions || []).length) {
        const newest = s.sessions.reduce((a, b) => (String(b.last) > String(a.last) ? b : a));
        return { n: s.sessions.reduce((sum, x) => sum + (x.calls || 0), 0), newest };
      }
      const a = await api("GET", "/api/activity").catch(() => null);
      return { n: (a && a.today && a.today.requests) || 0, newest: null };
    };
    const base = (await count()).n;
    let arrived = false;
    const clock = (ts) => { const d = new Date(ts); return isNaN(d) ? "" : d.toLocaleTimeString(); };
    const timer = setInterval(async () => {
      if (!ctx.current() || !live.isConnected) { clearInterval(timer); return; }
      try {
        if (log) {
          const d = await api("GET", "/api/demo");
          const lines = (d && d.lines) || [];
          log.textContent = lines.length ? lines.map((l) => clock(l.time) + "  " + l.text).join("\n") : t("No requests yet.");
          log.scrollTop = log.scrollHeight;
        }
        const c = await count();
        if (c.n <= base) return;
        const n = c.n - base;
        const who = c.newest && c.newest.ai_tool ? c.newest.ai_tool.split(/[-_]/).map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(" ") : t("Your AI tool");
        if (!arrived) {
          arrived = true;
          finish.textContent = t("Finish");
          finish.className = "btn pri";
        }
        live.replaceChildren(
          el("div", { class: "hrow" }, aiToolMark(who), el("span", { class: "w500 flex1" }, n === 1 ? t("{who} asked incentru once. It works.", { who }) : t("{who} asked incentru {n} times. It works.", { who, n }))),
          c.newest ? el("div", { class: "hrow" }, el("a", { class: "btn", href: "#sessions/" + enc(c.newest.id) }, t("See what it asked"))) : null);
      } catch (e) { /* the next poll tries again */ }
    }, 2000);

    return page(3, parts, "#start/privacy/" + enc(conn), finish);
  }

  window.Screens.start = { render };
})();
