"use strict";

const KEY = "incentru-session";
const GATE = "Open the link `incentru client` printed; each link works once.";
const SECTIONS = [
  ["node", "Node"], ["connections", "Connections"], ["masking", "Masking"],
  ["ai-tools", "AI tools"], ["organisation", "Organisation"],
];
const ENROLLED_NOTE = "The control plane's settings take the place of these while the node runs.";

const view = document.getElementById("view");
const nav = document.getElementById("nav");
const gate = document.getElementById("gate");
let current = "node";
let overview = null;

// ---- helpers ----

function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (k === "spellcheck") { node.setAttribute(k, String(v)); continue; }
    if (v === false || v === null || v === undefined) continue;
    if (k === "class") node.className = v;
    else if (k === "on") for (const [ev, fn] of Object.entries(v)) node.addEventListener(ev, fn);
    else if (k in node && k !== "list") node[k] = v;
    else node.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    node.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return node;
}

function getSession() {
  try { return sessionStorage.getItem(KEY); } catch (e) { return null; }
}
function setSession(v) {
  try {
    if (v) sessionStorage.setItem(KEY, v); else sessionStorage.removeItem(KEY);
  } catch (e) { /* storage unavailable */ }
}

function showGate(extra) {
  nav.hidden = true;
  view.replaceChildren();
  gate.hidden = false;
  gate.replaceChildren(GATE);
  if (extra) gate.append(el("div", { class: "error" }, extra));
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

function errorBox(msg) { return el("div", { class: "error", role: "alert" }, msg); }

function facts(pairs) {
  const dl = el("dl", { class: "facts" });
  for (const [k, v] of pairs) dl.append(el("dt", {}, k), el("dd", {}, v));
  return dl;
}

function field(label, input, hint) {
  return el("div", {}, el("label", { class: "label" }, label, input), hint ? el("div", { class: "hint" }, hint) : null);
}

// Plain values: JSON numbers, booleans, arrays and objects are sent parsed; the rest as text.
function parsePlain(text) {
  const t = text.trim();
  try {
    const v = JSON.parse(t);
    if (v !== null && typeof v !== "string") return v;
  } catch (e) { /* plain text */ }
  return text;
}
function showPlain(v) {
  return typeof v === "string" ? v : JSON.stringify(v);
}

function select(options, value) {
  const s = el("select");
  for (const o of options) {
    const [val, text] = Array.isArray(o) ? o : [o, o];
    s.append(el("option", { value: val }, text));
  }
  s.value = value;
  return s;
}

// ---- navigation ----

function buildNav() {
  nav.replaceChildren();
  for (const [id, label] of SECTIONS) {
    nav.append(el("button", {
      type: "button", id: "nav-" + id, on: { click: () => show(id) },
    }, label));
  }
  nav.hidden = false;
}

async function show(id) {
  current = id;
  for (const [sid] of SECTIONS) {
    document.getElementById("nav-" + sid).setAttribute("aria-current", String(sid === id));
  }
  view.replaceChildren(el("p", {}, "Loading…"));
  const render = { node: renderNode, connections: renderConnections, masking: renderMasking, "ai-tools": renderAITools, organisation: renderOrganisation }[id];
  try {
    const out = await render();
    if (current === id) view.replaceChildren(out);
  } catch (e) {
    if (current === id && getSession()) view.replaceChildren(errorBox(e.message));
  }
}

// ---- Node ----

async function renderNode() {
  const o = overview = await api("GET", "/api/overview");
  const pairs = [["Version", o.version], ["State directory", o.state_dir], ["Enrolled", o.enrolled ? "yes" : "no"]];
  if (o.enrolled) {
    pairs.push(["Organisation id", o.org_id], ["Agent id", o.agent_id], ["Name", o.agent_name || "(none)"], ["Control plane", o.control_plane]);
  }
  pairs.push(["Connections", String(o.connections)], ["Masking", o.masking],
    ["Masking floor", o.masking_floor || "none"], ["Locks", o.locks || "none"]);
  return el("div", {}, el("h2", {}, "Node"), el("div", { class: "panel" }, facts(pairs)),
    o.enrolled ? el("div", { class: "note" }, ENROLLED_NOTE) : null);
}

// ---- Connections ----

async function renderConnections() {
  const list = await api("GET", "/api/connections");
  const root = el("div", {}, el("h2", {}, "Connections"));
  const body = el("div");
  const refresh = () => show("connections");
  const add = el("button", { type: "button", on: { click: () => openForm(body, null, refresh) } }, "Add connection");
  root.append(el("div", { class: "actions" }, add), body);
  const holder = el("div");
  body.append(holder);
  if (!list || list.length === 0) {
    holder.append(el("p", {}, "No connections yet."));
  } else {
    const enrolled = list.some((c) => c.import);
    const head = el("tr", {}, el("th", {}, "Name"), el("th", {}, "Connector"),
      enrolled ? el("th", {}, "Organisation") : null, el("th", {}, "Actions"));
    const table = el("table", {}, el("thead", {}, head));
    const tb = el("tbody");
    for (const c of list) tb.append(connectionRow(c, body, refresh, enrolled));
    table.append(tb);
    holder.append(table);
  }
  return root;
}

// importText says where a connection stands with the organisation.
function importText(c) {
  switch (c.import) {
    case "imported": return "Imported as " + c.imported_as;
    case "pending": return "Importing… (restart `incentru up` if it is not running)";
    case "declined": return "Local only";
    case "refused": return "Refused: " + c.import_problem;
    case "undecided": return "Not chosen";
  }
  return "";
}

// chooseImports sends the owner's choices and returns the connections as they stand after.
function chooseImports(choices) {
  return api("POST", "/api/imports", { choices });
}

// checksList shows a test's checks as lines of text, then what it found.
function checksList(output) {
  const ul = el("ul", {});
  for (const c of output.checks) {
    const mark = c.ok === true ? "✓" : c.ok === false ? "✕" : "?";
    const item = el("li", {}, mark + " " + (c.title || ""));
    if (c.detail) item.append(el("div", { class: "hint" }, c.detail));
    if (c.ok === false && c.fix) item.append(el("div", { class: "hint" }, "Fix: " + c.fix));
    ul.append(item);
  }
  const counts = output.counts || {};
  const capped = output.counts_capped || [];
  const found = ["people", "groups", "folders"].filter((k) => typeof counts[k] === "number")
    .map((k) => counts[k] + (capped.includes(k) ? "+" : "") + " " + k);
  if (found.length) ul.append(el("li", {}, "Found: " + found.join(", ")));
  return ul;
}

function connectionRow(c, body, refresh, enrolled) {
  const result = el("div");
  const test = el("button", { type: "button" }, "Test");
  test.addEventListener("click", async () => {
    test.disabled = true;
    result.replaceChildren("Testing…");
    try {
      const r = await api("POST", "/api/connections/" + encodeURIComponent(c.name) + "/test", {});
      result.replaceChildren(r.works ? "Works" : "Does not work: " + (r.message || ""));
      if (r.output && Array.isArray(r.output.checks)) {
        result.append(checksList(r.output));
      } else if (r.output !== undefined && r.output !== null) {
        result.append(el("pre", { class: "mono" }, JSON.stringify(r.output, null, 2)));
      }
    } catch (e) {
      result.replaceChildren(errorBox(e.message));
    }
    test.disabled = false;
  });
  const imported = c.import === "imported";
  const edit = imported ? null : el("button", { type: "button", on: { click: () => openForm(body, c, refresh) } }, "Edit");
  let bring = null;
  if (enrolled && ["undecided", "declined", "refused"].includes(c.import)) {
    bring = el("button", { type: "button" }, "Import");
    bring.addEventListener("click", async () => {
      bring.disabled = true;
      try {
        await chooseImports([{ name: c.name, import: true, personal: true }]);
        refresh();
      } catch (e) {
        result.replaceChildren(errorBox(e.message));
        bring.disabled = false;
      }
    });
  }
  const remove = el("button", { type: "button" }, "Remove");
  remove.addEventListener("click", async () => {
    if (!confirm("Remove the connection " + c.name + "?")) return;
    try {
      await api("DELETE", "/api/connections/" + encodeURIComponent(c.name));
      refresh();
    } catch (e) {
      result.replaceChildren(errorBox(e.message));
    }
  });
  return el("tr", {}, el("td", { class: "mono" }, c.name), el("td", {}, c.connector),
    enrolled ? el("td", {}, importText(c), c.personal ? el("div", { class: "hint" }, "Uses its owner's own credentials") : null) : null,
    el("td", {}, el("div", { class: "actions" }, test, bring, edit, remove), result));
}

// existing: a ConnectionView, or null to add a new one.
async function openForm(body, existing, refresh) {
  const prior = body.querySelector(".connform");
  if (prior) prior.remove();
  let connectors;
  try {
    connectors = await api("GET", "/api/connectors");
  } catch (e) {
    body.prepend(errorBox(e.message));
    return;
  }
  connectors = connectors || [];
  const isNew = !existing;
  const panel = el("form", { class: "panel connform", autocomplete: "off" });
  panel.append(el("h3", {}, isNew ? "Add connection" : "Edit " + existing.name));
  const errors = el("div");

  const connSelect = select(connectors.map((c) => [c.key, c.key + " (" + c.version + ")"]), isNew ? (connectors[0] || {}).key || "" : existing.connector);
  connSelect.disabled = !isNew;
  const nameInput = el("input", { type: "text", class: "mono", placeholder: "my-connection", value: isNew ? "" : existing.name, disabled: !isNew, autocapitalize: "off", spellcheck: false });
  panel.append(field("Connector", connSelect),
    field("Name", nameInput, "Lower-case letters, digits, '-' and '_'."));

  const fieldsBox = el("div");
  panel.append(el("span", { class: "label" }, "Fields"), fieldsBox);
  const rows = []; // {name, secret, input, removeBox, existing, custom, nameInput, secretBox}

  const config = isNew ? {} : (existing.config || {});
  const addRow = (name, o) => {
    const r = Object.assign({ name, custom: false, existing: false, secret: false }, o);
    const input = el("input", { type: r.secret ? "password" : "text", class: "mono" });
    if (r.secret) input.autocomplete = "new-password";
    if (r.existing && r.secret) input.placeholder = "leave empty to keep";
    if (r.existing && !r.secret) input.value = showPlain(config[name]);
    r.start = input.value;
    r.input = input;
    const row = el("div", { class: "row" });
    if (r.custom) {
      r.nameInput = el("input", { type: "text", class: "mono", placeholder: "field name", "aria-label": "Field name" });
      r.secretBox = el("input", { type: "checkbox", on: { change: () => { input.type = r.secretBox.checked ? "password" : "text"; } } });
      row.append(r.nameInput, input,
        el("span", { class: "inline" }, el("label", { class: "inline" }, r.secretBox, "secret"),
          el("button", { type: "button", on: { click: () => { row.remove(); rows.splice(rows.indexOf(r), 1); } } }, "Remove")));
    } else {
      input.setAttribute("aria-label", name);
      r.removeBox = el("input", { type: "checkbox" });
      row.append(el("span", { class: "mono" }, name + (r.secret ? " (secret)" : "")), input,
        r.existing ? el("label", { class: "inline" }, r.removeBox, "Remove") : el("span"));
    }
    rows.push(r);
    fieldsBox.append(row);
  };

  const connectorInfo = () => connectors.find((c) => c.key === connSelect.value);
  const known = () => {
    rows.length = 0;
    fieldsBox.replaceChildren();
    const info = connectorInfo();
    const declared = new Map(((info && info.fields) || []).map((f) => [f.name, f.secret]));
    for (const [n, secret] of declared) {
      addRow(n, { secret, existing: !isNew && n in config });
    }
    for (const n of Object.keys(config)) {
      if (!declared.has(n)) addRow(n, { secret: config[n] === "(secret)", existing: true });
    }
    for (const r of rows) {
      if (r.existing && config[r.name] === "(secret)") { r.secret = true; r.input.type = "password"; r.input.autocomplete = "new-password"; r.input.placeholder = "leave empty to keep"; }
    }
  };
  known();
  connSelect.addEventListener("change", known);

  panel.append(el("div", { class: "actions" }, el("button", { type: "button", on: { click: () => addRow("", { custom: true }) } }, "Add field")));

  const save = el("button", { type: "submit" }, "Save");
  const cancel = el("button", { type: "button", on: { click: () => panel.remove() } }, "Cancel");
  panel.append(errors, el("div", { class: "actions" }, save, cancel));

  panel.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const set = {}, secrets = {}, unset = [];
    for (const r of rows) {
      const name = r.custom ? r.nameInput.value.trim() : r.name;
      const secret = r.custom ? r.secretBox.checked : r.secret;
      if (r.removeBox && r.removeBox.checked) { unset.push(name); continue; }
      const val = r.input.value;
      if (!name || val === "") continue;
      if (secret) secrets[name] = val;
      else if (r.existing && val === r.start) continue;
      else set[name] = parsePlain(val);
    }
    const payload = { set, secrets };
    let method = "PUT", path = "/api/connections/" + encodeURIComponent(existing && existing.name);
    if (isNew) {
      method = "POST"; path = "/api/connections";
      payload.name = nameInput.value.trim();
      payload.connector = connSelect.value;
    } else {
      payload.unset = unset;
    }
    save.disabled = true;
    try {
      await api(method, path, payload);
      refresh();
    } catch (e) {
      errors.replaceChildren(errorBox(e.message));
      save.disabled = false;
    }
  });
  body.prepend(panel);
}

