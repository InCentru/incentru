/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// AI sessions: what AI tools worked on as placeholders, with the real values filled in. Only the
// person at this machine sees them; the AI tool never does. Each look is one entry in the
// activity log, so nothing here refreshes by itself.
(function () {
  "use strict";
  const { el, api, toast, copyButton, plural, ago, shortDate, errorBox } = window.App;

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
        el("span", { class: "grow stack s2" }, el("span", {}, s.ai_tool || "AI tool"),
          (s.connections || []).length ? el("span", { class: "faint t125" }, s.connections.join(", ")) : null),
        el("span", { class: "faint t125" }, "started " + started(s.started)),
        el("span", { class: "faint t125" }, "last call " + ago(s.last)),
        el("span", { class: "t125" }, plural(s.calls, "call"))));
      const body = v.keep_hours === 0
        ? el("p", { class: "faint t13" }, "Reveals are off: nothing AI tools receive is kept, and they get no links to the Client.")
        : rows.length ? el("div", {}, rows)
          : el("p", { class: "faint t13" }, "No AI session is kept yet. When an AI tool works through incentru, its session shows up here with the real values.");
      const setChats = async (src, on) => {
        try {
          v = await api("PUT", "/api/reveal/chats", { source: src.key, on });
          toast(on ? "Sessions of " + src.name + " show as their chat." : "The Client no longer reads the chats of " + src.name + ".");
          draw();
        } catch (e) { toast(e.message, true); }
      };
      wrap.replaceChildren(el("section", { class: "pnl pad-l w-wide stack s14" },
        keepControl(v, setKeep), v.keep_hours > 0 ? chatsControl(v, setChats) : null, body,
        el("p", { class: "faint t125" }, "Kept encrypted under this machine's local key, and deleted when the time runs out. ",
          "Opening a session records in the activity log that you saw its values (how many, never which).")));
    };
    draw();
    return wrap;
  }

  // chatsControl lets the Client read an AI tool's own chat files, one tool at a time.
  function chatsControl(v, onChange) {
    return (v.chats || []).map((src) => {
      const box = el("input", { type: "checkbox", checked: !!src.on });
      box.addEventListener("change", () => onChange(src, box.checked));
      return el("label", { class: "hrow t13" }, box, "Show sessions of " + src.name + " as the whole chat",
        el("span", { class: "faint t125" }, "reads " + src.where + " on this machine"));
    });
  }

  // ---- a session as its chat

  const DISMISS = "incentru.chats.dismissed.";
  function dismissed(key) {
    try { return localStorage.getItem(DISMISS + key) === "1"; } catch (e) { return false; }
  }

  // offPanel asks once whether the Client may read the AI tool's chat files.
  function offPanel(c) {
    const src = c.source;
    const on = el("button", { type: "button", class: "btn pri" }, "Show chats from " + src.name);
    const later = el("button", { type: "button", class: "btn quiet" }, "Not now");
    const panel = el("section", { class: "pnl pad stack s10" },
      el("h2", { class: "h2" }, "See this session as the whole chat"),
      el("p", { class: "mute t13" }, "incentru can read the chat files " + src.name + " keeps on this machine (" + src.where + ") " +
        "to show your messages and its replies with the real values. They are only read, here: never changed, never sent anywhere."),
      el("div", { class: "hrow" }, on, later));
    on.addEventListener("click", async () => {
      on.disabled = true;
      try {
        await api("PUT", "/api/reveal/chats", { source: src.key, on: true });
        window.App.route();
      } catch (e) { on.disabled = false; toast(e.message, true); }
    });
    later.addEventListener("click", () => {
      try { localStorage.setItem(DISMISS + src.key, "1"); } catch (e) { /* asked again next time */ }
      panel.remove();
    });
    return panel;
  }

  // only limits a session's values to the ones a chat message may show.
  function only(s, values) {
    const v = values || {};
    return { real: (tok) => (Object.prototype.hasOwnProperty.call(v, tok) ? v[tok] : undefined), name: (dn) => s.name(dn) };
  }

  // chatEntries lays out the chat: the person's messages, the AI's replies, and each incentru call
  // as its timeline entry.
  function chatEntries(c, lines, mark) {
    const T = window.Timeline;
    const s = new T.Session(lines);
    const byN = new Map(lines.map((l) => [l.n, l]));
    const who = c.source.name;
    const out = [];
    let tools = null;
    for (const m of c.messages) {
      if (m.kind === "tool") {
        if (!tools) {
          tools = [];
          out.push(el("p", { class: "chat-tool faint t125" }));
        }
        if (!tools.includes(m.name)) tools.push(m.name);
        out[out.length - 1].textContent = who + " used " + tools.join(", ");
        continue;
      }
      tools = null;
      if (m.kind === "user") {
        out.push(el("div", { class: "chat-you" },
          el("div", { class: "faint t125" }, "You · " + T.clock(m.time)),
          el("div", { class: "chat-text" }, T.rich(only(s, m.values), m.text))));
      } else if (m.kind === "assistant") {
        out.push(el("div", { class: "chat-ai" },
          el("div", { class: "faint t125" }, who + " · " + T.clock(m.time)),
          el("div", { class: "chat-text" }, T.rich(only(s, m.values), m.text))));
      } else if (m.kind === "call" && !m.n) {
        out.push(el("p", { class: "chat-tool faint t125" }, who + " called incentru's " + m.name +
          (m.failed ? ": it did not run." : ", outside this session.")));
      } else if (m.kind === "call" && byN.has(m.n)) {
        const card = T.entry(s, byN.get(m.n), m.n === mark);
        out.push(m.outside
          ? el("div", { class: "stack s6" }, el("p", { class: "chat-tool faint t125" }, "Not in this chat: a call of the same session, such as one a subagent made."), card)
          : card);
      }
    }
    return out;
  }

  // chatFrom says where the chat was read from.
  function chatFrom(c) {
    return el("p", { class: "faint t125" }, "From " + c.files.join(" and ") + " on this machine, the chat " + c.source.name +
      " keeps. Read here only; it is never changed or sent anywhere.");
  }

  // started is a session's start: the time today, else the day and the time.
  function started(ts) {
    const d = new Date(ts);
    if (isNaN(d)) return "";
    const t = d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
    return d.toDateString() === new Date().toDateString() ? "today, " + t : shortDate(ts) + ", " + t;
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
    let c = null;
    try {
      c = await api("GET", "/api/sessions/" + encodeURIComponent(id) + "/chat");
    } catch (e) { /* the timeline is enough */ }
    const timeline = el("div", { class: "tl" }, window.Timeline.render(d.lines, { mark }));
    const shown = el("div", { class: "stack" }, timeline);
    let above = null;
    if (c && c.status === "matched") {
      const chat = el("div", { class: "tl chat" }, chatEntries(c, d.lines, mark));
      const tabs = [["Chat from " + c.source.name, chat], ["Timeline", timeline]];
      const buttons = tabs.map(([label, node], i) => {
        const b = el("button", { type: "button", "aria-pressed": String(i === 0) }, label);
        b.addEventListener("click", () => {
          tabs.forEach(([, other], j) => { other.hidden = j !== i; buttons[j].setAttribute("aria-pressed", String(j === i)); });
        });
        return b;
      });
      timeline.hidden = true;
      shown.replaceChildren(chatFrom(c), chat, timeline);
      above = el("span", { class: "seg", role: "group", "aria-label": "Show the session as" }, buttons);
    } else if (c && c.status === "off" && !dismissed(c.source.key)) {
      shown.prepend(offPanel(c));
    } else if (c && (c.status === "none" || c.status === "ambiguous")) {
      shown.prepend(el("p", { class: "faint t125" }, "No chat from " + c.source.name + " matches this session for certain, so it shows as a timeline."));
    }
    const view = el("div", { class: "cols stretch" },
      el("div", { class: "w-main stack" }, el("div", { class: "hrow" }, above, window.Timeline.phToggle(shown),
        el("span", { class: "faint t125" }, "Each value is followed by the placeholder the AI tool saw instead.")), shown),
      el("aside", { class: "w-side stack" }, textReader(id),
        el("p", { class: "faint t125" }, "Each time you open this, the activity log records that you saw " + plural(d.values, "value") + " (never which). ",
          c && c.status === "matched" ? "Showing the chat is recorded the same way. " : "",
          "Details under each entry show the request and the answer as they were sent.")));
    if (mark) {
      requestAnimationFrame(() => {
        const box = Array.from(shown.querySelectorAll(".tl")).find((t) => !t.hidden);
        const target = box && box.querySelector('[id="call-' + mark + '"]');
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
