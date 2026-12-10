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
  const { el, api, toast, copyButton, plural, ago, errorBox, aiToolMark, connectionMark } = window.App;

  const STATES = { pending: "waiting for you", approved: "approved", rejected: "rejected", used: "approved and done" };
  const POLL = 5000;

  // phone reports that this device may only approve changes: it never links elsewhere.
  const phone = () => window.incentruScope === "approvals";
  const mark = (name) => phone() ? null : [connectionMark(name, "xs"), " "];

  function left(expires) {
    const ms = new Date(expires).getTime() - Date.now();
    if (ms <= 0) return "expired";
    const min = Math.ceil(ms / 60000);
    return plural(min, "minute") + " left";
  }

  function clock(ts) {
    const d = new Date(ts);
    return isNaN(d) ? "" : d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  }

  function who(c) {
    return c.ai_tool_name || c.ai_tool || "Your AI tool";
  }

  // humanize turns an action's key into words: set_password → "Set password".
  function humanize(key) {
    const s = String(key || "").replace(/[_.-]+/g, " ").replace(/([a-z])([A-Z])/g, "$1 $2").trim().toLowerCase();
    return s ? s.charAt(0).toUpperCase() + s.slice(1) : "";
  }

  // sentence is what the change does, in one line.
  function sentence(c) {
    if (c.summary) return c.summary;
    const what = humanize(c.action) || "A change";
    return c.connection ? what + " in " + c.connection : what;
  }

  // send decides the changes ids at once: "approve" or "reject", with the reason the AI tool reads.
  // It tells how it went and resolves to the results, one per change.
  async function send(ids, choice, reason) {
    const out = await api("POST", "/api/approvals/decide", { ids, decision: choice, reason: reason || "" });
    const results = out.results || [];
    const done = results.filter((r) => !r.error).length;
    const failed = results.filter((r) => r.error);
    if (done) {
      toast(choice === "approve"
        ? (done === 1 ? "Approved: your AI tool can go ahead once." : plural(done, "change") + " approved: your AI tool can go ahead once with each.")
        : (done === 1 ? "Rejected: nothing was changed." : plural(done, "change") + " rejected: nothing was changed."));
    }
    if (failed.length) {
      toast(failed.length === 1 ? "One change was not decided: " + failed[0].error
        : plural(failed.length, "change") + " were not decided: " + failed[0].error, true);
    }
    return results;
  }

  // rejectPanel asks why the changes ids are rejected, then rejects them. onDone runs once they are
  // decided, onCancel when the person keeps them.
  function rejectPanel(ids, onDone, onCancel) {
    const area = el("textarea", { class: "in ta", rows: 3, maxLength: 500, spellcheck: true,
      "aria-label": "Tell your AI tool why (optional)", placeholder: "For example: not this person, the other Priya." });
    const go = el("button", { type: "button", class: "btn danger" }, ids.length === 1 ? "Reject" : "Reject " + ids.length);
    const cancel = el("button", { type: "button", class: "btn quiet" }, "Cancel");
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
      el("label", { class: "gl" }, "Tell your AI tool why (optional)"),
      area,
      el("p", { class: "faint t125" }, "Your AI tool reads this. If you name someone it only knows by a stand-in, it reads the stand-in, not the name."),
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
    const approve = el("button", { type: "button", class: "btn pri" + sm }, o.approveLabel || "Approve");
    const reject = el("button", { type: "button", class: "btn" + sm }, o.rejectLabel || "Reject…");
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
    return el("p", { class: "faint t13" }, "Approve every change is off on this computer: AI tools make changes without waiting here, " +
      "unless they choose to ask you, or a conversation read text that people outside it can write. Turn it on under Settings.");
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
        bar.replaceChildren(el("span", { class: "t13 flex1" }, plural(ids.length, "change") + " selected"),
          decideButtons(ids, () => { selected.clear(); refresh(); }, {
            approveLabel: "Approve " + ids.length, rejectLabel: "Reject " + ids.length + "…",
            onPanel: (open) => { busy = open; },
          }));
      };

      const all = el("input", { type: "checkbox", "aria-label": "Select all waiting changes",
        checked: pending.length > 0 && selected.size === pending.length });
      const boxes = [];
      all.addEventListener("change", () => {
        selected.clear();
        if (all.checked) pending.forEach((c) => selected.add(c.id));
        boxes.forEach((b) => { b.checked = all.checked; });
        drawBar();
      });

      const waitingRow = (c) => {
        const box = el("input", { type: "checkbox", checked: selected.has(c.id), "aria-label": "Select: " + sentence(c) });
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
              who(c) + " · asked " + ago(c.requested) + " · " + left(c.expires))));
      };
      const decidedRow = (c) => el("a", { class: "row apv-done", href: "#approvals/" + c.id },
        el("span", { class: "grow t13" }, sentence(c)),
        el("span", { class: "faint t125" }, who(c) + ", " + ago(c.requested)),
        el("span", { class: "tag" }, STATES[c.state] || c.state));

      drawBar();
      wrap.replaceChildren(el("section", { class: "pnl pad-l w-wide stack s14" },
        offNote(v),
        el("h2", { class: "h2" }, pending.length ? plural(pending.length, "change") + " waiting for you" : "Nothing waits for you"),
        pending.length > 1 ? el("label", { class: "chk-row t13 apv-all" }, all, " Select all") : null,
        pending.length ? el("div", { class: "apv-list" }, pending.map(waitingRow))
          : el("p", { class: "faint t13" }, "When an AI tool asks for a change, it shows up here and happens only once you approve it."),
        bar,
        rest.length ? el("p", { class: "gl" }, "Decided in the last day") : null,
        rest.length ? el("div", {}, rest.map(decidedRow)) : null,
        el("p", { class: "faint t125" }, "A change waits 10 minutes for you. Once approved, your AI tool has 10 minutes to go ahead.")));
    };
    const refresh = async () => {
      try { draw(await api("GET", "/api/approvals?names=1")); } catch (e) { if (last) draw(last); }
    };
    draw(await api("GET", "/api/approvals?names=1"));
    ctx.header({ title: "Approvals", sub: "Changes AI tools asked for. Each happens only once you approve it, and only once." });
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
    const box = el("details", { class: "tl-det" }, el("summary", {}, "The request in full"));
    box.append(el("div", { class: "stack s10 tl-det-body" },
      part("What your AI tool sent", indent(d.input_ai || "{}")),
      d.values_kept ? part("With the actual names and details", d.input || "{}") : null));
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
      el("span", { class: "gl" }, "Waits because this conversation read text from outside"),
      el("p", { class: "faint t125" }, "People outside the conversation can write text in these systems. Check that this is a change you asked for."),
      ...rows,
      d.read_more ? el("p", { class: "faint t125" }, "And " + plural(d.read_more, "earlier read") + ".") : null);
  }

  // whatChanges is the table of each field now and after.
  function whatChanges(p) {
    const rows = p.rows || [];
    if (!rows.length) return null;
    const hasBefore = rows.some((r) => r.has_before);
    const now = p.read_at ? "Now (at " + clock(p.read_at) + ")" : "Now";
    const value = (v) => v ? v : el("span", { class: "faint" }, "nothing");
    return el("div", { class: "tbl-wrap" }, el("table", { class: "tbl chg" },
      el("thead", {}, el("tr", {}, el("th", { scope: "col" }, "What"), hasBefore ? el("th", { scope: "col" }, now) : null,
        el("th", { scope: "col" }, "After"))),
      el("tbody", {}, rows.map((r) => el("tr", {},
        el("th", { scope: "row" }, r.field),
        hasBefore ? el("td", { class: "was" }, r.has_before ? value(r.before) : el("span", { class: "faint" }, "—")) : null,
        el("td", { class: "now" }, value(r.after)))))));
  }

  function undoLine(p) {
    switch (p.undo) {
      case "yes": return el("p", { class: "t13" }, el("strong", {}, "Can be undone. "), p.undo_how || "");
      case "no": return el("p", { class: "t13 bad-text" }, el("strong", {}, "Can’t be undone. "), p.undo_how || "");
      default: return el("p", { class: "t13 mute" }, "incentru can’t tell whether this can be undone.");
    }
  }

  // previewBlock is what the change does: the fields it sets, what it touches, and whether it
  // can be undone.
  function previewBlock(d) {
    const p = d.preview;
    if (!p) return window.Timeline.changeCard(d);
    const touches = [p.target, d.connection ? (p.target ? "in " : "") + d.connection : ""].filter(Boolean).join(" ");
    return el("div", { class: "stack s10" },
      el("h3", { class: "tl-h" }, "What changes"),
      whatChanges(p) || el("p", { class: "faint t13" }, "This change sets nothing that can be listed."),
      p.read_failed ? el("p", { class: "faint t125" }, "incentru couldn’t read the current values, so only the new ones are shown.") : null,
      touches ? el("p", { class: "t13" }, el("span", { class: "mute" }, "Touches: "), touches) : null,
      undoLine(p));
  }

  function facts(d) {
    const rows = [["Asked by", d.ai_tool ? [aiToolMark(d.ai_tool, "xs"), " ", who(d)] : who(d)]];
    if (d.connection) rows.push(["System", [mark(d.connection), d.connection]]);
    rows.push(["Asked", ago(d.requested)]);
    if (d.state === "pending") rows.push(["Time left to decide", left(d.expires)]);
    if (d.state === "approved") rows.push(["Time left for your AI tool", left(d.expires)]);
    rows.push(["State", STATES[d.state] || d.state]);
    return el("div", {}, rows.map(([k, v]) => el("p", { class: "row" }, el("span", { class: "grow mute t13" }, k), el("span", { class: "t13" }, v))));
  }

  function outcome(d) {
    switch (d.state) {
      case "approved": return "Approved. Your AI tool can now go ahead once: ask it to try again with the same change.";
      case "rejected": return d.reason ? "You rejected this: “" + d.reason + "”. Nothing was changed." : "Rejected. Nothing was changed.";
      case "used": return "Approved, and your AI tool made the change.";
      default: return null;
    }
  }

  async function renderChange(id, ctx) {
    let d;
    const load = async () => { d = await api("GET", "/api/approvals/" + encodeURIComponent(id)); };
    try {
      await load();
    } catch (e) {
      ctx.header({ title: "Approvals" });
      return el("div", { class: "stack max640" }, errorBox(e.message), el("p", {}, el("a", { href: "#approvals" }, "All approvals")));
    }
    const wrap = el("div", { class: "cols stretch" });
    const draw = () => {
      const done = outcome(d);
      const decision = d.state === "pending" ? decideButtons([d.id], async () => {
        try { await load(); } catch (e) { /* keep what is shown */ }
        draw();
      }) : null;
      const note = d.values_kept
        ? "Shown with the actual names and details. Only you see them; your AI tool doesn’t."
        : "This computer keeps no names or details for changes, so stand-ins are shown.";
      const chat = d.session && !phone()
        ? el("a", { class: "t13", href: "#sessions/" + d.session + "/" + d.n }, "See the conversation") : null;
      wrap.replaceChildren(
        el("div", { class: "w-main stack" },
          el("section", { class: "pnl pad stack s14" },
            previewBlock(d),
            done ? el("p", { class: "t13" }, done) : decision,
            readList(d),
            requestDetails(d),
            el("p", { class: "faint t125" }, note),
            chat)),
        el("aside", { class: "w-side stack" },
          el("section", { class: "pnl pad stack s6" }, facts(d)),
          el("p", { class: "faint t125" }, "Opening a change notes in the activity log that you saw its details (how many, never which). ",
            "An approval holds for this exact change only.")));
    };
    ctx.header({
      title: sentence(d),
      sub: "Asked by " + who(d) + (d.connection ? " · " + d.connection : ""),
      actions: [el("a", { class: "btn quiet", href: "#approvals" }, "All approvals")],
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
