/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// AI sessions: what AI tools worked on as placeholders, with the real values filled in. Only the
// person at this machine sees them; the AI tool never does. Each look is one entry in the
// activity log, so nothing here refreshes by itself.
(function () {
  "use strict";
  const { el, api, toast, copyButton, plural, ago, errorBox } = window.App;

  const KEEP = [[0, "Off"], [1, "1 hour"], [24, "1 day"], [168, "1 week"]];

  function keepLabel(h) {
    const k = KEEP.find(([v]) => v === h);
    return k ? k[1].toLowerCase() : plural(h, "hour");
  }

  function lockedPanel() {
    return el("section", { class: "pnl pad-l max640 stack" },
      el("h2", { class: "h2" }, "Reveals are switched off"),
      el("p", { class: "mute t13" }, "The owner of this machine switched reveals off. AI tools still work on placeholders; " +
        "nothing they received is kept here, and the Client shows no real values."));
  }

  function keepControl(v, onChange) {
    const seg = el("span", { class: "seg", role: "group", "aria-label": "Keep AI sessions for" },
      KEEP.map(([h, label]) => {
        const b = el("button", { type: "button", "aria-pressed": String(v.keep_hours === h) }, label);
        b.addEventListener("click", () => onChange(h));
        return b;
      }));
    return el("div", { class: "hrow" }, el("span", { class: "mute t13" }, "Keep for"), seg,
      KEEP.some(([h]) => h === v.keep_hours) ? null : el("span", { class: "faint t125" }, "now " + keepLabel(v.keep_hours)));
  }

  async function renderList(ctx) {
    let v = await api("GET", "/api/sessions");
    if (v.locked) {
      ctx.header({ title: "AI sessions" });
      return lockedPanel();
    }
    const wrap = el("div", { class: "stack" });
    const draw = () => {
      const clear = el("button", { type: "button", class: "btn danger", disabled: !v.sessions.length }, "Clear all");
      clear.addEventListener("click", async () => {
        if (!confirm("Delete every kept AI session from this machine?")) return;
        try {
          await api("DELETE", "/api/sessions");
          v = await api("GET", "/api/sessions");
          toast("Every kept AI session is deleted.");
          draw();
        } catch (e) { toast(e.message, true); }
      });
      ctx.header({
        title: "AI sessions",
        sub: "What AI tools worked on, with the real values filled in. Only you see them, on this machine; the AI tool never does.",
        actions: [clear],
      });
      const setKeep = async (h) => {
        if (h === 0 && v.sessions.length && !confirm("Switch reveals off? What is kept is deleted, and AI tools get no links to the Client.")) return;
        try {
          v = await api("PUT", "/api/reveal", { keep_hours: h });
          toast(h === 0 ? "Reveals are off." : "AI sessions are kept for " + keepLabel(h) + ".");
          draw();
        } catch (e) { toast(e.message, true); }
      };
      const rows = v.sessions.map((s) => el("a", { class: "row", href: "#sessions/" + s.id },
        el("span", { class: "grow" }, s.ai_tool || "AI tool"),
        el("span", { class: "faint t125" }, "started " + ago(s.started)),
        el("span", { class: "faint t125" }, "last call " + ago(s.last)),
        el("span", { class: "t125" }, plural(s.calls, "call"))));
      const body = v.keep_hours === 0
        ? el("p", { class: "faint t13" }, "Reveals are off: nothing AI tools receive is kept, and they get no links to the Client.")
        : rows.length ? el("div", {}, rows)
          : el("p", { class: "faint t13" }, "No AI session is kept yet. When an AI tool gets placeholders through incentru, its calls show up here with the real values.");
      wrap.replaceChildren(el("section", { class: "pnl pad-l w-wide stack s14" },
        keepControl(v, setKeep), body,
        el("p", { class: "faint t125" }, "Kept encrypted under this machine's local key, and deleted when the time runs out. ",
          "Opening a session records in the activity log that you saw its values (how many, never which).")));
    };
    draw();
    return wrap;
  }

  // pretty shows a revealed part: JSON as it came back from the node (indented), text as text.
  function part(label, text) {
    const pre = el("pre", { class: "term" }, text);
    return el("div", { class: "stack s6" },
      el("div", { class: "hrow" }, el("span", { class: "gl" }, label), copyButton(text, { cls: "sm", node: pre })), pre);
  }

  function badges(l) {
    const out = [];
    if (l.kind === "shown") out.push("shown");
    else out.push(l.change ? "change" : "read");
    if (l.dry_run) out.push("dry run");
    if (!l.ok) out.push("failed");
    return out.map((b) => el("span", { class: "tag" + (b === "failed" ? " bad-text" : "") }, b));
  }

  // a free text next to the summary of it the AI got, with its placeholders
  function summaryPair(s) {
    const sum = s.summary || {};
    return el("div", { class: "cols" },
      el("div", { class: "stack s4 flex1" }, el("span", { class: "gl" }, "Original text"), el("pre", { class: "term" }, s.original)),
      el("div", { class: "stack s4 flex1" }, el("span", { class: "gl" }, "Summary the AI got"),
        el("pre", { class: "term" }, [sum.intent, ...(sum.facts || []).map((f) => "- " + f),
          (sum.concerns || []).length ? "About: " + sum.concerns.join(", ") : ""].filter(Boolean).join("\n"))));
  }

  function callPanel(l, marked) {
    const where = [l.connection, l.action && l.action !== l.tool ? l.action : ""].filter(Boolean).join(" · ");
    const head = el("div", { class: "hrow" },
      el("span", { class: "mk" }, String(l.n)),
      el("span", { class: "w500 grow" }, l.kind === "shown" ? (l.title || "Shown by the AI tool") : l.tool),
      where ? el("span", { class: "faint t125" }, where) : null,
      badges(l), el("span", { class: "faint t125" }, ago(l.time)));
    const parts = [head];
    if (l.kind === "shown") {
      parts.push(part("Text", l.output || ""));
    } else {
      if (l.input) parts.push(part(l.change ? (l.dry_run ? "Change to check" : "Change") : "Asked", l.input));
      if (l.output) parts.push(part("Answer", l.output));
      for (const s of l.summaries || []) parts.push(summaryPair(s));
    }
    return el("section", { class: "pnl pad stack s14 call" + (marked ? " marked" : ""), id: "call-" + l.n }, parts);
  }

  function textReader(id) {
    const area = el("textarea", { class: "in ta", rows: 5, spellcheck: false,
      placeholder: "Paste an answer, a table or a draft from the AI tool, with its placeholders such as [name 1]." });
    const out = el("div", { class: "stack s6" });
    const fill = el("button", { type: "button", class: "btn pri" }, "Fill in");
    fill.addEventListener("click", async () => {
      fill.disabled = true;
      try {
        const r = await api("POST", "/api/sessions/" + encodeURIComponent(id) + "/text", { text: area.value });
        const pre = el("pre", { class: "term" }, r.text);
        out.replaceChildren(
          el("div", { class: "hrow" }, el("span", { class: "faint t125" }, plural(r.filled, "value") + " filled in"), copyButton(r.text, { cls: "sm", node: pre })),
          pre,
          r.unknown && r.unknown.length ? el("p", { class: "faint t125" }, "Not from this session, left as they are: " + r.unknown.join(", ")) : null);
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      } finally { fill.disabled = false; }
    });
    return el("section", { class: "pnl pad stack s14" },
      el("h2", { class: "h2" }, "Read a text from the AI tool"),
      el("p", { class: "mute t13" }, "The AI tool writes with placeholders. Paste what it wrote to read it with this session's real values."),
      area, el("div", { class: "hrow" }, fill), out);
  }

  async function renderSession(arg, ctx) {
    const [id, n] = String(arg).split("/");
    let d;
    try {
      d = await api("GET", "/api/sessions/" + encodeURIComponent(id));
    } catch (e) {
      ctx.header({ title: "AI sessions" });
      return el("div", { class: "stack max640" }, errorBox(e.message), el("p", {}, el("a", { href: "#sessions" }, "All AI sessions")));
    }
    const refresh = el("button", { type: "button", class: "btn" }, "Refresh");
    refresh.addEventListener("click", () => window.App.route());
    const clear = el("button", { type: "button", class: "btn danger" }, "Clear");
    clear.addEventListener("click", async () => {
      if (!confirm("Delete this AI session from this machine?")) return;
      try {
        await api("DELETE", "/api/sessions/" + encodeURIComponent(id));
        toast("The session is deleted.");
        location.hash = "#sessions";
      } catch (e) { toast(e.message, true); }
    });
    ctx.header({
      title: (d.ai_tool || "AI tool") + ", started " + ago(d.started),
      sub: plural(d.calls, "call") + " with " + plural(d.values, "real value") + " filled in. Only you see them; the AI tool never does.",
      actions: [el("a", { class: "btn quiet", href: "#sessions" }, "All sessions"), refresh, clear],
    });
    const mark = Number(n) || 0;
    const calls = d.lines.slice().reverse().map((l) => callPanel(l, l.n === mark));
    const view = el("div", { class: "cols stretch" },
      el("div", { class: "w-main stack" }, calls),
      el("aside", { class: "w-side stack" }, textReader(id),
        el("p", { class: "faint t125" }, "Each time you open this, the activity log records that you saw " + plural(d.values, "value") + " (never which).")));
    if (mark) {
      requestAnimationFrame(() => {
        const target = document.getElementById("call-" + mark);
        if (target) target.scrollIntoView({ block: "start" });
      });
    }
    return view;
  }

  async function render(arg, ctx) {
    return arg ? renderSession(arg, ctx) : renderList(ctx);
  }

  window.Screens.sessions = { render };
})();
