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
  // Page titles, in English; translated where they are shown.
  const TITLES = {
    home: N_("Home"), sessions: N_("History"), approvals: N_("Approvals"), connections: N_("Systems"), privacy: N_("Privacy"),
    "ai-tools": N_("AI tools"), activity: N_("History"), settings: N_("Settings"), cloud: "InCentru Cloud", start: N_("Setup"),
    connect: N_("Add a system"), health: N_("Health"), data: N_("Your data"),
  };
  // Screens that moved keep working under their earlier addresses.
  const MOVED = { "what-ai-sees": "privacy", machine: "settings" };
  // Screens reached from another screen keep its place in the rail lit.
  const RAIL = {
    start: "home", approvals: "home", connect: "connections", activity: "sessions",
    "ai-tools": "settings", cloud: "settings", health: "settings", data: "settings",
  };

  const Screens = {};

  // ---- language ----

  // The Client's text is written in English, and the English text is the key to its translation
  // in /i18n/<lang>.json. A text may hold {name} placeholders, filled from vars. Never build a
  // sentence from pieces: each whole sentence is one text, so a translation can order its words.
  const LANGS = { en: "English", ro: "Română" };
  const LANG_KEY = "incentru.language";
  let LANG = "en", CATALOG = {}, PLURAL = new Intl.PluralRules("en");

  function fill(s, vars) {
    return vars ? s.replace(/\{(\w+)\}/g, (m, k) => (Object.prototype.hasOwnProperty.call(vars, k) ? String(vars[k]) : m)) : s;
  }
  // t translates a text.
  function t(key, vars) {
    const e = CATALOG[key];
    return fill(typeof e === "string" ? e : (e && e.other) || key, vars);
  }
  // tn translates a text about n things: one is the English for one thing, other for any other
  // number; {n} is filled with n.
  function tn(n, one, other, vars) {
    const e = CATALOG[other];
    let s = n === 1 ? one : other;
    if (typeof e === "string") s = e;
    else if (e) s = e[PLURAL.select(n)] || e.other || s;
    return fill(s, Object.assign({ n }, vars));
  }
  // tx is t for a sentence with elements in it: it returns text and the nodes from vars, in the
  // translation's order, to pass to el.
  function tx(key, vars) {
    const e = CATALOG[key];
    const s = typeof e === "string" ? e : (e && e.other) || key;
    return s.split(/(\{\w+\})/).filter(Boolean).map((part) => {
      const m = /^\{(\w+)\}$/.exec(part);
      return m && vars && Object.prototype.hasOwnProperty.call(vars, m[1]) ? vars[m[1]] : part;
    });
  }
  // N_ marks a text to translate where it is shown, for texts defined before a language loads.
  function N_(key) { return key; }

  // systemLanguage is the first language of the browser's that the Client speaks.
  function systemLanguage() {
    for (const l of navigator.languages || [navigator.language || "en"]) {
      const base = String(l).toLowerCase().split("-")[0];
      if (LANGS[base]) return base;
    }
    return "en";
  }
  // savedLanguage is the choice from Settings, kept in this browser too so the page shown before
  // signing in uses it: "" follows the computer.
  function savedLanguage() {
    try { return localStorage.getItem(LANG_KEY) || ""; } catch (e) { return ""; }
  }
  function keepLanguage(choice) {
    try { if (choice) localStorage.setItem(LANG_KEY, choice); else localStorage.removeItem(LANG_KEY); } catch (e) { /* storage unavailable */ }
  }

  // useLanguage loads a language's translations and shows the page's fixed text in it.
  async function useLanguage(choice) {
    const lang = LANGS[choice] ? choice : systemLanguage();
    if (lang !== LANG) {
      let cat = {};
      if (lang !== "en") {
        try {
          const res = await fetch("/i18n/" + lang + ".json");
          if (res.ok) cat = await res.json();
        } catch (e) { /* stays in English */ }
      }
      LANG = lang;
      CATALOG = cat;
      PLURAL = new Intl.PluralRules(lang);
    }
    document.documentElement.lang = LANG;
    for (const n of document.querySelectorAll("[data-t]")) n.textContent = t(n.dataset.t);
    for (const n of document.querySelectorAll("[data-t-label]")) n.setAttribute("aria-label", t(n.dataset.tLabel));
  }

  // languageSetting is the Settings row to choose the Client's language.
  function languageSetting(current) {
    const id = "language-choice";
    const sel = el("select", { id, class: "in" },
      el("option", { value: "" }, t("Same as this computer ({language})", { language: LANGS[systemLanguage()] })),
      Object.entries(LANGS).map(([k, name]) => el("option", { value: k, lang: k }, name)));
    sel.value = current || "";
    sel.addEventListener("change", async () => {
      sel.disabled = true;
      try {
        await api("PUT", "/api/settings/language", { language: sel.value });
        keepLanguage(sel.value);
        location.reload();
      } catch (e) {
        sel.disabled = false;
        toast(e.message, true);
      }
    });
    return el("div", { class: "stack s6" },
      el("label", { for: id }, el("strong", { class: "t13" }, t("Language"))),
      el("span", { class: "mute t125" }, t("The Client follows your computer's language unless you choose one here. Names and text that come from your systems stay as they are.")),
      sel);
  }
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

  const humanize = (s) => { const t = String(s).replace(/[_-]+/g, " ").trim(); return t.charAt(0).toUpperCase() + t.slice(1); };

  function initials(key) {
    const parts = String(key).split(/[_\-\s]+/).filter(Boolean);
    const s = parts.length > 1 ? parts.map((p) => p[0]).join("") : (parts[0] || "?").slice(0, 3);
    return s.slice(0, 3).toUpperCase();
  }

  function shortDate(ts) {
    const d = new Date(ts);
    return isNaN(d) ? "" : d.toLocaleDateString(LANG, { day: "numeric", month: "short" });
  }
  function clock(d) { return d.toLocaleTimeString(LANG, { hour: "2-digit", minute: "2-digit" }); }
  function ago(ts) {
    const d = new Date(ts);
    if (isNaN(d) || d.getFullYear() < 2000) return "";
    const mins = Math.round((Date.now() - d.getTime()) / 60000);
    if (mins < 1) return t("just now");
    if (mins < 60) return new Intl.RelativeTimeFormat(LANG, { style: "short" }).format(-mins, "minute");
    if (d.toDateString() === new Date().toDateString()) return clock(d);
    return shortDate(ts) + ", " + clock(d);
  }

  const errorBox = (msg) => el("div", { class: "err", role: "alert" }, msg);

  // toast shows a short message; a bad one is read out at once by screen readers.
  function toast(msg, bad) {
    const box = document.getElementById("toast");
    box.textContent = msg;
    box.className = bad ? "toast bad" : "toast";
    box.setAttribute("role", bad ? "alert" : "status");
    box.hidden = false;
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => { box.hidden = true; }, bad ? 10000 : 5000);
  }

  // copy puts text on the clipboard. If the browser refuses, the fallback node's text is selected
  // so Ctrl+C works.
  async function copy(text, btn, fallbackNode) {
    const label = btn.textContent;
    try {
      await navigator.clipboard.writeText(text);
      btn.textContent = t("Copied");
      setTimeout(() => { btn.textContent = label; }, 1500);
    } catch (e) {
      if (fallbackNode) {
        const range = document.createRange();
        range.selectNodeContents(fallbackNode);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
      }
      toast(t("Copying was blocked. The text is selected: press Ctrl+C."), true);
    }
  }

  function copyButton(text, opts) {
    const o = opts || {};
    const btn = el("button", { type: "button", class: "btn" + (o.cls ? " " + o.cls : "") }, t("Copy"));
    btn.addEventListener("click", () => copy(text, btn, o.node));
    return btn;
  }

  // codeRow is one line of text with a Copy button.
  function codeRow(text, cls) {
    const code = el("span", { class: "mono" }, text);
    const btn = el("button", { type: "button", class: "btn sm" }, t("Copy"));
    btn.addEventListener("click", () => copy(text, btn, code));
    return el("span", { class: "code" + (cls ? " " + cls : "") }, code, btn);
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
    if (phone() || wasPhone()) {
      gate.replaceChildren(t("This phone is signed out. On your computer, open Settings and show a new code for your phone."));
    } else if (elsewhere()) {
      gate.replaceChildren(t("To open the Client on this device, make a new link or code in Settings on the computer that runs incentru. Each one works once."));
    } else {
      gate.replaceChildren(...tx("Open InCentru from your computer's menu, or run {command}, to open the Client. Each link works once.", { command: el("span", { class: "mono" }, "incentru") }));
    }
    if (extra) gate.append(errorBox(extra));
    // The incentru app's window signs itself in again.
    if (window.incentruApp) window.incentruApp.signIn();
  }

  // ---- what this browser may do ----

  // A device signed in with a code from "Approve from your phone" may only see and decide the
  // changes waiting for approval: it gets a page with no menu and only the approvals. The
  // server enforces the same limit on every request. window.incentruScope holds the scope for
  // the screens: "" for everything, "approvals" for such a device.
  // PHONE remembers that this browser was such a device, so the page it shows once signed out
  // says where to get a new code.
  const PHONE = "incentru.phone";
  window.incentruScope = "";
  const phone = () => window.incentruScope === "approvals";
  function wasPhone() {
    try { return localStorage.getItem(PHONE) === "1"; } catch (e) { return false; }
  }
  // elsewhere reports whether this page was opened from another device, at the Client's other
  // address.
  const elsewhere = () => location.hostname !== "127.0.0.1" && location.hostname !== "localhost";

  // loadScope asks the server what this browser's session may do.
  async function loadScope() {
    const me = await api("GET", "/api/me");
    window.incentruScope = (me && me.scope) || "";
    const choice = (me && me.language) || "";
    if (choice !== savedLanguage()) {
      keepLanguage(choice);
      await useLanguage(choice);
    }
    try {
      if (phone()) localStorage.setItem(PHONE, "1"); else localStorage.removeItem(PHONE);
    } catch (e) { /* storage unavailable */ }
    document.body.classList.toggle("phone", phone());
    const nav = document.querySelector(".rail");
    if (nav) nav.hidden = phone();
  }

  // phoneRoute keeps a device that may only approve changes on the approvals: the list and one
  // change. It reports whether the address had to change.
  function phoneRoute() {
    if (/^#approvals(\/[a-z2-7]{8})?$/.test(location.hash)) return false;
    history.replaceState(null, "", location.pathname + "#approvals");
    return true;
  }

  // apiText reads a plain text answer, such as a file to download.
  async function apiText(path) {
    let res;
    try {
      res = await fetch(path, { headers: { Authorization: "Bearer " + getSession(), "Accept-Language": LANG } });
    } catch (e) {
      throw new Error(t("Can't reach incentru. Is it still running?") + " " + e.message);
    }
    if (!res.ok) throw new Error(t("Something went wrong. Try again."));
    return res.text();
  }

  async function api(method, path, body) {
    const headers = { Authorization: "Bearer " + getSession(), "Accept-Language": LANG };
    const init = { method, headers };
    if (method !== "GET") {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body === undefined ? {} : body);
    }
    let res;
    try {
      res = await fetch(path, init);
    } catch (e) {
      throw new Error(t("Can't reach incentru. Is it still running?") + " " + e.message);
    }
    let data = null;
    try { data = await res.json(); } catch (e) { /* not JSON */ }
    if (res.status === 401) {
      setSession(null);
      showGate();
      throw new Error("unauthorised");
    }
    if (!res.ok) {
      const err = new Error((data && data.error) || t("Something went wrong. Try again."));
      if (data && data.detail) err.detail = data.detail;
      throw err;
    }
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

  // AI tool marks, from Simple Icons 16.40.0 (CC0), drawn in the text colour. A tool is matched by
  // the id or name it connects with, most specific pattern first ("claude-code" before "claude").
  // A tool whose mark may not be used to name it shows its initials (docs/logos.md).
  const AI_MARKS = {
    claude: "m4.7144 15.9555 4.7174-2.6471.079-.2307-.079-.1275h-.2307l-.7893-.0486-2.6956-.0729-2.3375-.0971-2.2646-.1214-.5707-.1215-.5343-.7042.0546-.3522.4797-.3218.686.0608 1.5179.1032 2.2767.1578 1.6514.0972 2.4468.255h.3886l.0546-.1579-.1336-.0971-.1032-.0972L6.973 9.8356l-2.55-1.6879-1.3356-.9714-.7225-.4918-.3643-.4614-.1578-1.0078.6557-.7225.8803.0607.2246.0607.8925.686 1.9064 1.4754 2.4893 1.8336.3643.3035.1457-.1032.0182-.0728-.164-.2733-1.3539-2.4467-1.445-2.4893-.6435-1.032-.17-.6194c-.0607-.255-.1032-.4674-.1032-.7285L6.287.1335 6.6997 0l.9957.1336.419.3642.6192 1.4147 1.0018 2.2282 1.5543 3.0296.4553.8985.2429.8318.091.255h.1579v-.1457l.1275-1.706.2368-2.0947.2307-2.6957.0789-.7589.3764-.9107.7468-.4918.5828.2793.4797.686-.0668.4433-.2853 1.8517-.5586 2.9021-.3643 1.9429h.2125l.2429-.2429.9835-1.3053 1.6514-2.0643.7286-.8196.85-.9046.5464-.4311h1.0321l.759 1.1293-.34 1.1657-1.0625 1.3478-.8804 1.1414-1.2628 1.7-.7893 1.36.0729.1093.1882-.0183 2.8535-.607 1.5421-.2794 1.8396-.3157.8318.3886.091.3946-.3278.8075-1.967.4857-2.3072.4614-3.4364.8136-.0425.0304.0486.0607 1.5482.1457.6618.0364h1.621l3.0175.2247.7892.522.4736.6376-.079.4857-1.2142.6193-1.6393-.3886-3.825-.9107-1.3113-.3279h-.1822v.1093l1.0929 1.0686 2.0035 1.8092 2.5075 2.3314.1275.5768-.3218.4554-.34-.0486-2.2039-1.6575-.85-.7468-1.9246-1.621h-.1275v.17l.4432.6496 2.3436 3.5214.1214 1.0807-.17.3521-.6071.2125-.6679-.1214-1.3721-1.9246L14.38 17.959l-1.1414-1.9428-.1397.079-.674 7.2552-.3156.3703-.7286.2793-.6071-.4614-.3218-.7468.3218-1.4753.3886-1.9246.3157-1.53.2853-1.9004.17-.6314-.0121-.0425-.1397.0182-1.4328 1.9672-2.1796 2.9446-1.7243 1.8456-.4128.164-.7164-.3704.0667-.6618.4008-.5889 2.386-3.0357 1.4389-1.882.929-1.0868-.0062-.1579h-.0546l-6.3385 4.1164-1.1293.1457-.4857-.4554.0608-.7467.2307-.2429 1.9064-1.3114Z",
    claudecode: "M21 10.5h3v3h-3v3h-1.5v3H18v-3h-1.5v3H15v-3H9v3H7.5v-3H6v3H4.5v-3H3v-3H0v-3h3v-6h18Zm-15 0h1.5v-3H6Zm10.5 0H18v-3h-1.5z",
    cursor: "M11.503.131 1.891 5.678a.84.84 0 0 0-.42.726v11.188c0 .3.162.575.42.724l9.609 5.55a1 1 0 0 0 .998 0l9.61-5.55a.84.84 0 0 0 .42-.724V6.404a.84.84 0 0 0-.42-.726L12.497.131a1.01 1.01 0 0 0-.996 0M2.657 6.338h18.55c.263 0 .43.287.297.515L12.23 22.918c-.062.107-.229.064-.229-.06V12.335a.59.59 0 0 0-.295-.51l-9.11-5.257c-.109-.063-.064-.23.061-.23",
    googlegemini: "M11.04 19.32Q12 21.51 12 24q0-2.49.93-4.68.96-2.19 2.58-3.81t3.81-2.55Q21.51 12 24 12q-2.49 0-4.68-.93a12.3 12.3 0 0 1-3.81-2.58 12.3 12.3 0 0 1-2.58-3.81Q12 2.49 12 0q0 2.49-.96 4.68-.93 2.19-2.55 3.81a12.3 12.3 0 0 1-3.81 2.58Q2.49 12 0 12q2.49 0 4.68.96 2.19.93 3.81 2.55t2.55 3.81",
    lmstudio: "M14.025 0c3.492 0 5.237 0 6.571.68a6.24 6.24 0 0 1 2.725 2.724C24 4.738 24 6.484 24 9.975v4.05c0 3.492 0 5.237-.68 6.571a6.24 6.24 0 0 1-2.724 2.725c-1.334.679-3.08.679-6.571.679h-4.05c-3.492 0-5.237 0-6.571-.68A6.24 6.24 0 0 1 .68 20.597C0 19.262 0 17.516 0 14.025v-4.05c0-3.492 0-5.237.68-6.571A6.23 6.23 0 0 1 3.404.68C4.738 0 6.484 0 9.975 0zM7.688 16.313a1.313 1.313 0 0 0 0 2.625h11.625a1.313 1.313 0 0 0 0-2.625zm-3-3.75a1.313 1.313 0 0 0 0 2.624h11.625a1.313 1.313 0 0 0 0-2.624zm3-3.75a1.313 1.313 0 0 0 0 2.624h11.625a1.313 1.313 0 0 0 0-2.624zm-3-3.75a1.313 1.313 0 0 0 0 2.625h11.625a1.313 1.313 0 0 0 0-2.625z",
  };
  const AI_MATCH = [
    [/claude.?code/, "claudecode"],
    [/claude/, "claude"],
    [/cursor/, "cursor"],
    [/gemini/, "googlegemini"],
    [/lm.?studio/, "lmstudio"],
  ];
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
    // A link may name the page to open, as the desktop shortcut's "Check for updates" does.
    const page = /&page=([a-z0-9-]+(?:\/[a-z0-9_-]+)*)(?:&|$)/.exec(location.hash);
    history.replaceState(null, "", location.pathname + (page ? "#" + page[1] : ""));
    try {
      const res = await fetch("/api/session", {
        method: "POST", headers: { "Content-Type": "application/json", "Accept-Language": LANG },
        body: JSON.stringify({ token }),
      });
      let data = null;
      try { data = await res.json(); } catch (e) { /* not JSON */ }
      if (!res.ok || !data || !data.session) {
        setSession(null);
        showGate(elsewhere() && res.status === 403 ? t("This link or code was used already or has expired.")
          : (data && data.error) || t("This link can't be used. Open a new one from incentru."));
        return false;
      }
      setSession(data.session);
      const after = takeAfter();
      if (after) history.replaceState(null, "", location.pathname + after);
    } catch (e) {
      showGate(t("Can't reach incentru. Is it still running?") + " " + e.message);
      return false;
    }
    return true;
  }

  // ---- header, overview ----

  function setHeader(h) {
    document.getElementById("title").textContent = h.title || "";
    document.getElementById("sub").textContent = h.sub || "";
    document.getElementById("actions").replaceChildren(...(h.actions || []));
    baseTitle = (h.title ? h.title + " · " : "") + t("incentru Client");
    drawTitle();
  }

  // drawTitle puts the number of changes that wait for approval before the page title.
  let baseTitle = "incentru Client", waiting = 0;
  function drawTitle() {
    document.title = (waiting ? "(" + waiting + ") " : "") + baseTitle;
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
    const name = Object.prototype.hasOwnProperty.call(TITLES, first) ? first : "home";
    const known = name === first;
    if (name !== parts[0]) history.replaceState(null, "", location.pathname + "#" + (known ? [name, ...parts.slice(1)].join("/") : name));
    const arg = known && parts.length > 1 && parts[1] ? decodeURIComponent(parts.slice(1).join("/")) : null;
    return { name, arg };
  }

  // setup is where this computer stands with the three setup steps: a connection, the masking
  // chosen, and an AI tool that has made a request.
  function setup(o) {
    const done = [o.connections > 0, !!o.masking_chosen, !!o.ai_used];
    return { done, count: done.filter(Boolean).length, complete: done.every(Boolean) };
  }

  // rail shows the number of changes waiting for approval on Home.
  function rail(o) {
    drawPaused(!!o.paused);
    waiting = o.approvals_pending || 0;
    drawTitle();
    const n = document.getElementById("pending");
    if (n) {
      n.hidden = !o.approvals_pending;
      n.textContent = o.approvals_pending > 99 ? "99+" : String(o.approvals_pending || "");
      const home = n.closest("a");
      const label = t("Home");
      home.setAttribute("aria-label", o.approvals_pending
        ? label + ", " + tn(o.approvals_pending, "{n} change waits for approval", "{n} changes wait for approval") : label);
    }
  }

  // drawPaused shows, on every page, that AI access is paused, with the way to resume it.
  function drawPaused(paused) {
    const b = document.getElementById("paused");
    if (!b) return;
    b.hidden = !paused;
    if (!paused) { b.replaceChildren(); return; }
    const resume = el("button", { type: "button", class: "btn sm" }, t("Resume"));
    resume.addEventListener("click", async () => {
      resume.disabled = true;
      try { await setPaused(false); } catch (e) { toast(e.message); resume.disabled = false; }
    });
    b.replaceChildren(el("span", { class: "grow" },
      el("strong", {}, t("AI access is paused.")), " ", t("Your AI tool can't use your systems.")), resume);
  }

  // setPaused pauses or resumes AI access and redraws the page.
  async function setPaused(paused) {
    await api("PUT", "/api/pause", { paused });
    toast(paused ? t("AI access is paused.") : t("AI access is on again."));
    route();
  }

  async function route() {
    if (!getSession()) { showGate(); return; }
    if (phone() && phoneRoute()) { route(); return; }
    document.getElementById("gate").hidden = true;
    document.getElementById("app").hidden = false;
    const { name, arg } = parseHash();
    const id = ++routeId;
    for (const a of document.querySelectorAll(".ri")) {
      if (a.dataset.route === (RAIL[name] || name)) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    }
    const view = document.getElementById("view");
    const moved = lastRoute !== null && lastRoute !== location.hash;
    lastRoute = location.hash;
    setHeader({ title: t(TITLES[name]) });
    view.setAttribute("aria-busy", "true");
    view.replaceChildren(el("p", { class: "faint", role: "status" }, t("Loading…")));
    // After moving to another page, a keyboard or screen reader user starts at its title.
    if (moved) document.getElementById("title").focus({ preventScroll: true });
    const ctx = { header: (h) => { if (id === routeId) setHeader(h); }, current: () => id === routeId };
    try {
      // A phone may not read the overview; the screens get an empty one.
      if (phone()) overview = overview || {};
      else await refreshOverview();
      const out = await Screens[name].render(arg, ctx);
      if (id === routeId) view.replaceChildren(out);
    } catch (e) {
      if (id === routeId && getSession()) view.replaceChildren(errorBox(e.message));
    } finally {
      if (id === routeId) view.removeAttribute("aria-busy");
    }
  }
  let lastRoute = null;

  async function start() {
    await useLanguage(savedLanguage());
    // The skip link moves focus without changing the address, which picks the page.
    document.querySelector(".skip").addEventListener("click", (e) => {
      e.preventDefault();
      document.getElementById("view").focus();
    });
    // A new one-time link opened over this page only changes what follows the #: load the page
    // again, so it signs in with it.
    window.addEventListener("hashchange", (e) => {
      if (!/(?:^#|&)t=/.test(location.hash)) return;
      e.stopImmediatePropagation();
      location.reload();
    });
    const ok = await openSession();
    if (ok === false) return;
    if (getSession()) {
      try {
        await loadScope();
      } catch (e) {
        if (getSession()) showGate(e.message);
        return;
      }
    }
    // A Client opened without a page starts on the first-run setup until it is finished or skipped.
    if (!phone() && !location.hash.replace(/^#\/?/, "")) {
      try {
        const o = await api("GET", "/api/overview");
        if (!o.first_run_closed && !setup(o).complete) history.replaceState(null, "", location.pathname + "#start");
      } catch (e) { /* route shows the error */ }
    }
    window.addEventListener("hashchange", route);
    route();
  }

  // historySwitch moves between the two views of History: the AI conversations and every request.
  function historySwitch(current) {
    const link = (route, label) => el("a", { href: "#" + route, "aria-current": route === current ? "page" : false }, label);
    return el("nav", { class: "seg", "aria-label": t("History") }, link("sessions", t("Conversations")), link("activity", t("Every request")));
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
    const dismiss = el("button", { type: "button", class: "btn quiet sm" }, t("Dismiss"));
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
    const box = el("section", { class: "pnl pad stack s6 advice", hidden: true, "aria-label": t("Recommended next steps") },
      el("span", { class: "faint t125" }, t("Recommended")), list);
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
      out.push(el("p", { class: "mute t13" }, t("Your AI tool made no requests in this time, so there is nothing to try this on.")));
    } else {
      out.push(el("p", { class: "t13" }, tn(v.calls, "Checked {n} request since {date}.", "Checked {n} requests since {date}.", { date: shortDate(v.oldest) }),
        " ", v.refused_n === 0 ? t("None would have been stopped.") : tn(v.refused_n, "{n} would have been stopped:", "{n} would have been stopped:")));
    }
    const by = Object.entries(v.by_lock || {});
    if (by.length > 1) out.push(el("div", { class: "hrow" }, by.map(([k, n]) => el("span", { class: "tag" }, title(k) + ": " + n))));
    out.push(...(v.refused || []).map(callRow));
    if (v.refused_n > (v.refused || []).length) out.push(el("p", { class: "faint t125" }, tn(v.refused_n - v.refused.length, "and {n} more", "and {n} more")));
    if (v.let_through_n) {
      out.push(el("p", { class: "t13" }, tn(v.let_through_n, "{n} request that was stopped would have run:", "{n} requests that were stopped would have run:")));
      out.push(...v.let_through.map(callRow));
    }
    for (const g of v.not_judged || []) {
      out.push(el("p", { class: "faint t125" }, tn(g.n, "{rule} could not be checked on {n} request: {reason}.", "{rule} could not be checked on {n} requests: {reason}.", { rule: title(g.lock), reason: g.reason })));
    }
    return el("div", { class: "stack s6" }, ...out);
  }

  // guides returns the step-by-step guides, fetched once; an empty list if they can't be read.
  let guidesPromise = null;
  function guides() {
    if (!guidesPromise) {
      guidesPromise = api("GET", "/api/guides").then((l) => (Array.isArray(l) ? l : []), () => []);
    }
    return guidesPromise;
  }

  // guideLinks returns a block that fills with links to the guides about a system, or to a list of
  // guides by key (all guides when neither is given). It stays hidden when nothing matches.
  function guideLinks({ system, only, heading } = {}) {
    const box = el("div", { class: "stack s6", hidden: true });
    guides().then((all) => {
      const list = all.filter((g) => {
        if (only) return only.includes(g.key);
        if (system) return (g.systems || []).includes(system);
        return true;
      });
      if (!list.length) return;
      box.replaceChildren(
        ...(heading === "" ? [] : [el("strong", { class: "t13" }, heading || t("Step-by-step guides"))]),
        ...list.map((g) => el("div", {}, el("a", { class: "ul t13", href: g.url, target: "_blank", rel: "noopener noreferrer" }, g.title))));
      box.hidden = false;
    });
    return box;
  }

  window.Screens = Screens;
  window.t = t;
  window.tn = tn;
  window.tx = tx;
  window.N_ = N_;
  window.App = {
    guides, guideLinks,
    trialPanel, advice, adviceRow, shownOn, recommendations, dismissAdvice,
    t, tn, tx, N_, lang: () => LANG, languageSetting,
    el, icon, api, toast, logoMark, connectionMark, connectionsChanged, aiToolMark, historySwitch, copy, copyButton, codeRow, errorBox, humanize, initials,
    shortDate, ago, parsePlain, showPlain, route, setHeader,
    refreshOverview, overview: () => overview, setup, setPaused, apiText,
  };

  document.addEventListener("DOMContentLoaded", start);
})();