// ---- Masking ----

async function renderMasking() {
  const [m, conns] = await Promise.all([api("GET", "/api/masking"), api("GET", "/api/connections")]);
  const names = (conns || []).map((c) => c.name);
  const root = el("div", {}, el("h2", {}, "Masking"));
  if (m.floor) root.append(el("div", { class: "note" }, "Masking floor set by the owner: " + m.floor));
  if (m.enrolled) root.append(el("div", { class: "note" }, ENROLLED_NOTE));

  const level = select(["layout", "masked", "real"], m.level);
  const plain = el("input", { type: "text", class: "mono", placeholder: "field-one, field-two", value: (m.plain || []).join(", ") });
  const excBox = el("div");
  const rowsList = [];
  const addExc = (e) => {
    const f = el("input", { type: "text", class: "mono", placeholder: "field name", "aria-label": "Field", value: e.field || "" });
    const rule = select(["never", "standin", "real"], e.rule || "never");
    const conn = select([["", "every connection"]].concat(names.map((n) => [n, n])), e.connection || "");
    const rm = el("button", { type: "button" }, "Remove");
    const row = el("div", { class: "row exc" }, f, rule, conn, rm);
    const r = { f, rule, conn };
    rm.addEventListener("click", () => { row.remove(); rowsList.splice(rowsList.indexOf(r), 1); });
    rowsList.push(r);
    excBox.append(row);
  };
  for (const e of m.exceptions || []) addExc(e);

  const errors = el("div");
  const saved = el("span", { class: "hint" });
  const save = el("button", { type: "button" }, "Save");
  save.addEventListener("click", async () => {
    save.disabled = true;
    saved.textContent = "";
    const body = {
      level: level.value,
      plain: plain.value.split(",").map((s) => s.trim()).filter(Boolean),
      exceptions: rowsList.filter((r) => r.f.value.trim() !== "")
        .map((r) => ({ field: r.f.value.trim(), rule: r.rule.value, connection: r.conn.value })),
    };
    try {
      await api("PUT", "/api/masking", body);
      errors.replaceChildren();
      saved.textContent = "Saved.";
    } catch (e) {
      errors.replaceChildren(errorBox(e.message));
    }
    save.disabled = false;
  });

  root.append(el("div", { class: "panel" },
    field("Level", level, "layout shows structure only, masked shows stand-ins, real shows values."),
    field("Plain fields", plain, "Comma-separated field names that are never masked."),
    el("span", { class: "label" }, "Exceptions"), excBox,
    el("div", { class: "actions" }, el("button", { type: "button", on: { click: () => addExc({}) } }, "Add exception")),
    errors, el("div", { class: "actions" }, save, saved)));
  return root;
}

