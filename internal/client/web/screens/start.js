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
  const { el, icon, api, toast, errorBox, aiToolMark, copyButton } = window.App;

  const STEPS = ["Your AI tool", "Your first system", "What your AI may see", "Your first request"];
  const RULED = ["personal", "identifier", "text", "organisational"];

  // The requests to try with the demo's invented people.
  const QUESTIONS = [
    "Who in Example Org has no manager?",
    "Set Jonas Berg's manager to Omar Haddad, and open a helpdesk ticket for Daniel Mensah's access review.",
    "Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same department and show me the plan; once I approve, set the managers and add a note to each ticket saying who now owns it.",
  ];

  // Ready requests by the kind of system; {c} is the connection's name.
  const REQUESTS = [
    [["directory", "identity", "hr"], [
      "Using {c}, who has no manager?",
      "Using {c}, list the accounts that haven't signed in for 90 days.",
      "Using {c}, show me everyone in the Sales group and their managers."]],
    [["helpdesk", "issues", "assets"], [
      "Using {c}, which open tickets have waited longest for an answer?",
      "Using {c}, sort this week's new tickets by topic.",
      "Using {c}, which open tickets have no one assigned?"]],
    [["website", "shop"], [
      "Using {c}, what changed this week?",
      "Using {c}, list the orders from the last 7 days that are not shipped yet.",
      "Using {c}, which comments are waiting for approval?"]],
    [["chat"], [
      "Using {c}, what was discussed most this week?",
      "Using {c}, which questions were left without an answer?",
      "Using {c}, list the channels nobody wrote in for a month."]],
    [["code"], [
      "Using {c}, which pull requests are waiting for a review?",
      "Using {c}, list the open issues marked as bugs.",
      "Using {c}, what changed on the main branch this week?"]],
    [["database"], [
      "Using {c}, which tables are there and what does each hold?",
      "Using {c}, how many records were added this month?",
      "Using {c}, show me the ten newest records in the largest table."]],
    [["mail"], [
      "Using {c}, which messages from this week still wait for a reply?",
      "Using {c}, who wrote to us most this month?",
      "Using {c}, sort the newest messages by topic."]],
  ];
  const GENERAL = ["Using {c}, what can you do?", "Using {c}, show me the newest records.", "Using {c}, which records changed this week?"];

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
    return el("ol", { class: "wiz", "aria-label": "Setup steps" }, STEPS.map((label, i) =>
      el("li", { class: i === now ? "now" : i < now ? "done" : "", "aria-current": i === now ? "step" : null },
        i < now ? el("span", { class: "num done" }, icon("check", 13, 2.4)) : el("span", { class: "num" + (i === now ? " now" : "") }, String(i + 1)),
        el("span", {}, label))));
  }

  // page is one step: the step bar, its panels, and Back and Continue at the bottom.
  function page(now, parts, back, next) {
    return el("div", { class: "stack wiz-page" }, stepBar(now), ...parts,
      el("div", { class: "hrow wiz-nav" },
        back ? el("a", { class: "btn quiet", href: back }, "Back") : null,
        el("span", { class: "flex1" }), next || null));
  }

  async function render(arg, ctx) {
    const o = await window.App.refreshOverview();
    const skip = el("button", { type: "button", class: "btn quiet" }, "Skip setup");
    skip.addEventListener("click", () => close("#home", skip));
    ctx.header({ title: "Get started", sub: "Four short steps to your first request", actions: o.first_run_closed ? [] : [skip] });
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
    const tools = (mcp.tools || []).filter((t) => t.id !== "generic");
    const generic = (mcp.tools || []).find((t) => t.id === "generic");
    const found = tools.filter((t) => t.installed || t.configured);
    const others = tools.filter((t) => !t.installed && !t.configured);

    const row = (t) => {
      const out = el("div", { class: "stack s6", "aria-live": "polite" });
      const state = el("span", { class: "faint t125" }, t.configured ? "Ready: incentru is added" : t.installed ? "Found on this computer" : "Not found on this computer");
      const restart = () => el("p", { class: "note" }, icon("chevron", 13), el("span", {}, "Now restart " + t.name + ". " + (t.restart || "")));
      let action;
      if (t.can_write) {
        action = el("button", { type: "button", class: "btn" + (t.configured ? "" : " pri") }, t.configured ? "Set up again" : "Set up " + t.name);
        action.addEventListener("click", async () => {
          action.disabled = true;
          try {
            await api("POST", "/api/mcp/setup", { id: t.id, rules: false });
            state.textContent = "Ready: incentru is added";
            action.className = "btn";
            action.textContent = "Set up again";
            out.replaceChildren(el("p", { class: "li" }, icon("check", 13), el("span", {}, "incentru is added to " + t.name + ".")), restart());
          } catch (e) {
            out.replaceChildren(errorBox(e.message));
          } finally {
            action.disabled = false;
          }
        });
      } else {
        action = el("span", { class: "faint t125" }, "Add it by hand");
      }
      if (!t.can_write) {
        out.append(el("p", { class: "mute t13" }, t.how), el("div", { class: "hrow" }, el("pre", { class: "detail flex1" }, t.snippet), copyButton(t.snippet, { cls: "sm" })));
      }
      return el("div", { class: "trow stack s6" },
        el("div", { class: "hrow" }, aiToolMark(t.name), el("span", { class: "flex1 stack s4" }, el("span", { class: "w500" }, t.name), state), action), out);
    };

    const genericRow = generic ? el("div", { class: "trow stack s6" },
      el("span", { class: "w500" }, "Another AI tool"),
      el("p", { class: "mute t13" }, "Most AI tools have a place in their settings for tools they can use. Paste this there."),
      el("div", { class: "hrow" }, el("pre", { class: "detail flex1" }, generic.snippet), copyButton(generic.snippet, { cls: "sm" }))) : null;

    const more = el("details", { class: "stack s10", open: found.length === 0 },
      el("summary", { class: "w500 t13" }, "Other AI tools"), ...others.map(row), genericRow);

    const panel = el("section", { class: "pnl pad stack s14", "aria-labelledby": "s1" },
      el("h2", { id: "s1", class: "h2 xl" }, "Which AI tool do you use?"),
      el("p", { class: "mute max640" }, "incentru lets your AI tool work with your systems without seeing the people in them or your passwords. Pick your tool and incentru adds itself to it."),
      found.length ? el("div", { class: "stack s10" }, ...found.map(row)) :
        el("p", { class: "t13" }, "No AI tool was found on this computer. Pick yours below, or install one first."),
      more,
      el("p", { class: "faint t125" }, "Moving from another computer? ", el("a", { class: "ul", href: "#data/import" }, "Bring your setup in"), "."));

    return page(0, [panel], null, el("a", { class: "btn pri", href: "#start/system" }, "Continue"));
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
        el("h2", { id: "s2a", class: "h2" }, "Use a system you have connected"),
        el("div", { class: "hrow" }, conns.map((c) => el("a", { class: "btn", href: next(c.name) }, c.name)))));
    }
    const tryBtn = el("button", { type: "button", class: "btn pri" }, "Try it with Example Org");
    const tryOut = el("div", { "aria-live": "polite" });
    tryBtn.addEventListener("click", async () => {
      tryBtn.disabled = true;
      tryBtn.textContent = "Starting…";
      try {
        const d = await api("POST", "/api/demo/start");
        window.App.connectionsChanged();
        go(next(d.directory_name));
      } catch (e) {
        tryOut.replaceChildren(errorBox(e.message));
        tryBtn.disabled = false;
        tryBtn.textContent = "Try it with Example Org";
      }
    });
    parts.push(el("section", { class: "pnl pad stack s10", "aria-labelledby": "s2b" },
      el("h2", { id: "s2b", class: "h2" }, "No system at hand?"),
      el("p", { class: "mute t13 max640" }, "Try it with Example Org: a sample staff directory and helpdesk with invented people. They run on this computer while the Client is open and touch nothing of yours."),
      el("div", { class: "hrow" }, tryBtn), tryOut));
    const gallery = await window.Screens.connect.render(null, quiet(ctx), opts);
    parts.push(el("section", { class: "stack s14", "aria-labelledby": "s2c" },
      el("h2", { id: "s2c", class: "h2 xl" }, "Connect your own system"),
      el("p", { class: "mute max640" }, "Pick the system your AI should work with, such as your website, staff directory or helpdesk. incentru asks only for what it needs to sign in, and keeps it on this computer."),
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
        el("span", { class: "t" }, p.title, p === suggested ? el("span", { class: "tag" }, "recommended") : null),
        el("span", { class: "d" }, p.help));
      b.addEventListener("click", () => { chosen = p; drawChoices(); preview(); });
      return b;
    }));
    drawChoices();

    const cmp = el("div", { class: "cmp", role: "table", "aria-label": "What stays on this computer and what your AI gets" });
    const previewNote = el("p", { class: "faint t125" });
    let record = null, seq = 0;
    try {
      const s = await api("POST", "/api/connections/" + enc(conn) + "/sample", { action: "" });
      // the fullest record shows the most of what the AI gets
      for (const r of (s && s.records) || []) if (!record || Object.keys(r).length > Object.keys(record).length) record = r;
    } catch (e) { /* the preview uses an invented record */ }
    const show = (v) => (typeof v === "string" ? v : JSON.stringify(v));
    const cell = (out) => {
      if (out === undefined || out === null) return el("span", { class: "faint t125 italic" }, "left out");
      if (typeof out === "string" && /^\[[^\]]*\]$/.test(out)) return el("span", { class: "ph" }, out);
      if (out && typeof out === "object" && typeof out.text === "string") return el("span", { class: "ph" }, out.text);
      if (out && typeof out === "object" && typeof out.untrusted_text === "string") return el("span", { class: "mono" }, out.untrusted_text);
      // a list the AI gets in part: the first values and how many more there are
      if (out && typeof out === "object" && Array.isArray(out.rows)) {
        const items = out.rows.flat().map(show);
        const more = (out.count || 0) - out.rows.length;
        return el("span", { class: "mono" }, items.join(", ") + (more > 0 ? " and " + more + " more" : ""));
      }
      return el("span", { class: "mono" }, show(out));
    };
    async function preview() {
      const n = ++seq;
      try {
        const p = await api("POST", "/api/masking/preview", Object.assign(body(), { connection: conn }, record ? { record } : {}));
        if (n !== seq) return;
        const rows = [
          el("span", { class: "hd", role: "columnheader" }, "Field"), el("span", { class: "hd", role: "columnheader" }, "Stays on this computer"),
          el("span", { class: "hd", "aria-hidden": "true" }), el("span", { class: "hd", role: "columnheader" }, "Your AI gets"),
        ];
        for (const [field, src] of Object.entries(p.example || {})) {
          rows.push(el("span", { class: "mono", role: "cell" }, field), el("span", { class: "mono mute", role: "cell" }, show(src)),
            el("span", { class: "faint", "aria-hidden": "true" }, "→"), el("span", { role: "cell" }, cell((p.masked || {})[field])));
        }
        cmp.replaceChildren(...rows);
        previewNote.textContent = record ? "One record from " + conn + ", read on this computer just now." : "An invented record, as " + conn + " might hold it.";
      } catch (e) {
        if (n === seq) cmp.replaceChildren(errorBox(e.message));
      }
    }
    await preview();

    const save = el("button", { type: "button", class: "btn pri" }, "Continue");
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
      el("h2", { id: "s3", class: "h2 xl" }, "What may your AI see from " + conn + "?"),
      el("p", { class: "mute max640" }, "incentru hides the rest on this computer before anything reaches your AI. Hidden values are replaced by stand-ins such as [name 1], so your AI can still work with them. You can change this any time under Privacy."),
      choices,
      el("div", { class: "stack s6" }, el("h3", { class: "lab" }, "What your AI gets"), previewNote, cmp));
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
    let list = QUESTIONS;
    if (!isDemo) {
      const c = (conns || []).find((x) => x.name === conn) || {};
      const k = (connectors || []).find((x) => x.key === c.connector) || {};
      const hit = REQUESTS.find(([cats]) => cats.includes(k.category));
      list = (hit ? hit[1] : GENERAL).map((q) => q.replace("{c}", conn));
    }

    const asks = el("div", { class: "stack s10" }, list.map((q) =>
      el("div", { class: "hrow trow" }, el("span", { class: "flex1" }, q), copyButton(q, { cls: "sm" }))));

    const finish = el("button", { type: "button", class: "btn" }, "Finish without trying");
    finish.addEventListener("click", () => close("#home", finish));
    const live = el("div", { class: "stack s10", "aria-live": "polite" },
      el("p", { class: "li faint" }, icon("flow", 13), el("span", {}, "Waiting for your AI tool… Paste one of the requests above into it.")));

    const parts = [el("section", { class: "pnl pad stack s14", "aria-labelledby": "s4" },
      el("h2", { id: "s4", class: "h2 xl" }, "Ask your AI something"),
      el("p", { class: "mute max640" }, "Open your AI tool, start a new chat and paste one of these. Your AI asks incentru, and incentru answers with the people and private details hidden."),
      asks),
    el("section", { class: "pnl pad stack s10", "aria-labelledby": "s4b" },
      el("h2", { id: "s4b", class: "h2" }, "Your AI's requests"), live)];

    const log = isDemo ? el("div", { class: "term tall", "aria-live": "off" }, "No requests yet.") : null;
    if (log) {
      parts.push(el("section", { class: "pnl pad stack s10", "aria-labelledby": "s4c" },
        el("h2", { id: "s4c", class: "h2" }, "What Example Org's systems receive"),
        el("p", { class: "mute t13" }, "incentru does the work on this computer with the names themselves. Your AI only sees stand-ins such as [name 1]. You can stop the demo under Settings."), log));
    }

    // count is how many requests AI tools have made: the sessions' calls, or today's activity
    // when the sessions are not kept.
    const count = async () => {
      const s = await api("GET", "/api/sessions").catch(() => null);
      if (s && !s.locked && (s.sessions || []).length) {
        const newest = s.sessions.reduce((a, b) => (String(b.last) > String(a.last) ? b : a));
        return { n: s.sessions.reduce((t, x) => t + (x.calls || 0), 0), newest };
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
          log.textContent = lines.length ? lines.map((l) => clock(l.time) + "  " + l.text).join("\n") : "No requests yet.";
          log.scrollTop = log.scrollHeight;
        }
        const c = await count();
        if (c.n <= base) return;
        const n = c.n - base;
        const who = c.newest && c.newest.ai_tool ? c.newest.ai_tool.split(/[-_]/).map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(" ") : "Your AI tool";
        if (!arrived) {
          arrived = true;
          finish.textContent = "Finish";
          finish.className = "btn pri";
        }
        live.replaceChildren(
          el("div", { class: "hrow" }, aiToolMark(who), el("span", { class: "w500 flex1" }, who + " asked incentru " + (n === 1 ? "once" : n + " times") + ". It works.")),
          c.newest ? el("div", { class: "hrow" }, el("a", { class: "btn", href: "#sessions/" + enc(c.newest.id) }, "See what it asked")) : null);
      } catch (e) { /* the next poll tries again */ }
    }, 2000);

    return page(3, parts, "#start/privacy/" + enc(conn), finish);
  }

  window.Screens.start = { render };
})();
