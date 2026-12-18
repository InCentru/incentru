/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Approvals: the changes AI tools asked for that wait for your yes. With approve_changes on,
// incentru runs no change until you approve it here; the AI tool then calls again and the change
// runs once. The list shows each waiting change in one sentence, with its first field now and
// after, and refreshes itself; several can be approved or rejected at once. Opening a change shows
// everything it sets, with the actual names, and records that in the activity log.
(function () {
  "use strict";
  const { el, api, toast, copyButton, ago, errorBox, aiToolMark, connectionMark } = window.App;

  const STATES = { pending: N_("waiting for you"), approved: N_("approved"), rejected: N_("rejected"), used: N_("approved and done") }
  const stateName = (st) => STATES[st] ? t(STATES[st]) : st;
  const POLL = 5000;

  // phone reports that this device may only approve changes: it never links elsewhere.
  const phone = () => window.incentruScope === "approvals";
  const mark = (name) => phone() ? null : [connectionMark(name, "xs"), " "];

  function left(expires) {
    const ms = new Date(expires).getTime() - Date.now();
    if (ms <= 0) return t("expired");
    const min = Math.ceil(ms / 60000);
    if (min > 90) return tn(Math.round(min / 60), "{n} hour left", "{n} hours left");
    return tn(min, "{n} minute left", "{n} minutes left");
  }

  function clock(ts) {
    const d = new Date(ts);
    return isNaN(d) ? "" : d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  }

  function who(c) {
    return c.routine || c.ai_tool_name || c.ai_tool || t("Your AI tool");
  }

  // humanize turns an action's key into words: set_password → "Set password".
  function humanize(key) {
    const s = String(key || "").replace(/[_.-]+/g, " ").replace(/([a-z])([A-Z])/g, "$1 $2").trim().toLowerCase();
    return s ? s.charAt(0).toUpperCase() + s.slice(1) : "";
  }

  // sentence is what the change does, in one line.
  function sentence(c) {
    if (c.summary) return c.summary;
    const what = humanize(c.action) || t("A change");
    return c.connection ? t("{what} in {system}", { what, system: c.connection }) : what;
  }

  // send decides the changes ids at once: "approve" or "reject", with the reason the AI tool reads.
  // It tells how it went and resolves to the results, one per change.
  async function send(ids, choice, reason) {
    const out = await api("POST", "/api/approvals/decide", { ids, decision: choice, reason: reason || "" });
    const results = out.results || [];
    const done = results.filter((r) => !r.error).length;
    const failed = results.filter((r) => r.error);
    const byRoutine = results.filter((r) => !r.error).every((r) => r.routine);
    if (done && byRoutine && choice === "approve") {
      toast(done === 1 ? t("Approved. The routine goes ahead now.") : tn(done, "{n} change approved: the routine goes ahead now.", "{n} changes approved: the routines go ahead now."));
    } else if (done) {
      toast(choice === "approve"
        ? (done === 1 ? t("Approved: your AI tool can go ahead once.") : tn(done, "{n} change approved: your AI tool can go ahead once with each.", "{n} changes approved: your AI tool can go ahead once with each."))
        : (done === 1 ? t("Rejected: nothing was changed.") : tn(done, "{n} change rejected: nothing was changed.", "{n} changes rejected: nothing was changed.")));
    }
    if (failed.length) {
      toast(failed.length === 1 ? t("One change was not decided: {error}", { error: failed[0].error })
        : tn(failed.length, "{n} change was not decided: {error}", "{n} changes were not decided: {error}", { error: failed[0].error }), true);
    }
    return results;
  }

  // rejectPanel asks why the changes ids are rejected, then rejects them. onDone runs once they are
  // decided, onCancel when the person keeps them.
  function rejectPanel(ids, onDone, onCancel) {
    const area = el("textarea", { id: "reject-reason", class: "in ta", rows: 3, maxLength: 500, spellcheck: true,
      placeholder: t("For example: not this person, the other Priya.") });
    const go = el("button", { type: "button", class: "btn danger" }, ids.length === 1 ? t("Reject") : t("Reject {n}", { n: ids.length }));
    const cancel = el("button", { type: "button", class: "btn quiet" }, t("Cancel"));
    go.addEventListener("click", async () => {
      go.disabled = cancel.disabled = true;
      try {
        await send(ids, "reject", area.value);
        onDone();
      } catch (e) {
        toast(e.message, true);
        go.disabled = cancel.disabled = false;
      }
    });
    cancel.addEventListener("click", () => onCancel());
    const box = el("div", { class: "reject stack s6" },
      el("label", { class: "gl", for: "reject-reason" }, t("Tell your AI tool why (optional)")),
      area,
      el("p", { class: "faint t125" }, t("Your AI tool reads this. If you name someone it only knows by a stand-in, it reads the stand-in, not the name.")),
      el("div", { class: "hrow" }, go, cancel));
    setTimeout(() => area.focus(), 0);
    return box;
  }

  // decideButtons are Approve and Reject… for the changes ids. Reject opens the reason panel in
  // place of the buttons. onDone runs once they are decided.
  function decideButtons(ids, onDone, opts) {
    const o = opts || {};
    const sm = o.small ? " sm" : "";
    const holder = el("div", { class: "stack s6" });
    const approve = el("button", { type: "button", class: "btn pri" + sm }, o.approveLabel || t("Approve"));
    const reject = el("button", { type: "button", class: "btn" + sm }, o.rejectLabel || t("Reject…"));
    const row = el("div", { class: "hrow" }, approve, reject, o.extra || null);
    const show = () => { holder.replaceChildren(row); if (o.onPanel) o.onPanel(false); };
    approve.addEventListener("click", async () => {
      approve.disabled = reject.disabled = true;
      try {
        await send(ids, "approve");
        onDone();
      } catch (e) {
        toast(e.message, true);
        approve.disabled = reject.disabled = false;
      }
    });
    reject.addEventListener("click", () => {
      holder.replaceChildren(rejectPanel(ids, () => { if (o.onPanel) o.onPanel(false); onDone(); }, show));
      if (o.onPanel) o.onPanel(true);
    });
    holder.replaceChildren(row);
    return holder;
  }

  function offNote(v) {
    if (v.on) return null;
    return el("p", { class: "faint t13" }, t("Approving every change is off on this computer: AI tools make changes without waiting here, unless they choose to ask you, or a conversation read text that people outside it can write. Turn it on under Settings."));
  }

  async function renderList(ctx) {
    const wrap = el("div", { class: "stack" });
    const selected = new Set();
    let busy = false; // the reject panel is open: the list stays as it is
    let last = null;
    const draw = (v) => {
      last = v;
      const pending = v.changes.filter((c) => c.state === "pending");
      const rest = v.changes.filter((c) => c.state !== "pending");
      for (const id of [...selected]) if (!pending.some((c) => c.id === id)) selected.delete(id);

      const bar = el("div", { class: "apv-bar" });
      const drawBar = () => {
        if (!selected.size) { bar.replaceChildren(); bar.hidden = true; return; }
        bar.hidden = false;
        const ids = [...selected];
        bar.replaceChildren(el("span", { class: "t13 flex1" }, tn(ids.length, "{n} change selected", "{n} changes selected")),
          decideButtons(ids, () => { selected.clear(); refresh(); }, {
            approveLabel: t("Approve {n}", { n: ids.length }), rejectLabel: t("Reject {n}…", { n: ids.length }),
            onPanel: (open) => { busy = open; },
          }));
      };

      const all = el("input", { type: "checkbox", "aria-label": t("Select all waiting changes"),
        checked: pending.length > 0 && selected.size === pending.length });
      const boxes = [];
      all.addEventListener("change", () => {
        selected.clear();
        if (all.checked) pending.forEach((c) => selected.add(c.id));
        boxes.forEach((b) => { b.checked = all.checked; });
        drawBar();
      });

      const waitingRow = (c) => {
        const box = el("input", { type: "checkbox", checked: selected.has(c.id), "aria-label": t("Select: {what}", { what: sentence(c) }) });
        boxes.push(box);
        box.addEventListener("change", () => {
          if (box.checked) selected.add(c.id); else selected.delete(c.id);
          all.checked = selected.size === pending.length;
          drawBar();
        });
        return el("div", { class: "apv-row" },
          el("label", { class: "apv-check" }, box),
          el("a", { class: "apv-main", href: "#approvals/" + c.id },
            el("span", { class: "apv-what" }, sentence(c)),
            c.first ? el("span", { class: "apv-first t13" }, c.first) : null,
            el("span", { class: "faint t125" }, c.ai_tool ? [aiToolMark(c.ai_tool, "xs"), " "] : null,
              t("{tool} · asked {when} · {left}", { tool: who(c), when: ago(c.requested), left: left(c.expires) }))));
      };
      const decidedRow = (c) => el("a", { class: "row apv-done", href: "#approvals/" + c.id },
        el("span", { class: "grow t13" }, sentence(c)),
        el("span", { class: "faint t125" }, t("{tool}, {when}", { tool: who(c), when: ago(c.requested) })),
        el("span", { class: "tag" }, stateName(c.state)));

      drawBar();
      wrap.replaceChildren(el("section", { class: "pnl pad-l w-wide stack s14" },
        offNote(v),
        el("h2", { class: "h2" }, pending.length ? tn(pending.length, "{n} change waiting for you", "{n} changes waiting for you") : t("Nothing waits for you")),
        pending.length > 1 ? el("label", { class: "chk-row t13 apv-all" }, all, " ", t("Select all")) : null,
        pending.length ? el("div", { class: "apv-list" }, pending.map(waitingRow))
          : el("p", { class: "faint t13" }, t("When an AI tool asks for a change, it shows up here and happens only once you approve it.")),
        bar,
        rest.length ? el("p", { class: "gl" }, t("Decided in the last day")) : null,
        rest.length ? el("div", {}, rest.map(decidedRow)) : null,
        el("p", { class: "faint t125" }, t("A change waits 10 minutes for you. Once approved, your AI tool has 10 minutes to go ahead."))));
    };
    const refresh = async () => {
      try { draw(await api("GET", "/api/approvals?names=1")); } catch (e) { if (last) draw(last); }
    };
    draw(await api("GET", "/api/approvals?names=1"));
    ctx.header({ title: t("Approvals"), sub: t("Changes AI tools asked for. Each happens only once you approve it, and only once.") });
    const timer = setInterval(async () => {
      if (!ctx.current()) { clearInterval(timer); return; }
      if (busy) return;
      try { draw(await api("GET", "/api/approvals?names=1")); } catch (e) { /* keep the last list */ }
    }, POLL);
    return wrap;
  }

  function indent(text) {
    try { return JSON.stringify(JSON.parse(text), null, 2); } catch (e) { return text; }
  }

  // requestDetails is the change as the AI tool sent it, and with the actual names, behind a toggle.
  function requestDetails(d) {
    const box = el("details", { class: "tl-det" }, el("summary", {}, t("The request in full")));
    box.append(el("div", { class: "stack s10 tl-det-body" },
      part(t("What your AI tool sent"), indent(d.input_ai || "{}")),
      d.values_kept ? part(t("With the actual names and details"), d.input || "{}") : null));
    return box;
  }

  function part(label, text) {
    const pre = el("pre", { class: "term" }, text);
    return el("div", { class: "stack s6" },
      el("div", { class: "hrow" }, el("span", { class: "gl" }, label), copyButton(text, { cls: "sm", node: pre })), pre);
  }

  // readList is what the conversation read from systems where outside people write text, when
  // that is why the change waits.
  function readList(d) {
    if (!d.read || !d.read.length) return null;
    const rows = d.read.map((r) => el("p", { class: "row" },
      el("span", { class: "grow t13" }, r.connection ? mark(r.connection) : null, r.connection),
      el("span", { class: "faint t125" }, ago(r.time))));
    return el("div", { class: "stack s6" },
      el("span", { class: "gl" }, t("Waits because this conversation read text from outside")),
      el("p", { class: "faint t125" }, t("People outside the conversation can write text in these systems. Check that this is a change you asked for.")),
      ...rows,
      d.read_more ? el("p", { class: "faint t125" }, tn(d.read_more, "And {n} earlier read.", "And {n} earlier reads.")) : null);
  }

  // whatChanges is the table of each field now and after.
  function whatChanges(p) {
    const rows = p.rows || [];
    if (!rows.length) return null;
    const hasBefore = rows.some((r) => r.has_before);
    const now = p.read_at ? t("Now (at {time})", { time: clock(p.read_at) }) : t("Now");
    const value = (v) => v ? v : el("span", { class: "faint" }, t("nothing"));
    return el("div", { class: "tbl-wrap" }, el("table", { class: "tbl chg" },
      el("thead", {}, el("tr", {}, el("th", { scope: "col" }, t("What")), hasBefore ? el("th", { scope: "col" }, now) : null,
        el("th", { scope: "col" }, t("After")))),
      el("tbody", {}, rows.map((r) => el("tr", {},
        el("th", { scope: "row" }, r.field),
        hasBefore ? el("td", { class: "was" }, r.has_before ? value(r.before) : el("span", { class: "faint" }, "—")) : null,
        el("td", { class: "now" }, value(r.after)))))));
  }

  function undoLine(p) {
    switch (p.undo) {
      case "yes": return el("p", { class: "t13" }, el("strong", {}, t("Can be undone."), " "), p.undo_how || "");
      case "no": return el("p", { class: "t13 bad-text" }, el("strong", {}, t("Can’t be undone."), " "), p.undo_how || "");
      default: return el("p", { class: "t13 mute" }, p.undo_how || t("incentru can’t tell whether this can be undone."));
    }
  }

  // previewBlock is what the change does: the fields it sets, what it touches, and whether it
  // can be undone.
  function previewBlock(d) {
    if (d.steps && d.steps.length) return null; // a task's changes are its steps
    const p = d.preview;
    if (!p) return window.Timeline.changeCard(d);
    const touches = [p.target, d.connection ? (p.target ? t("in {system}", { system: d.connection }) : d.connection) : ""].filter(Boolean).join(" ");
    return el("div", { class: "stack s10" },
      el("h3", { class: "tl-h" }, t("What changes")),
      whatChanges(p) || el("p", { class: "faint t13" }, t("This change sets nothing that can be listed.")),
      p.read_failed ? el("p", { class: "faint t125" }, t("incentru couldn’t read the current values, so only the new ones are shown.")) : null,
      touches ? el("p", { class: "t13" }, el("span", { class: "mute" }, t("Touches:"), " "), touches) : null,
      undoLine(p));
  }

  // stepsBlock lists each change a task makes, in the order its steps run.
  function stepsBlock(d) {
    if (!d.steps || !d.steps.length) return null;
    return el("div", { class: "stack s10" },
      el("h3", { class: "tl-h" }, t("Steps of the task")),
      el("ol", { class: "stack s10" }, d.steps.map((p) => el("li", { class: "stack s6" },
        el("p", { class: "t13" }, el("strong", {}, p.summary || "")),
        whatChanges(p),
        undoLine(p)))));
  }

  function facts(d) {
    const rows = [[t("Asked by"), d.ai_tool ? [aiToolMark(d.ai_tool, "xs"), " ", who(d)] : who(d)]];
    if (d.connection) rows.push([t("System"), [mark(d.connection), d.connection]]);
    rows.push([t("Asked"), ago(d.requested)]);
    if (d.state === "pending") rows.push([t("Time left to decide"), left(d.expires)]);
    if (d.state === "approved" && !d.routine) rows.push([t("Time left for your AI tool"), left(d.expires)]);
    rows.push([t("State"), stateName(d.state)]);
    return el("div", {}, rows.map(([k, v]) => el("p", { class: "row" }, el("span", { class: "grow mute t13" }, k), el("span", { class: "t13" }, v))));
  }

  function outcome(d) {
    switch (d.state) {
      case "approved": return d.routine ? t("Approved. The routine goes ahead now.") : t("Approved. Your AI tool can now go ahead once: ask it to try again with the same change.");
      case "rejected": return d.reason ? t("You rejected this: “{reason}”. Nothing was changed.", { reason: d.reason }) : t("Rejected. Nothing was changed.");
      case "used": return d.routine ? t("Approved, and the routine made the change.") : t("Approved, and your AI tool made the change.");
      default: return null;
    }
  }

  async function renderChange(id, ctx) {
    let d;
    const load = async () => { d = await api("GET", "/api/approvals/" + encodeURIComponent(id)); };
    try {
      await load();
    } catch (e) {
      ctx.header({ title: t("Approvals") });
      return el("div", { class: "stack max640" }, errorBox(e.message), el("p", {}, el("a", { href: "#approvals" }, t("All approvals"))));
    }
    const wrap = el("div", { class: "cols stretch" });
    const draw = () => {
      const done = outcome(d);
      const decision = d.state === "pending" ? decideButtons([d.id], async () => {
        try { await load(); } catch (e) { /* keep what is shown */ }
        draw();
      }) : null;
      const note = d.values_kept
        ? t("Shown with the actual names and details. Only you see them; your AI tool doesn’t.")
        : t("This computer keeps no names or details for changes, so stand-ins are shown.");
      const chat = d.session && !phone()
        ? el("a", { class: "t13", href: "#sessions/" + d.session + "/" + d.n }, t("See the conversation")) : null;
      wrap.replaceChildren(
        el("div", { class: "w-main stack" },
          el("section", { class: "pnl pad stack s14" },
            previewBlock(d),
            stepsBlock(d),
            done ? el("p", { class: "t13" }, done) : decision,
            readList(d),
            requestDetails(d),
            el("p", { class: "faint t125" }, note),
            chat)),
        el("aside", { class: "w-side stack" },
          el("section", { class: "pnl pad stack s6" }, facts(d)),
          el("p", { class: "faint t125" }, t("Opening a change notes in the activity log that you saw its details (how many, never which)."), " ",
            t("An approval holds for this exact change only."))));
    };
    ctx.header({
      title: sentence(d),
      sub: d.connection ? t("Asked by {tool} · {system}", { tool: who(d), system: d.connection }) : t("Asked by {tool}", { tool: who(d) }),
      actions: [el("a", { class: "btn quiet", href: "#approvals" }, t("All approvals"))],
    });
    draw();
    return wrap;
  }

  async function render(arg, ctx) {
    return arg ? renderChange(arg, ctx) : renderList(ctx);
  }

  window.Screens.approvals = { render };
  window.Approvals = { send, rejectPanel, decideButtons, sentence };
})();