// ---- AI tools ----

function copyBlock(title, hint, text) {
  const pre = el("pre", { class: "mono" }, text);
  const btn = el("button", { type: "button" }, "Copy");
  btn.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(text);
      btn.textContent = "Copied";
      setTimeout(() => { btn.textContent = "Copy"; }, 1500);
    } catch (e) {
      const range = document.createRange();
      range.selectNodeContents(pre);
      const sel = window.getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
    }
  });
  return el("div", { class: "panel" }, el("h3", {}, title), hint ? el("div", { class: "hint" }, hint) : null, pre, el("div", { class: "actions" }, btn));
}

async function renderAITools() {
  const c = await api("GET", "/api/mcp");
  const blocks = [];
  for (const t of c.tools || []) {
    const hint = t.file ? t.how + " File: " + t.file : t.how;
    blocks.push(copyBlock(t.name, hint, t.snippet));
    if (t.command) blocks.push(copyBlock(t.name + ": command", "Or run this once in a terminal.", t.command));
  }
  blocks.push(copyBlock("Agent instructions", "Add this to AGENTS.md or your tool's rules file, or run incentru instructions --write.", c.instructions));
  return el("div", {}, el("h2", {}, "AI tools"),
    el("p", { class: "hint" }, "Any AI tool that speaks MCP can use this node. incentru setup <tool> --write adds it for you."),
    ...blocks);
}

