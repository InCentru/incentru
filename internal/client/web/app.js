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
        .then((res) => (res.ok ? res.blob() : null))
        .then((b) => (b ? URL.createObjectURL(b) : null))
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
    claude: "m4.7144 15.9555 4.7174-2.6471.079-.2307-.079-.1275h-.2307l-.7893-.0486-2.6956-.0729-2.3375-.0971-2.2646-.1214-.5707-.1215-.5343-.7042.0546-.3522.4797-.3218.686.0608 1.5179.1032 2.2767.1578 1.6514.0972 2.4468.255h.3886l.0546-.1579-.1336-.0971-.1032-.0972L6.973 9.8356l-2.55-1.6879-1.3356-.9714-.7225-.4918-.3643-.4614-.1578-1.0078.6557-.7225.8803.0607.2246.0607.8925.686 1.9064 1.4754 2.4893 1.8336.3643.3035.1457-.1032.0182-.0728-.164-.2733-1.3539-2.4467-1.445-2.4893-.6435-1.032-.17-.6194c-.0607-.255-.1032-.4674-.1032-.7285L6.287.1335 6.6997 0l.9957.1336.419.3642.6192 1.4147 1.0018 2.2282 1.5543 3.0296.4553.8985.2429.8318.091.255h.1579v-.1457l.1275-1.706.2368-2.0947.2307-2.6957.0789-.7589.3764-.9107.7468-.4918.5828.2793.4797.686-.0668.4433-.2853 1.8517-.5586 2.9021-.3643 1.9429h.2125l.2429-.2429.9835-1.3053 1.6514-2.0643.7286-.8196.85-.9046.5464-.4311h1.0321l.759 1.1293-.34 1.1657-1.0625 1.3478-.8804 1.1414-1.2628 1.7-.7893 1.36.0729.1093.1882-.0183 2.8535-.607 1.5421-.2794 1.8396-.3157.8318.3886.091.3946-.3278.8075-1.967.4857-2.3072.4614-3.4364.8136-.0425.0304.0486.0607 1.5482.1457.6618.0364h1.621l3.0175.2247.7892.522.4736.6376-.079.4857-1.2142.6193-1.6393-.3886-3.825-.9107-1.3113-.3279h-.1822v.1093l1.0929 1.0686 2.0035 1.8092 2.5075 2.3314.1275.5768-.3218.4554-.34-.0486-2.2039-1.6575-.85-.7468-1.9246-1.621h-.1275v.17l.4432.6496 2.3436 3.5214.1214 1.0807-.17.3521-.6071.2125-.6679-.1214-1.3721-1.9246L14.38 17.959l-1.1414-1.9428-.1397.079-.674 7.2552-.3156.3703-.7286.2793-.6071-.4614-.3218-.7468.3218-1.4753.3886-1.9246.3157-1.53.2853-1.9004.17-.6314-.0121-.0425-.1397.0182-1.4328 1.9672-2.1796 2.9446-1.7243 1.8456-.4128.164-.7164-.3704.0667-.6618.4008-.5889 2.386-3.0357 1.4389-1.882.929-1.0868-.0062-.1579h-.0546l-6.3385 4.1164-1.1293.1457-.4857-.4554.0608-.7467.2307-.2429 1.9064-1.3114Z",
    cursor: "M11.503.131 1.891 5.678a.84.84 0 0 0-.42.726v11.188c0 .3.162.575.42.724l9.609 5.55a1 1 0 0 0 .998 0l9.61-5.55a.84.84 0 0 0 .42-.724V6.404a.84.84 0 0 0-.42-.726L12.497.131a1.01 1.01 0 0 0-.996 0M2.657 6.338h18.55c.263 0 .43.287.297.515L12.23 22.918c-.062.107-.229.064-.229-.06V12.335a.59.59 0 0 0-.295-.51l-9.11-5.257c-.109-.063-.064-.23.061-.23",
    lmstudio: "M14.025 0c3.492 0 5.237 0 6.571.68a6.24 6.24 0 0 1 2.725 2.724C24 4.738 24 6.484 24 9.975v4.05c0 3.492 0 5.237-.68 6.571a6.24 6.24 0 0 1-2.724 2.725c-1.334.679-3.08.679-6.571.679h-4.05c-3.492 0-5.237 0-6.571-.68A6.24 6.24 0 0 1 .68 20.597C0 19.262 0 17.516 0 14.025v-4.05c0-3.492 0-5.237.68-6.571A6.23 6.23 0 0 1 3.404.68C4.738 0 6.484 0 9.975 0zM7.688 16.313a1.313 1.313 0 0 0 0 2.625h11.625a1.313 1.313 0 0 0 0-2.625zm-3-3.75a1.313 1.313 0 0 0 0 2.624h11.625a1.313 1.313 0 0 0 0-2.624zm3-3.75a1.313 1.313 0 0 0 0 2.624h11.625a1.313 1.313 0 0 0 0-2.624zm-3-3.75a1.313 1.313 0 0 0 0 2.625h11.625a1.313 1.313 0 0 0 0-2.625z",
    ollama: "M16.361 10.26a.894.894 0 0 0-.558.47l-.072.148.001.207c0 .193.004.217.059.353.076.193.152.312.291.448.24.238.51.3.872.205a.86.86 0 0 0 .517-.436.752.752 0 0 0 .08-.498c-.064-.453-.33-.782-.724-.897a1.06 1.06 0 0 0-.466 0zm-9.203.005c-.305.096-.533.32-.65.639a1.187 1.187 0 0 0-.06.52c.057.309.31.59.598.667.362.095.632.033.872-.205.14-.136.215-.255.291-.448.055-.136.059-.16.059-.353l.001-.207-.072-.148a.894.894 0 0 0-.565-.472 1.02 1.02 0 0 0-.474.007Zm4.184 2c-.131.071-.223.25-.195.383.031.143.157.288.353.407.105.063.112.072.117.136.004.038-.01.146-.029.243-.02.094-.036.194-.036.222.002.074.07.195.143.253.064.052.076.054.255.059.164.005.198.001.264-.03.169-.082.212-.234.15-.525-.052-.243-.042-.28.087-.355.137-.08.281-.219.324-.314a.365.365 0 0 0-.175-.48.394.394 0 0 0-.181-.033c-.126 0-.207.03-.355.124l-.085.053-.053-.032c-.219-.13-.259-.145-.391-.143a.396.396 0 0 0-.193.032zm.39-2.195c-.373.036-.475.05-.654.086-.291.06-.68.195-.951.328-.94.46-1.589 1.226-1.787 2.114-.04.176-.045.234-.045.53 0 .294.005.357.043.524.264 1.16 1.332 2.017 2.714 2.173.3.033 1.596.033 1.896 0 1.11-.125 2.064-.727 2.493-1.571.114-.226.169-.372.22-.602.039-.167.044-.23.044-.523 0-.297-.005-.355-.045-.531-.288-1.29-1.539-2.304-3.072-2.497a6.873 6.873 0 0 0-.855-.031zm.645.937a3.283 3.283 0 0 1 1.44.514c.223.148.537.458.671.662.166.251.26.508.303.82.02.143.01.251-.043.482-.08.345-.332.705-.672.957a3.115 3.115 0 0 1-.689.348c-.382.122-.632.144-1.525.138-.582-.006-.686-.01-.853-.042-.57-.107-1.022-.334-1.35-.68-.264-.28-.385-.535-.45-.946-.03-.192.025-.509.137-.776.136-.326.488-.73.836-.963.403-.269.934-.46 1.422-.512.187-.02.586-.02.773-.002zm-5.503-11a1.653 1.653 0 0 0-.683.298C5.617.74 5.173 1.666 4.985 2.819c-.07.436-.119 1.04-.119 1.503 0 .544.064 1.24.155 1.721.02.107.031.202.023.208a8.12 8.12 0 0 1-.187.152 5.324 5.324 0 0 0-.949 1.02 5.49 5.49 0 0 0-.94 2.339 6.625 6.625 0 0 0-.023 1.357c.091.78.325 1.438.727 2.04l.13.195-.037.064c-.269.452-.498 1.105-.605 1.732-.084.496-.095.629-.095 1.294 0 .67.009.803.088 1.266.095.555.288 1.143.503 1.534.071.128.243.393.264.407.007.003-.014.067-.046.141a7.405 7.405 0 0 0-.548 1.873c-.062.417-.071.552-.071.991 0 .56.031.832.148 1.279L3.42 24h1.478l-.05-.091c-.297-.552-.325-1.575-.068-2.597.117-.472.25-.819.498-1.296l.148-.29v-.177c0-.165-.003-.184-.057-.293a.915.915 0 0 0-.194-.25 1.74 1.74 0 0 1-.385-.543c-.424-.92-.506-2.286-.208-3.451.124-.486.329-.918.544-1.154a.787.787 0 0 0 .223-.531c0-.195-.07-.355-.224-.522a3.136 3.136 0 0 1-.817-1.729c-.14-.96.114-2.005.69-2.834.563-.814 1.353-1.336 2.237-1.475.199-.033.57-.028.776.01.226.04.367.028.512-.041.179-.085.268-.19.374-.431.093-.215.165-.333.36-.576.234-.29.46-.489.822-.729.413-.27.884-.467 1.352-.561.17-.035.25-.04.569-.04.319 0 .398.005.569.04a4.07 4.07 0 0 1 1.914.997c.117.109.398.457.488.602.034.057.095.177.132.267.105.241.195.346.374.43.14.068.286.082.503.045.343-.058.607-.053.943.016 1.144.23 2.14 1.173 2.581 2.437.385 1.108.276 2.267-.296 3.153-.097.15-.193.27-.333.419-.301.322-.301.722-.001 1.053.493.539.801 1.866.708 3.036-.062.772-.26 1.463-.533 1.854a2.096 2.096 0 0 1-.224.258.916.916 0 0 0-.194.25c-.054.109-.057.128-.057.293v.178l.148.29c.248.476.38.823.498 1.295.253 1.008.231 2.01-.059 2.581a.845.845 0 0 0-.044.098c0 .006.329.009.732.009h.73l.02-.074.036-.134c.019-.076.057-.3.088-.516.029-.217.029-1.016 0-1.258-.11-.875-.295-1.57-.597-2.226-.032-.074-.053-.138-.046-.141.008-.005.057-.074.108-.152.376-.569.607-1.284.724-2.228.031-.26.031-1.378 0-1.628-.083-.645-.182-1.082-.348-1.525a6.083 6.083 0 0 0-.329-.7l-.038-.064.131-.194c.402-.604.636-1.262.727-2.04a6.625 6.625 0 0 0-.024-1.358 5.512 5.512 0 0 0-.939-2.339 5.325 5.325 0 0 0-.95-1.02 8.097 8.097 0 0 1-.186-.152.692.692 0 0 1 .023-.208c.208-1.087.201-2.443-.017-3.503-.19-.924-.535-1.658-.98-2.082-.354-.338-.716-.482-1.15-.455-.996.059-1.8 1.205-2.116 3.01a6.805 6.805 0 0 0-.097.726c0 .036-.007.066-.015.066a.96.96 0 0 1-.149-.078A4.857 4.857 0 0 0 12 3.03c-.832 0-1.687.243-2.456.698a.958.958 0 0 1-.148.078c-.008 0-.015-.03-.015-.066a6.71 6.71 0 0 0-.097-.725C8.997 1.392 8.337.319 7.46.048a2.096 2.096 0 0 0-.585-.041Zm.293 1.402c.248.197.523.759.682 1.388.03.113.06.244.069.292.007.047.026.152.041.233.067.365.098.76.102 1.24l.002.475-.12.175-.118.178h-.278c-.324 0-.646.041-.954.124l-.238.06c-.033.007-.038-.003-.057-.144a8.438 8.438 0 0 1 .016-2.323c.124-.788.413-1.501.696-1.711.067-.05.079-.049.157.013zm9.825-.012c.17.126.358.46.498.888.28.854.36 2.028.212 3.145-.019.14-.024.151-.057.144l-.238-.06a3.693 3.693 0 0 0-.954-.124h-.278l-.119-.178-.119-.175.002-.474c.004-.669.066-1.19.214-1.772.157-.623.434-1.185.68-1.382.078-.062.09-.063.159-.012z",
  };
  const AI_MATCH = [[/claude/, "claude"], [/cursor/, "cursor"], [/lm.?studio/, "lmstudio"], [/ollama/, "ollama"]];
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
