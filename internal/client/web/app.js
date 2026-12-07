/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Core of the Client: DOM builder, API calls with the session, the hash router and small shared
// pieces. Each screen file registers itself in window.Screens.
(function () {
  "use strict";

  const KEY = "incentru-session";
  // AFTER keeps a link into an AI session or a change to approve that was opened without a
  // session, to go to once the one-time link is used.
  const AFTER = "incentru.after";
  const SVGNS = "http://www.w3.org/2000/svg";
  const TITLES = {
    sessions: "Sessions", approvals: "Approvals", connections: "Connections", privacy: "Privacy",
    "ai-tools": "AI tools", activity: "Activity", settings: "Settings", cloud: "InCentru Cloud", start: "Setup",
    connect: "Add a connection",
  };
  // Screens that moved keep working under their earlier addresses.
  const MOVED = { "what-ai-sees": "privacy", machine: "settings" };
  // Screens reached from another screen keep its place in the rail lit.
  const RAIL = { connect: "connections" };

  const Screens = {};
  let overview = null;
  let routeId = 0;

  // ---- DOM ----

  // el builds an element. Attributes: class, on ({event: fn}), and anything else as a property or
  // attribute. Children may be nodes, strings or arrays of them. Presentation lives in style.css.
  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (k === "spellcheck") { node.setAttribute(k, String(v)); continue; }
      if (v === false || v === null || v === undefined) continue;
      if (k === "class") node.className = v;
      else if (k === "on") for (const [ev, fn] of Object.entries(v)) node.addEventListener(ev, fn);
      else if (k in node && k !== "list" && k !== "for") node[k] = v;
      else node.setAttribute(k, v === true ? "" : v);
    }
    for (const c of children.flat(Infinity)) {
      if (c === null || c === undefined || c === false) continue;
      node.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
    return node;
  }

  const ICONS = {
    check: [["path", "M20 6.5 9.5 17 4 11.5"]],
    alert: [["path", "M12 4 2.5 20h19L12 4Z"], ["path", "M12 10v4.5M12 17.5v.01"]],
    lock: [["rect", { x: 5, y: 11, width: 14, height: 9.5, rx: 2 }], ["path", "M8.5 11V8a3.5 3.5 0 0 1 7 0v3"]],
    plus: [["path", "M12 5v14M5 12h14"]],
    close: [["path", "M6 6l12 12M18 6 6 18"]],
    chevron: [["path", "m9 6 6 6-6 6"]],
    flow: [["circle", { cx: 6, cy: 6, r: 2.5 }], ["circle", { cx: 18, cy: 18, r: 2.5 }], ["path", "M8.5 6H15a3 3 0 0 1 3 3v6.5"]],
    page: [["rect", { x: 4.5, y: 3.5, width: 15, height: 17, rx: 2 }], ["path", "M8.5 8.5h7M8.5 12h7"]],
    plug: [["path", "M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4"]],
    stack: [["rect", { x: 3.5, y: 4, width: 17, height: 7, rx: 1.5 }], ["rect", { x: 3.5, y: 13, width: 17, height: 7, rx: 1.5 }]],
  };

  function icon(name, size, stroke) {
    const svg = document.createElementNS(SVGNS, "svg");
    svg.setAttribute("width", String(size || 14));
    svg.setAttribute("height", String(size || 14));
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", String(stroke || 1.6));
    svg.setAttribute("aria-hidden", "true");
    for (const [tag, spec] of ICONS[name]) {
      const part = document.createElementNS(SVGNS, tag);
      if (typeof spec === "string") part.setAttribute("d", spec);
      else for (const [k, v] of Object.entries(spec)) part.setAttribute(k, String(v));
      svg.append(part);
    }
    return svg;
  }

  // ---- small helpers ----

  const plural = (n, one, many) => n + " " + (n === 1 ? one : many || one + "s");
  const humanize = (s) => { const t = String(s).replace(/[_-]+/g, " ").trim(); return t.charAt(0).toUpperCase() + t.slice(1); };

  function initials(key) {
    const parts = String(key).split(/[_\-\s]+/).filter(Boolean);
    const s = parts.length > 1 ? parts.map((p) => p[0]).join("") : (parts[0] || "?").slice(0, 3);
    return s.slice(0, 3).toUpperCase();
  }

  function shortDate(ts) {
    const d = new Date(ts);
    return isNaN(d) ? "" : d.toLocaleDateString(undefined, { day: "numeric", month: "short" });
  }
  function clock(d) { return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" }); }
  function ago(ts) {
    const d = new Date(ts);
    if (isNaN(d) || d.getFullYear() < 2000) return "";
    const mins = Math.round((Date.now() - d.getTime()) / 60000);
    if (mins < 1) return "just now";
    if (mins < 60) return mins + " min ago";
    if (d.toDateString() === new Date().toDateString()) return clock(d);
    return shortDate(ts) + ", " + clock(d);
  }

  const errorBox = (msg) => el("div", { class: "err", role: "alert" }, msg);

  function toast(msg, bad) {
    const t = document.getElementById("toast");
    t.textContent = msg;
    t.className = bad ? "toast bad" : "toast";
    t.hidden = false;
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => { t.hidden = true; }, 5000);
  }

  // copy puts text on the clipboard. If the browser refuses, the fallback node's text is selected
  // so Ctrl+C works.
  async function copy(text, btn, fallbackNode) {
    const label = btn.textContent;
    try {
      await navigator.clipboard.writeText(text);
      btn.textContent = "Copied";
      setTimeout(() => { btn.textContent = label; }, 1500);
    } catch (e) {
      if (fallbackNode) {
        const range = document.createRange();
        range.selectNodeContents(fallbackNode);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
      }
      toast("Copying was blocked. The text is selected: press Ctrl+C.", true);
    }
  }

  function copyButton(text, opts) {
    const o = opts || {};
    const btn = el("button", { type: "button", class: "btn" + (o.cls ? " " + o.cls : "") }, "Copy");
    btn.addEventListener("click", () => copy(text, btn, o.node));
    return btn;
  }

  // codeRow is one line of text with a Copy button.
  function codeRow(text, cls) {
    const t = el("span", { class: "mono" }, text);
    const btn = el("button", { type: "button", class: "btn sm" }, "Copy");
    btn.addEventListener("click", () => copy(text, btn, t));
    return el("span", { class: "code" + (cls ? " " + cls : "") }, t, btn);
  }

  // Plain values: JSON numbers, booleans, arrays and objects are sent parsed; the rest as text.
  function parsePlain(text) {
    try {
      const v = JSON.parse(text.trim());
      if (v !== null && typeof v !== "string") return v;
    } catch (e) { /* plain text */ }
    return text;
  }
  const showPlain = (v) => (typeof v === "string" ? v : JSON.stringify(v));

  // ---- session and API ----

  // The session is kept in localStorage, so a link to the Client opened in another tab is signed
  // in while this Client runs; each start of the Client issues a new one.
  function getSession() {
    try { return localStorage.getItem(KEY); } catch (e) { return null; }
  }
  function setSession(v) {
    try {
      if (v) localStorage.setItem(KEY, v); else localStorage.removeItem(KEY);
    } catch (e) { /* storage unavailable */ }
  }

  function keepAfter() {
    if (!/^#(sessions|approvals)\//.test(location.hash)) return;
    try { localStorage.setItem(AFTER, location.hash); } catch (e) { /* storage unavailable */ }
  }
  function takeAfter() {
    try {
      const h = localStorage.getItem(AFTER);
      localStorage.removeItem(AFTER);
      return h && (/^#sessions\/[a-z2-7]{8}(\/\d+)?$/.test(h) || /^#approvals\/[a-z2-7]{8}$/.test(h)) ? h : null;
    } catch (e) { return null; }
  }

  function showGate(extra) {
    keepAfter();
    document.getElementById("app").hidden = true;
    const gate = document.getElementById("gate");
    gate.hidden = false;
    gate.replaceChildren("Run ", el("span", { class: "mono" }, "incentru"), " to open the Client; each link works once.");
    if (extra) gate.append(errorBox(extra));
  }

  async function api(method, path, body) {
    const headers = { Authorization: "Bearer " + getSession() };
    const init = { method, headers };
    if (method !== "GET") {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body === undefined ? {} : body);
    }
    let res;
    try {
      res = await fetch(path, init);
    } catch (e) {
      throw new Error("could not reach the client: " + e.message);
    }
    let data = null;
    try { data = await res.json(); } catch (e) { /* not JSON */ }
    if (res.status === 401) {
      setSession(null);
      showGate();
      throw new Error("unauthorised");
    }
    if (!res.ok) throw new Error((data && data.error) || "the request failed (" + res.status + ")");
    return data;
  }

  // ---- marks: the logo of a connection or an AI tool ----

  // A mark is a rounded square holding the system's logo or, until a logo loads or when there is
  // none, its initials. Sizes: "lg", "sm", "xs" (inline in a line of text), or the default.
  function mark(cls, ...children) {
    return el("span", { class: "mk" + (cls ? " " + cls : ""), "aria-hidden": "true" }, children);
  }

  // A connector's logo comes from a connector module, which anyone may write, so it is only ever
  // used as an image: fetched with the session and drawn as a mask in the text colour. An image
  // runs no script and loads nothing else, and the mask makes the logo follow the theme.
  const logos = new Map();
  function setLogo(m, url) {
    if (!url) return;
    if (!logos.has(url)) {
      logos.set(url, fetch(url, { headers: { Authorization: "Bearer " + getSession() } })
        .then((res) => (res.ok ? res.text() : null))
        // Text in an image can't use the Client's font, so a logo drawn with text is shown as
        // the initials instead.
        .then((svg) => (svg && !/<text[\s>]/.test(svg)
          ? URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" })) : null))
        .catch(() => null));
    }
    logos.get(url).then((src) => {
      if (!src) return;
      const g = el("span", { class: "lgm" });
      g.style.setProperty("--logo", 'url("' + src + '")');
      m.append(g);
      m.classList.add("logo");
    });
  }

  // logoMark shows a connector's logo, with the label's initials until it loads.
  function logoMark(url, label, cls) {
    const m = mark(cls, el("span", { class: "ini" }, initials(label)));
    setLogo(m, url);
    return m;
  }

  // connectionMark shows the logo of a local connection, found by its name. A connection that no
  // longer exists gets the plug glyph.
  let connectionsByName = null;
  function knownConnections() {
    if (!connectionsByName) {
      connectionsByName = api("GET", "/api/connections")
        .then((list) => new Map((list || []).map((c) => [c.name, c])))
        .catch(() => new Map());
    }
    return connectionsByName;
  }
  function connectionsChanged() { connectionsByName = null; }
  function connectionMark(name, cls) {
    const m = mark(cls);
    knownConnections().then((byName) => {
      const c = byName.get(name);
      if (!c) { m.append(icon("plug")); return; }
      m.append(el("span", { class: "ini" }, initials(c.connector)));
      setLogo(m, c.logo);
    });
    return m;
  }

  // AI tool marks, drawn from Simple Icons (CC0). Only tools whose owners allow their mark to name
  // the tool have one (docs/logos.md); any other tool shows its initials.
  const AI_MARKS = {
    lmstudio: "M14.025 0c3.492 0 5.237 0 6.571.68a6.24 6.24 0 0 1 2.725 2.724C24 4.738 24 6.484 24 9.975v4.05c0 3.492 0 5.237-.68 6.571a6.24 6.24 0 0 1-2.724 2.725c-1.334.679-3.08.679-6.571.679h-4.05c-3.492 0-5.237 0-6.571-.68A6.24 6.24 0 0 1 .68 20.597C0 19.262 0 17.516 0 14.025v-4.05c0-3.492 0-5.237.68-6.571A6.23 6.23 0 0 1 3.404.68C4.738 0 6.484 0 9.975 0zM7.688 16.313a1.313 1.313 0 0 0 0 2.625h11.625a1.313 1.313 0 0 0 0-2.625zm-3-3.75a1.313 1.313 0 0 0 0 2.624h11.625a1.313 1.313 0 0 0 0-2.624zm3-3.75a1.313 1.313 0 0 0 0 2.624h11.625a1.313 1.313 0 0 0 0-2.624zm-3-3.75a1.313 1.313 0 0 0 0 2.625h11.625a1.313 1.313 0 0 0 0-2.625z",
  };
  const AI_MATCH = [[/lm.?studio/, "lmstudio"]];
  function aiToolMark(name, cls) {
    const n = String(name || "").toLowerCase();
    const hit = AI_MATCH.find(([re]) => re.test(n));
    if (!hit) return mark(cls, el("span", { class: "ini" }, initials(name || "?")));
    const svg = document.createElementNS(SVGNS, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("fill", "currentColor");
    svg.setAttribute("aria-hidden", "true");
    const path = document.createElementNS(SVGNS, "path");
    path.setAttribute("d", AI_MARKS[hit[1]]);
    svg.append(path);
    return mark((cls ? cls + " " : "") + "brand", svg);
  }

  async function openSession() {
    const m = /(?:^#|&)t=([^&]*)/.exec(location.hash);
    if (!m) return;
    const token = decodeURIComponent(m[1]);
    history.replaceState(null, "", location.pathname);
    try {
      const res = await fetch("/api/session", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token }),
      });
      let data = null;
      try { data = await res.json(); } catch (e) { /* not JSON */ }
      if (!res.ok || !data || !data.session) {
        setSession(null);
        showGate((data && data.error) || "the link could not be used (" + res.status + ")");
        return false;
      }
      setSession(data.session);
      const after = takeAfter();
      if (after) history.replaceState(null, "", location.pathname + after);
    } catch (e) {
      showGate("could not reach the client: " + e.message);
      return false;
    }
    return true;
  }

  // ---- header, overview ----

  function setHeader(h) {
    document.getElementById("title").textContent = h.title || "";
    document.getElementById("sub").textContent = h.sub || "";
    document.getElementById("actions").replaceChildren(...(h.actions || []));
    document.title = (h.title ? h.title + " · " : "") + "incentru Client";
  }

  async function refreshOverview() {
    overview = await api("GET", "/api/overview");
    rail(overview);
    return overview;
  }

  // ---- router ----

  function parseHash() {
    const h = location.hash.replace(/^#\/?/, "");
    const parts = h.split("/");
    const first = Object.prototype.hasOwnProperty.call(MOVED, parts[0]) ? MOVED[parts[0]] : parts[0];
    const name = Object.prototype.hasOwnProperty.call(TITLES, first) ? first : "sessions";
    const known = name === first;
    if (name !== parts[0]) history.replaceState(null, "", location.pathname + "#" + (known ? [name, ...parts.slice(1)].join("/") : name));
    const arg = known && parts.length > 1 && parts[1] ? decodeURIComponent(parts.slice(1).join("/")) : null;
    return { name, arg };
  }

  // setup is where this machine stands with the three setup steps: a connection, the masking
  // chosen, and an AI tool that has made a request.
  function setup(o) {
    const done = [o.connections > 0, !!o.masking_chosen, !!o.ai_used];
    return { done, count: done.filter(Boolean).length, complete: done.every(Boolean) };
  }

  // rail shows Setup while a step is open and the number of changes waiting in Approvals.
  function rail(o) {
    const s = document.querySelector('.ri[data-route="start"]');
    if (s) s.hidden = setup(o).complete && location.hash.replace(/^#\/?/, "").split("/")[0] !== "start";
    const n = document.getElementById("pending");
    if (n) {
      n.hidden = !o.approvals_pending;
      n.textContent = o.approvals_pending > 99 ? "99+" : String(o.approvals_pending || "");
    }
  }

  async function route() {
    if (!getSession()) { showGate(); return; }
    document.getElementById("gate").hidden = true;
    document.getElementById("app").hidden = false;
    const { name, arg } = parseHash();
    const id = ++routeId;
    for (const a of document.querySelectorAll(".ri")) {
      if (a.dataset.route === (RAIL[name] || name)) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    }
    const view = document.getElementById("view");
    setHeader({ title: TITLES[name] });
    view.replaceChildren(el("p", { class: "faint" }, "Loading…"));
    const ctx = { header: (h) => { if (id === routeId) setHeader(h); }, current: () => id === routeId };
    try {
      await refreshOverview();
      const out = await Screens[name].render(arg, ctx);
      if (id === routeId) view.replaceChildren(out);
    } catch (e) {
      if (id === routeId && getSession()) view.replaceChildren(errorBox(e.message));
    }
  }

  async function start() {
    const ok = await openSession();
    if (ok === false) return;
    window.addEventListener("hashchange", route);
    route();
  }

  // ---- recommendations ----

  // recommendations fetches the next steps to set up, once per route.
  let adviceCache = null;
  function recommendations() {
    if (!adviceCache || adviceCache.id !== routeId) {
      adviceCache = { id: routeId, items: api("GET", "/api/recommendations").then((v) => v.items || []).catch(() => []) };
    }
    return adviceCache.items;
  }

  async function dismissAdvice(id, dismissed) {
    const v = await api("PUT", "/api/recommendations/dismiss", { id, dismissed });
    adviceCache = { id: routeId, items: Promise.resolve(v.items || []) };
    return v.items || [];
  }

  // adviceRow shows one recommendation: what to do, a button to the fix and Dismiss.
  function adviceRow(r, onDismiss) {
    const dismiss = el("button", { type: "button", class: "btn quiet sm" }, "Dismiss");
    const row = el("div", { class: "rl adv" },
      el("span", { class: "flex1 t13" }, r.message),
      el("span", { class: "hrow" }, el("a", { class: "btn sm", href: r.link }, r.action), dismiss));
    dismiss.addEventListener("click", async () => {
      dismiss.disabled = true;
      try {
        await dismissAdvice(r.id, true);
        onDismiss(row);
      } catch (e) {
        dismiss.disabled = false;
        toast(e.message, true);
      }
    });
    return row;
  }

  // advice is a panel of the open recommendations keep picks, at most max. It is empty and
  // hidden until they arrive, and stays hidden when there are none.
  function advice(keep, max) {
    const list = el("div", {});
    const box = el("section", { class: "pnl pad stack s6 advice", hidden: true, "aria-label": "Recommended next steps" },
      el("span", { class: "faint t125" }, "Recommended"), list);
    recommendations().then((items) => {
      const shown = items.filter((r) => !r.dismissed && keep(r)).slice(0, max || items.length);
      list.replaceChildren(...shown.map((r) => adviceRow(r, (row) => {
        row.remove();
        if (!list.children.length) box.hidden = true;
      })));
      box.hidden = !shown.length;
    });
    return box;
  }

  // shownOn picks the recommendations a place shows, and those about connection subject.
  function shownOn(where, subject) {
    return (r) => (subject ? r.subject === subject : r.where.includes(where));
  }

  // trialPanel shows what a set of locks or flows would have done to past AI calls.
  function trialPanel(v) {
    const title = (lock) => (v.titles && v.titles[lock]) || lock;
    const callRow = (c) => el("div", { class: "rl" },
      el("span", { class: "faint t125 mono" }, shortDate(c.time) + " " + clock(new Date(c.time))),
      el("span", { class: "who" }, el("span", { class: "mono t13" }, c.tool), el("span", { class: "mute t125" }, "  " + c.connection + (c.action ? " " + c.action : ""))),
      el("span", { class: "tag" }, title(c.lock)),
      el("span", { class: "faint t125" }, c.why));
    const out = [];
    if (!v.calls) {
      out.push(el("p", { class: "mute t13" }, "No AI calls are recorded in this time, so there is nothing to try against."));
    } else {
      const refused = v.refused_n === 0 ? "none would have been refused." : v.refused_n + " would have been refused:";
      out.push(el("p", { class: "t13" }, "Checked " + plural(v.calls, "call") + " from " + shortDate(v.oldest) + " on; " + refused));
    }
    const by = Object.entries(v.by_lock || {});
    if (by.length > 1) out.push(el("div", { class: "hrow" }, by.map(([k, n]) => el("span", { class: "tag" }, title(k) + ": " + n))));
    out.push(...(v.refused || []).map(callRow));
    if (v.refused_n > (v.refused || []).length) out.push(el("p", { class: "faint t125" }, "and " + (v.refused_n - v.refused.length) + " more"));
    if (v.let_through_n) {
      out.push(el("p", { class: "t13" }, plural(v.let_through_n, "refused call") + " would have run:"));
      out.push(...v.let_through.map(callRow));
    }
    for (const g of v.not_judged || []) {
      out.push(el("p", { class: "faint t125" }, title(g.lock) + " was not judged on " + plural(g.n, "call") + ": " + g.reason + "."));
    }
    return el("div", { class: "stack s6" }, ...out);
  }

  window.Screens = Screens;
  window.App = {
    trialPanel, advice, adviceRow, shownOn, recommendations, dismissAdvice,
    el, icon, api, toast, logoMark, connectionMark, connectionsChanged, aiToolMark, copy, copyButton, codeRow, errorBox, plural, humanize, initials,
    shortDate, ago, parsePlain, showPlain, route, setHeader,
    refreshOverview, overview: () => overview, setup,
  };

  document.addEventListener("DOMContentLoaded", start);
})();