// ---- Organisation ----

async function renderOrganisation() {
  const o = overview = await api("GET", "/api/overview");
  const root = el("div", {}, el("h2", {}, "Organisation"));
  if (o.enrolled) {
    root.append(el("div", { class: "panel" }, el("p", {}, "This node is in an organisation."),
      facts([["Organisation id", o.org_id], ["Control plane", o.control_plane]])));
    if (o.import_blocked) root.append(el("div", { class: "note" }, o.import_blocked));
    else if (o.imports_undecided > 0) root.append(await importPrompt(o));
    root.append(recoverPanel());
    return root;
  }
  const key = el("textarea", { class: "mono", autocomplete: "off", spellcheck: false, autocapitalize: "off", placeholder: "Paste the setup key" });
  const name = el("input", { type: "text", placeholder: "my-node", autocomplete: "off" });
  const join = el("button", { type: "button" }, "Join");
  const out = el("div");
  join.addEventListener("click", async () => {
    const setupKey = key.value.trim();
    join.disabled = true;
    join.textContent = "Joining…";
    out.replaceChildren();
    try {
      const r = await api("POST", "/api/join", { setup_key: setupKey, name: name.value.trim() });
      const pairs = [["Agent id", r.agent_id], ["Organisation id", r.org_id], ["Control plane", r.control_plane]];
      if (r.admins_code) pairs.push(["Administrators' code", r.admins_code]);
      out.replaceChildren(el("div", { class: "panel" }, facts(pairs),
        r.admins_code ? el("div", { class: "hint" }, "Administrators' code: check it matches the one your administrator gave you") : null,
        r.next ? el("p", {}, r.next) : null));
      const after = overview = await api("GET", "/api/overview");
      if (after.import_blocked) out.append(el("div", { class: "note" }, after.import_blocked));
      else if (after.imports_undecided > 0) out.append(await importPrompt(after));
    } catch (e) {
      out.replaceChildren(errorBox(e.message));
    }
    key.value = "";
    join.disabled = false;
    join.textContent = "Join";
  });
  root.append(el("div", { class: "panel" },
    field("Setup key", key, "Given to you by an administrator of the organisation."),
    field("Node name (optional)", name),
    el("div", { class: "actions" }, join)), out);
  return root;
}

