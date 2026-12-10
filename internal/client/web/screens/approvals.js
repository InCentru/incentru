/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Approvals: the changes AI tools asked for that wait for your yes. With approve_changes on,
// incentru runs no change until you approve it here; the AI tool then calls again and the change
// runs once. The list holds no values and refreshes itself; opening a change shows it with the
// real values and records that in the activity log, so the change view does not refresh.
(function () {
  "use strict";
  const { el, api, toast, copyButton, plural, ago, errorBox, aiToolMark, connectionMark } = window.App;

  const STATES = { pending: "waiting for you", approved: "approved", rejected: "rejected", used: "approved and run" };
  const POLL = 5000;

  function left(expires) {
    const ms = new Date(expires).getTime() - Date.now();
    if (ms <= 0) return "expired";
    const min = Math.ceil(ms / 60000);
    return plural(min, "minute") + " left";
  }

  function where(c) {
    return [c.connection, c.action].filter(Boolean).join(" · ");
  }

  // whereNodes is where() with the connection's mark before its name.
  function whereNodes(c) {
    return [c.connection ? [connectionMark(c.connection, "xs"), " ", c.connection] : null,
      c.connection && c.action ? " · " : null, c.action];
  }

  function stateTag(c) {
    return el("span", { class: "tag" }, STATES[c.state] || c.state);
  }

  function offNote(v) {
    if (v.on) return null;
    return el("p", { class: "faint t13" }, "Approve every change is off on this computer: AI tools run changes without waiting here, " +
      "and their AI tool decides whether to ask you, except in a session that read text from a connection marked as " +
      "holding outside content. Turn it on under Settings.");
  }

  async function renderList(ctx) {
    const wrap = el("div", { class: "stack" });
    const draw = (v) => {
      const pending = v.changes.filter((c) => c.state === "pending");
      const rest = v.changes.filter((c) => c.state !== "pending");
      const row = (c) => el("a", { class: "row", href: "#approvals/" + c.id },
        el("span", { class: "grow" }, el("span", { class: "mono t13" }, c.tool), where(c) ? el("span", { class: "mute t125" }, "  ", whereNodes(c)) : null),
        el("span", { class: "faint t125" }, c.ai_tool ? [aiToolMark(c.ai_tool, "xs"), " "] : null, (c.ai_tool || "AI tool") + ", " + ago(c.requested)),
        c.state === "pending" || c.state === "approved" ? el("span", { class: "faint t125" }, left(c.expires)) : null,
        stateTag(c));
      wrap.replaceChildren(el("section", { class: "pnl pad-l w-wide stack s14" },
        offNote(v),
        el("h2", { class: "h2" }, pending.length ? plural(pending.length, "change") + " waiting for you" : "Nothing waits for you"),
        pending.length ? el("div", {}, pending.map(row))
          : el("p", { class: "faint t13" }, "When an AI tool asks for a change, it shows up here and runs only once you approve it."),
        rest.length ? el("p", { class: "gl" }, "Decided in the last day") : null,
        rest.length ? el("div", {}, rest.map(row)) : null,
        el("p", { class: "faint t125" }, "A change waits 10 minutes for you, and an approval 10 minutes for the AI tool to run it. ",
          "Kept encrypted under this computer's local key.")));
    };
    draw(await api("GET", "/api/approvals"));
    ctx.header({ title: "Approvals", sub: "Changes AI tools asked for. Each runs only once you approve it, and only once." });
    const timer = setInterval(async () => {
      if (!ctx.current()) { clearInterval(timer); return; }
      try { draw(await api("GET", "/api/approvals")); } catch (e) { /* keep the last list */ }
    }, POLL);
    return wrap;
  }

  function indent(text) {
    try { return JSON.stringify(JSON.parse(text), null, 2); } catch (e) { return text; }
  }

  // requestDetails is the change as the AI tool sent it, and with the real values, behind a toggle.
  function requestDetails(d) {
    const box = el("details", { class: "tl-det" }, el("summary", {}, "Details"));
    box.append(el("div", { class: "stack s10 tl-det-body" },
      part("Request, as the AI tool sent it", indent(d.input_ai || "{}")),
      d.values_kept ? part("Request, with the real values", d.input || "{}") : null));
    return box;
  }

  function part(label, text) {
    const pre = el("pre", { class: "term" }, text);
    return el("div", { class: "stack s6" },
      el("div", { class: "hrow" }, el("span", { class: "gl" }, label), copyButton(text, { cls: "sm", node: pre })), pre);
  }

  // readList is what the AI session read from connections holding outside content, when that is why
  // the change waits.
  function readList(d) {
    if (!d.read || !d.read.length) return null;
    const rows = d.read.map((r) => el("p", { class: "row" },
      el("span", { class: "grow t13" }, r.connection ? [connectionMark(r.connection, "xs"), " "] : null, r.connection + " · ", el("span", { class: "mono" }, r.tool),
        r.input ? el("span", { class: "mono mute t125" }, "  " + r.input) : null),
      el("span", { class: "faint t125" }, ago(r.time))));
    return el("div", { class: "stack s6" },
      el("span", { class: "gl" }, "Waits because this AI session read outside content"),
      el("p", { class: "faint t125" }, "People outside the session can write text in these systems. Check that the change is one you asked for."),
      ...rows,
      d.read_more ? el("p", { class: "faint t125" }, "And " + plural(d.read_more, "earlier read") + ".") : null);
  }

  function facts(d) {
    const rows = [["AI tool", d.ai_tool ? [aiToolMark(d.ai_tool, "xs"), " ", d.ai_tool] : "AI tool"], ["Tool", el("span", { class: "mono" }, d.tool)]];
    if (d.connection) rows.push(["Connection", [connectionMark(d.connection, "xs"), " ", d.connection]]);
    if (d.action) rows.push(["Action", d.action]);
    rows.push(["Asked", ago(d.requested)]);
    if (d.state === "pending") rows.push(["Time left to decide", left(d.expires)]);
    if (d.state === "approved") rows.push(["Time left to run it", left(d.expires)]);
    rows.push(["State", STATES[d.state] || d.state]);
    return el("div", {}, rows.map(([k, v]) => el("p", { class: "row" }, el("span", { class: "grow mute t13" }, k), el("span", { class: "t13" }, v))));
  }

  function outcome(d) {
    switch (d.state) {
      case "approved": return "Approved. Your AI tool can now run it once: ask it to try again with the same change.";
      case "rejected": return "Rejected. Nothing was changed.";
      case "used": return "Approved, and your AI tool ran it.";
      default: return null;
    }
  }

  async function renderChange(id, ctx) {
    let d;
    try {
      d = await api("GET", "/api/approvals/" + encodeURIComponent(id));
    } catch (e) {
      ctx.header({ title: "Approvals" });
      return el("div", { class: "stack max640" }, errorBox(e.message), el("p", {}, el("a", { href: "#approvals" }, "All approvals")));
    }
    if (d.session) {
      // A change an AI session asked for is decided in that session's chat.
      location.replace("#sessions/" + d.session + "/" + d.n);
      return el("p", { class: "faint" }, "Opening the chat…");
    }
    const wrap = el("div", { class: "cols stretch" });
    const draw = () => {
      const decision = el("div", { class: "hrow" });
      if (d.state === "pending") {
        const approve = el("button", { type: "button", class: "btn pri" }, "Approve");
        const reject = el("button", { type: "button", class: "btn" }, "Reject");
        const decide = (choice, btn) => btn.addEventListener("click", async () => {
          approve.disabled = reject.disabled = true;
          try {
            d = await api("POST", "/api/approvals/" + encodeURIComponent(id), { decision: choice });
            toast(choice === "approve" ? "Approved: your AI tool can run it once." : "Rejected.");
            draw();
          } catch (e) {
            toast(e.message, true);
            approve.disabled = reject.disabled = false;
          }
        });
        decide("approve", approve);
        decide("reject", reject);
        decision.append(approve, reject);
      }
      const done = outcome(d);
      const note = d.values_kept
        ? "Shown with the real values (" + plural(d.filled, "value") + "). Only you see them; the AI tool never does."
        : "The owner of this computer keeps no real values, so this change is shown with stand-ins.";
      wrap.replaceChildren(
        el("div", { class: "w-main stack" },
          el("section", { class: "pnl pad stack s14" },
            window.Timeline.changeCard(d),
            readList(d),
            requestDetails(d),
            el("p", { class: "faint t125" }, note),
            done ? el("p", { class: "t13" }, done) : decision)),
        el("aside", { class: "w-side stack" },
          el("section", { class: "pnl pad stack s6" }, facts(d)),
          el("p", { class: "faint t125" }, "Opening a change records in the activity log that you saw its values (how many, never which). ",
            "An approval holds for this exact change: a different input needs a new one.")));
    };
    ctx.header({
      title: "Change asked by " + (d.ai_tool || "an AI tool"),
      sub: where(d) || d.tool,
      actions: [el("a", { class: "btn quiet", href: "#approvals" }, "All approvals")],
    });
    draw();
    return wrap;
  }

  async function render(arg, ctx) {
    return arg ? renderChange(arg, ctx) : renderList(ctx);
  }

  window.Screens.approvals = { render };
})();
