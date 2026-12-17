/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// AI sessions, laid out like a chat app: the sessions on the left as chats, the open one on the
// right as its conversation, with the real values filled in where the AI tool had placeholders.
// Only the person at this computer sees them; the AI tool never does. Opening a session is one
// entry in the activity log, so nothing here refreshes or opens a session by itself.
(function () {
  "use strict";
  const { el, api, toast, copyButton, ago, shortDate, errorBox, aiToolMark, connectionMark } = window.App;

  const KEEP = [[0, N_("Off")], [1, N_("1 hour")], [24, N_("1 day")], [168, N_("1 week")]];

  function keepLabel(h) {
    const k = KEEP.find(([v]) => v === h);
    return k ? t(k[1]).toLowerCase() : tn(h, "{n} hour", "{n} hours");
  }

  function lockedPanel() {
    return el("section", { class: "pnl pad-l max640 stack" },
      el("h2", { class: "h2" }, t("Showing your real details is switched off")),
      el("p", { class: "mute t13" }, t("The owner of this computer switched this off. AI tools still work with stand-ins; nothing they received is kept here, and the Client doesn't show your real details.")));
  }

  // connNames lists connection names, each after its mark.
  function connNames(names) {
    const out = [];
    names.filter(Boolean).forEach((n, i) => {
      if (i) out.push(", ");
      out.push(connectionMark(n, "xs"), " ", n);
    });
    return out;
  }

  // dayLabel names a day the way chat apps do: Today, Yesterday, else the date.
  function dayLabel(ts) {
    const d = new Date(ts);
    if (isNaN(d)) return "";
    const today = new Date();
    const y = new Date(today);
    y.setDate(today.getDate() - 1);
    if (d.toDateString() === today.toDateString()) return t("Today");
    if (d.toDateString() === y.toDateString()) return t("Yesterday");
    return d.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" });
  }

  function listTime(ts) {
    const d = new Date(ts);
    if (isNaN(d)) return "";
    if (d.toDateString() === new Date().toDateString()) return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
    return shortDate(ts);
  }

  // ---- settings, at the foot of the list

  function keepControl(v, onChange) {
    const seg = el("span", { class: "seg", role: "group", "aria-label": t("Keep AI sessions for") },
      KEEP.map(([h, label]) => {
        const b = el("button", { type: "button", "aria-pressed": String(v.keep_hours === h) }, t(label));
        b.addEventListener("click", () => onChange(h));
        return b;
      }));
    return el("div", { class: "stack s6" }, el("span", { class: "gl" }, t("Keep sessions for")), seg,
      KEEP.some(([h]) => h === v.keep_hours) ? null : el("span", { class: "faint t125" }, t("now {time}", { time: keepLabel(v.keep_hours) })));
  }

  // chatsControl lets the Client read an AI tool's own chat files, one tool at a time.
  function chatsControl(v, onChange) {
    const rows = (v.chats || []).map((src) => {
      const box = el("input", { type: "checkbox", checked: !!src.on });
      box.addEventListener("change", () => onChange(src, box.checked));
      return el("label", { class: "chk-row t13" }, box,
        el("span", { class: "stack s2" }, el("span", {}, src.name), el("span", { class: "faint t12" }, t("reads {where}", { where: src.where }))));
    });
    if (!rows.length) return null;
    return el("div", { class: "stack s6", role: "group", "aria-label": t("Show your messages too, from") },
      el("span", { class: "gl" }, t("Show your messages too, from")), rows);
  }

  function settings(v, redraw) {
    const setKeep = async (h) => {
      if (h === 0 && v.sessions.length && !confirm(t("Stop keeping AI sessions? What is kept is deleted, and AI tools get no links to the Client."))) return;
      try {
        const nv = await api("PUT", "/api/reveal", { keep_hours: h });
        toast(h === 0 ? t("AI sessions are no longer kept.") : t("AI sessions are kept for {time}.", { time: keepLabel(h) }));
        redraw(nv);
      } catch (e) { toast(e.message, true); }
    };
    const setChats = async (src, on) => {
      try {
        const nv = await api("PUT", "/api/reveal/chats", { source: src.key, on });
        toast(on ? t("Sessions of {tool} show your messages too.", { tool: src.name }) : t("The Client no longer reads the chats of {tool}.", { tool: src.name }));
        redraw(nv);
      } catch (e) { toast(e.message, true); }
    };
    const clear = el("button", { type: "button", class: "btn sm danger", disabled: !v.sessions.length }, t("Delete all sessions"));
    clear.addEventListener("click", async () => {
      if (!confirm(t("Delete every kept AI session from this computer?"))) return;
      try {
        await api("DELETE", "/api/sessions");
        toast(t("Every kept AI session is deleted."));
        location.hash = "#sessions";
        window.App.route();
      } catch (e) { toast(e.message, true); }
    });
    return el("details", { class: "cs-settings", open: v.keep_hours === 0 },
      el("summary", {}, t("Settings")),
      el("div", { class: "stack s14 cs-settings-body" },
        keepControl(v, setKeep),
        v.keep_hours > 0 ? chatsControl(v, setChats) : null,
        el("p", { class: "faint t12" }, t("Kept encrypted on this computer and deleted when the time runs out. Opening a session records in the activity log that you saw its details (how many, never which).")),
        el("div", {}, clear)));
  }

  // ---- the list of chats

  // names maps an AI tool's key, as sessions record it, to the name people know it by.
  const names = {};
  function toolName(key) {
    if (!key) return t("AI tool");
    if (names[key]) return names[key];
    return key.split(/[-_]/).map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(" ");
  }

  function sidebar(v, openId, redraw) {
    for (const c of v.chats || []) names[c.key] = c.name;
    const search = el("input", { type: "search", class: "in cs-search", placeholder: t("Search sessions"), "aria-label": t("Search sessions") });
    const list = el("nav", { class: "cs-list", "aria-label": t("AI sessions") });
    const draw = () => {
      const q = search.value.trim().toLowerCase();
      const shown = v.sessions.filter((s) => !q || [s.ai_tool, toolName(s.ai_tool), ...(s.connections || [])].join(" ").toLowerCase().includes(q));
      const out = [];
      let day = null;
      for (const s of shown) {
        const d = dayLabel(s.last);
        if (d !== day) { out.push(el("div", { class: "cs-day" }, d)); day = d; }
        out.push(el("a", { class: "cs-item", href: "#sessions/" + s.id, "aria-current": s.id === openId ? "page" : null },
          aiToolMark(toolName(s.ai_tool), "av"),
          el("span", { class: "cs-item-main" },
            el("span", { class: "cs-item-top" }, el("span", { class: "cs-name" }, toolName(s.ai_tool)),
              el("span", { class: "cs-time" }, listTime(s.last))),
            el("span", { class: "cs-prev" }, (s.connections || []).length ? connNames(s.connections) : t("No system used"),
              " · ", tn(s.calls, "{n} call", "{n} calls")))));
      }
      if (!out.length) {
        out.push(el("p", { class: "faint t13 cs-empty" }, v.keep_hours === 0
          ? t("Keeping AI sessions is off: nothing AI tools receive is kept. Turn it on under Settings.")
          : q ? t("No session matches.") : t("No AI session yet. When an AI tool works through incentru, its session shows up here.")));
      }
      list.replaceChildren(...out);
    };
    search.addEventListener("input", draw);
    draw();
    return el("aside", { class: "cs-side" },
      el("div", { class: "cs-side-top" }, search),
      list,
      settings(v, redraw));
  }

  // ---- one chat

  // only limits a session's values to the ones a chat message may show.
  function only(s, values) {
    const v = values || {};
    return { real: (tok) => (Object.prototype.hasOwnProperty.call(v, tok) ? v[tok] : undefined), name: (dn) => s.name(dn) };
  }

  // md renders a message: Markdown, with each placeholder shown as its real value.
  function md(s, text) {
    const T = window.Timeline;
    const plain = (str) => String(str).replace(/\[(?:email|phone|name|group|id|value|text) \d+(?: part \d+)?\]/g, (tok) => {
      const v = s.real(tok);
      return v === undefined ? tok : String(v);
    });
    return window.Markdown.render(text, { text: (str) => T.rich(s, str), code: plain });
  }

  function msgAI(name, time, body, extra) {
    return el("div", { class: "msg msg-ai" },
      aiToolMark(name, "av-ai"),
      el("div", { class: "msg-col" },
        el("div", { class: "msg-who" }, el("span", { class: "w500" }, name), el("span", { class: "faint" }, window.Timeline.clock(time))),
        el("div", { class: "msg-body" }, body),
        extra || null));
  }

  function msgYou(time, body) {
    return el("div", { class: "msg msg-you" },
      el("div", { class: "msg-col" },
        el("div", { class: "msg-who" }, el("span", { class: "faint" }, window.Timeline.clock(time))),
        el("div", { class: "bubble" }, body)));
  }

  function note(text, cls) {
    return el("div", { class: "msg-note" + (cls ? " " + cls : "") }, el("span", {}, text));
  }

  // call is one incentru call as a card in the chat: one line saying what it did, opening to the
  // records, the change or the error. Changes, and calls that need a look, start open.
  function call(s, l, marked) {
    const T = window.Timeline;
    const { head, body } = T.callBody(s, l);
    const pending = l.approval === "requested" && (!l.decision || l.decision === "pending");
    const bad = l.refused || !l.ok || l.decision === "rejected";
    const state = pending ? "warn" : bad ? "bad" : l.change && !l.dry_run ? "ok" : l.change ? "info" : "";
    const kind = l.change ? (l.dry_run ? t("Checked change") : t("Change")) : t("Read");
    const open = marked || pending || bad || l.change;
    return el("details", { class: "call" + (marked ? " marked" : "") + (pending ? " attn" : ""), id: "call-" + l.n, open },
      el("summary", {},
        el("span", { class: "dot" + (state ? " " + state : "") , "aria-hidden": "true" }),
        el("span", { class: "call-h" }, head),
        el("span", { class: "call-meta" }, kind, l.connection ? [" · ", connectionMark(l.connection, "xs"), " ", l.connection] : null)),
      el("div", { class: "call-body stack s10" }, body,
        pending && l.approval_id ? decide(l) : null,
        (l.summaries || []).map((p) => T.summaryPair(s, p)),
        el("div", { class: "hrow call-foot" }, T.sawLine(l)),
        T.details(l)));
  }

  // decide approves or rejects a held change, here in the chat.
  function decide(l) {
    const why = l.read_outside && l.read_outside.length
      ? el("span", { class: "t125 faint" }, t("Waits because this conversation read text from outside:"), " ",
        ...l.read_outside.flatMap((n, i) => {
          const a = el("a", { href: "#" }, t("call {n}", { n }));
          a.addEventListener("click", (e) => {
            e.preventDefault();
            const node = document.getElementById("call-" + n);
            if (node) node.scrollIntoView({ behavior: "smooth", block: "center" });
          });
          return [i ? ", " : "", a];
        }))
      : null;
    const buttons = window.Approvals.decideButtons([l.approval_id], () => window.App.route(), {
      extra: el("a", { class: "btn quiet", href: "#approvals/" + encodeURIComponent(l.approval_id) }, t("Before and after")) });
    return el("div", { class: "decide" },
      el("span", { class: "t13 flex1" }, t("Your AI tool makes this change once you approve it, the next time it asks."),
        why ? el("br") : null, why),
      buttons);
  }

  // shown is a text the AI tool asked incentru to show you.
  function shown(s, l, who, marked) {
    const T = window.Timeline;
    const node = msgAI(who, l.time, [l.title ? el("div", { class: "msg-title" }, T.rich(s, l.title)) : null, md(s, l.output_ai || "")],
      el("div", { class: "msg-foot" }, T.sawLine(l)));
    node.id = "call-" + l.n;
    if (marked) node.classList.add("marked");
    return node;
  }

  function withDays(items) {
    const out = [];
    let day = null;
    for (const [time, node] of items) {
      const d = dayLabel(time);
      if (d && d !== day) { out.push(el("div", { class: "msg-day" }, el("span", {}, d))); day = d; }
      out.push(node);
    }
    return out;
  }

  // fromLines is a session without its chat: the texts the AI tool showed you, and its calls.
  function fromLines(d, mark) {
    const s = new window.Timeline.Session(d.lines);
    const who = toolName(d.ai_tool);
    return withDays(d.lines.map((l) => [l.time, l.kind === "shown" ? shown(s, l, who, l.n === mark) : call(s, l, l.n === mark)]));
  }

  // fromChat is the session as its chat: your messages, the AI's replies, and each incentru call.
  function fromChat(c, d, mark) {
    const T = window.Timeline;
    const s = new T.Session(d.lines);
    const byN = new Map(d.lines.map((l) => [l.n, l]));
    const who = c.source.name;
    const items = [];
    let tools = null;
    for (const m of c.messages) {
      if (m.kind === "tool") {
        if (!tools) {
          tools = [];
          items.push([m.time, note("")]);
        }
        if (!tools.includes(m.name)) tools.push(m.name);
        items[items.length - 1][1].firstChild.textContent = t("{tool} used {names}", { tool: who, names: tools.join(", ") });
        continue;
      }
      tools = null;
      if (m.kind === "user") {
        items.push([m.time, msgYou(m.time, md(only(s, m.values), m.text))]);
      } else if (m.kind === "assistant") {
        items.push([m.time, msgAI(who, m.time, md(only(s, m.values), m.text))]);
      } else if (m.kind === "call" && !m.n) {
        items.push([m.time, note(m.failed ? t("{tool} used incentru's {name}: it did not run.", { tool: who, name: m.name })
          : t("{tool} used incentru's {name}, outside this session.", { tool: who, name: m.name }))]);
      } else if (m.kind === "call" && byN.has(m.n)) {
        const l = byN.get(m.n);
        const node = l.kind === "shown" ? shown(s, l, who, m.n === mark) : call(s, l, m.n === mark);
        if (m.outside) items.push([m.time, note(t("Not in this chat: a call of the same session, such as one a helper session made."))]);
        items.push([m.time, node]);
      }
    }
    return withDays(items);
  }

  // offNotice asks once whether the Client may read the AI tool's chat files.
  const DISMISS = "incentru.chats.dismissed.";
  function dismissed(key) {
    try { return localStorage.getItem(DISMISS + key) === "1"; } catch (e) { return false; }
  }
  function offNotice(c) {
    const src = c.source;
    const on = el("button", { type: "button", class: "btn sm pri" }, t("Show my messages"));
    const later = el("button", { type: "button", class: "btn sm quiet" }, t("Not now"));
    const box = el("div", { class: "cs-banner" },
      el("div", { class: "stack s4 flex1" },
        el("span", { class: "w500 t13" }, t("See your own messages here too")),
        el("span", { class: "mute t125" }, t("incentru can read the chats {tool} keeps on this computer ({where}). They are only read, here: never changed, never sent anywhere.", { tool: src.name, where: src.where }))),
      el("div", { class: "hrow" }, later, on));
    on.addEventListener("click", async () => {
      on.disabled = true;
      try {
        await api("PUT", "/api/reveal/chats", { source: src.key, on: true });
        window.App.route();
      } catch (e) { on.disabled = false; toast(e.message, true); }
    });
    later.addEventListener("click", () => {
      try { localStorage.setItem(DISMISS + src.key, "1"); } catch (e) { /* asked again next time */ }
      box.remove();
    });
    return box;
  }

  // composer reads a text pasted from the AI tool with this session's real values, as a message.
  function composer(id, stream, who) {
    const area = el("textarea", { class: "cs-input", rows: 1, spellcheck: false, "aria-label": t("Text from the AI tool"),
      placeholder: t("Paste text from {tool} to see it with your real details filled in", { tool: who }) });
    const send = el("button", { type: "button", class: "btn pri cs-send" }, t("Fill in"));
    const go = async () => {
      if (!area.value.trim()) return;
      send.disabled = true;
      try {
        const r = await api("POST", "/api/sessions/" + encodeURIComponent(id) + "/text", { text: area.value });
        const body = window.Markdown.render(r.text);
        stream.append(el("div", { class: "msg msg-paste", role: "status" },
          el("div", { class: "msg-col" },
            el("div", { class: "msg-who" }, el("span", { class: "w500" }, t("Pasted text")),
              el("span", { class: "faint" }, tn(r.filled, "{n} detail filled in", "{n} details filled in")), copyButton(r.text, { cls: "sm quiet", node: body })),
            el("div", { class: "bubble paste" }, body),
            r.unknown && r.unknown.length ? el("div", { class: "faint t12" }, t("Not from this session, left as they are: {list}", { list: r.unknown.join(", ") })) : null)));
        area.value = "";
        stream.scrollTop = stream.scrollHeight;
      } catch (e) {
        stream.append(el("div", { class: "msg-note" }, errorBox(e.message)));
      } finally { send.disabled = false; }
    };
    send.addEventListener("click", go);
    area.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); go(); }
    });
    return el("div", { class: "cs-composer" },
      el("div", { class: "cs-compose-box" }, area, send),
      el("div", { class: "faint t12 cs-compose-note" }, t("The AI tool writes with placeholders. Ctrl+Enter fills them in, here only.")));
  }

  async function openChat(pane, id, mark) {
    pane.replaceChildren(el("div", { class: "cs-blank" }, el("p", { class: "faint", role: "status" }, t("Opening…"))));
    let d;
    try {
      d = await api("GET", "/api/sessions/" + encodeURIComponent(id));
    } catch (e) {
      pane.replaceChildren(el("div", { class: "cs-blank" }, errorBox(e.message)));
      return;
    }
    let c = null;
    try { c = await api("GET", "/api/sessions/" + encodeURIComponent(id) + "/chat"); } catch (e) { /* the calls are enough */ }
    const who = (c && c.source && c.source.name) || toolName(d.ai_tool);
    const matched = c && c.status === "matched";
    const stream = el("div", { class: "cs-stream" });
    const col = el("div", { class: "cs-col" });
    const notices = [];
    if (matched) {
      notices.push(note(t("Your chat with {tool}, read from {files} on this computer. Read here only; never changed or sent anywhere.", { tool: who, files: c.files.join(", ") }), "faint"));
    } else {
      notices.push(note(t("This shows what {tool} showed you and did through incentru. Your own messages are not part of it.", { tool: who }), "faint"));
      if (c && c.status === "off" && !dismissed(c.source.key)) notices.push(offNotice(c));
      if (c && (c.status === "none" || c.status === "ambiguous")) {
        notices.push(note(t("No chat from {tool} matches this session for certain, so your messages are left out.", { tool: c.source.name }), "faint"));
      }
    }
    const review = await window.SessionReview.panel(id);
    col.append(...(review ? [review] : []), ...notices, ...(matched ? fromChat(c, d, mark) : fromLines(d, mark)));
    if (!d.lines.length && !matched) col.append(note(t("Nothing in this session yet.")));
    stream.append(col);

    const refresh = el("button", { type: "button", class: "btn sm quiet" }, t("Refresh"));
    refresh.addEventListener("click", () => window.App.route());
    const del = el("button", { type: "button", class: "btn sm quiet danger" }, t("Delete"));
    del.addEventListener("click", async () => {
      if (!confirm(t("Delete this AI session from this computer?"))) return;
      try {
        await api("DELETE", "/api/sessions/" + encodeURIComponent(id));
        toast(t("The session is deleted."));
        location.hash = "#sessions";
      } catch (e) { toast(e.message, true); }
    });
    const head = el("header", { class: "cs-head" },
      el("a", { class: "btn sm quiet cs-back", href: "#sessions", "aria-label": t("All sessions") }, "‹"),
      aiToolMark(who, "av"),
      el("div", { class: "stack s2 flex1 cs-head-main" },
        el("span", { class: "w500" }, who),
        el("span", { class: "faint t12" }, t("Started {when} · {calls} · {values}", { when: ago(d.started), calls: tn(d.calls, "{n} call", "{n} calls"), values: tn(d.values, "{n} real detail", "{n} real details") }),
          (d.connections || []).length ? [" · ", ...connNames(d.connections)] : null)),
      window.Timeline.phToggle(stream), refresh, del);
    pane.replaceChildren(head, stream, composer(id, col, who));
    requestAnimationFrame(() => {
      const target = mark && stream.querySelector('[id="call-' + mark + '"]');
      if (target) target.scrollIntoView({ block: "center" });
      else stream.scrollTop = stream.scrollHeight;
    });
  }

  async function render(arg, ctx) {
    const [id, n] = arg ? String(arg).split("/") : [null, null];
    let v = await api("GET", "/api/sessions");
    const st = window.App.setup(window.App.overview());
    ctx.header({
      title: t("AI conversations"), sub: t("Your AI conversations with the real names filled in. Only you see them, on this computer."),
      actions: [window.App.historySwitch("sessions")],
    });
    if (v.locked) return lockedPanel();
    const root = el("div", { class: "cs" + (id ? " open" : "") });
    const pane = el("section", { class: "cs-pane", "aria-label": t("Chat") });
    const redraw = (nv) => {
      v = nv;
      root.replaceChildren(sidebar(v, id, redraw), pane);
    };
    root.append(sidebar(v, id, redraw), pane);
    if (id) {
      openChat(pane, id, Number(n) || 0);
    } else {
      const latest = v.sessions[0];
      pane.append(el("div", { class: "cs-blank" },
        el("div", { class: "stack s10 cs-blank-in" },
          el("h2", { class: "h2 lg" }, latest ? t("Pick a session") : t("No session yet")),
          el("p", { class: "mute t13" }, t("Each AI session is a chat: what your AI tool showed you and did through incentru, with your real details where it only had stand-ins.")),
          latest ? el("div", {}, el("a", { class: "btn pri", href: "#sessions/" + latest.id }, t("Open the latest")))
            : st.complete ? null
              : el("div", {}, el("a", { class: "btn pri", href: "#start" }, t("Finish setup"))),
          latest ? null : window.App.guideLinks(),
          latest ? null : window.App.advice(() => true, 3))));
    }
    return root;
  }

  window.Screens.sessions = { render };
})();