// recoverPanel restores the org key from the organisation's recovery kit. The kit goes to the
// node once and is never kept: not in storage, and the field is cleared after each try.
function recoverPanel() {
  const kit = el("input", {
    type: "text", class: "mono", name: "recovery-kit", autocomplete: "off", spellcheck: false,
    autocapitalize: "off", autocorrect: "off", "data-lpignore": "true", "data-1p-ignore": "true",
    placeholder: "Type the recovery kit",
  });
  const restore = el("button", { type: "button" }, "Restore");
  const out = el("div");
  restore.addEventListener("click", async () => {
    const text = kit.value.trim();
    kit.value = "";
    out.replaceChildren();
    if (!text) {
      out.replaceChildren(errorBox("type the recovery kit"));
      return;
    }
    if (!/^[\x20-\x7e]+$/.test(text)) {
      out.replaceChildren(errorBox("a recovery kit is one line of letters, digits and dashes"));
      return;
    }
    restore.disabled = true;
    restore.textContent = "Restoring…";
    try {
      const r = await api("POST", "/api/recover", { kit: btoa(text) });
      out.replaceChildren(el("div", { class: "panel" },
        el("p", {}, "Restored the org key: this node holds it and the control plane has its copy."),
        facts([["Key id", r.key_id]])));
    } catch (e) {
      out.replaceChildren(errorBox(e.message));
    }
    restore.disabled = false;
    restore.textContent = "Restore";
  });
  return el("div", {}, el("h3", {}, "Restore from recovery kit"),
    el("div", { class: "panel" },
      el("p", {}, "When no node holds the org key any more, the control plane sends this node a recovery copy. Type the organisation's recovery kit to open it. The kit is sent to the node once and never stored."),
      field("Recovery kit", kit, "The node must be running (incentru up)."),
      el("div", { class: "actions" }, restore)), out);
}

// importPrompt asks which local connections to bring into the organisation. Each starts
// selected when the setup key says so; the rest are kept local only.
async function importPrompt(o) {
  const list = await api("GET", "/api/connections");
  const open = (list || []).filter((c) => ["undecided", "declined", "refused"].includes(c.import));
  const panel = el("div", { class: "panel" }, el("h3", {}, "Bring connections into the organisation"),
    el("p", { class: "hint" }, "Secrets are sealed to the organisation's key on this node and never leave it in clear. " +
      "After that, the organisation's permissions decide who manages them."));
  const rows = [];
  const tb = el("tbody");
  for (const c of open) {
    const pick = el("input", { type: "checkbox", checked: c.import === "undecided" ? !!o.import_default : false });
    const personal = el("input", { type: "checkbox", checked: true });
    rows.push({ c, pick, personal });
    tb.append(el("tr", {}, el("td", { class: "mono" }, c.name), el("td", {}, c.connector),
      el("td", {}, el("label", {}, pick, " Import")),
      el("td", {}, el("label", {}, personal, " Uses my own credentials"),
        el("div", { class: "hint" }, "Administrators can replace them with a service account.")),
      el("td", {}, c.import === "refused" ? "Refused: " + c.import_problem : "")));
  }
  panel.append(el("table", {}, tb));
  const out = el("div");
  const go = el("button", { type: "button" }, "Import selected");
  const later = el("button", { type: "button" }, "Decide later");
  go.addEventListener("click", async () => {
    go.disabled = true;
    try {
      await chooseImports(rows.map(({ c, pick, personal }) => ({ name: c.name, import: pick.checked, personal: personal.checked })));
      panel.replaceWith(el("div", { class: "note" },
        "Chosen. The node sends them when `incentru up` runs and holds the organisation's key; the Connections page shows how each stands."));
    } catch (e) {
      out.replaceChildren(errorBox(e.message));
      go.disabled = false;
    }
  });
  later.addEventListener("click", () => panel.remove());
  panel.append(el("div", { class: "actions" }, go, later), out);
  return panel;
}

// ---- start ----

async function start() {
  const m = /(?:^#|&)t=([^&]*)/.exec(location.hash);
  const token = m ? decodeURIComponent(m[1]) : null;
  if (token !== null) {
    history.replaceState(null, "", location.pathname);
    try {
      const res = await fetch("/api/session", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token }),
      });
      let data = null;
      try { data = await res.json(); } catch (e) { /* not JSON */ }
      if (!res.ok || !data || !data.session) {
        showGate((data && data.error) || "the link could not be used (" + res.status + ")");
        return;
      }
      setSession(data.session);
    } catch (e) {
      showGate("could not reach the client: " + e.message);
      return;
    }
  }
  if (!getSession()) { showGate(); return; }
  gate.hidden = true;
  buildNav();
  show("node");
}

start();
