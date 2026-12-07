/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Timeline: an AI session as plain-language entries with the real values, built from the calls
// the AI tool made and the answers it got. Each value carries the placeholder the AI tool saw in
// its place. The request and the answer themselves appear only under Details.
(function () {
  "use strict";

  // INVISIBLE matches the characters that change how text reads without showing.
  const INVISIBLE = /[\p{Cf}\u{FE00}-\u{FE0F}\u{E0100}-\u{E01EF}]/gu;
  function showInvisible(text) {
    return text.replace(INVISIBLE, (c) => "⟨U+" + c.codePointAt(0).toString(16).toUpperCase().padStart(4, "0") + "⟩");
  }
  const { el, plural, humanize, copyButton } = window.App;

  const TOKEN = /\[(?:email|phone|name|group|id|value|text) \d+(?: part \d+)?\]/g;
  const MAX_ROWS = 25;
  const MAX_COLS = 8;

  // Friendly names for common directory attributes; anything else goes through humanize.
  const LABELS = {
    cn: "Name", displayname: "Name", sn: "Surname", givenname: "First name", mail: "Email",
    departmentnumber: "Department", department: "Department", title: "Title", telephonenumber: "Phone",
    mobile: "Mobile", manager: "Manager", uid: "User name", samaccountname: "User name",
    userprincipalname: "Sign-in name", member: "Members", memberof: "Groups", ou: "Unit",
    o: "Organisation", l: "City", description: "Description", employeeid: "Employee ID",
    employeetype: "Employee type", objectclass: "Kind", dn: "Entry",
  };
  const label = (k) => LABELS[String(k).toLowerCase()] || humanize(k);
  const lower = (k) => label(k).toLowerCase().replace(/\bid\b/, "ID");

  const STATUS = { 400: "Bad Request", 401: "Unauthorized", 403: "Forbidden", 404: "Not Found", 405: "Method Not Allowed",
    409: "Conflict", 410: "Gone", 422: "Unprocessable Content", 429: "Too Many Requests", 500: "Internal Server Error",
    502: "Bad Gateway", 503: "Service Unavailable", 504: "Gateway Timeout" };

  const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
  const isScalar = (v) => v === null || typeof v !== "object";
  const isHeld = (v) => isObj(v) && typeof v.text === "string" && typeof v.characters === "number";
  const looksDN = (s) => typeof s === "string" && /^[a-z][\w-]*=[^,]+,[a-z][\w-]*=/i.test(s);

  function clock(ts) {
    const d = new Date(ts);
    return isNaN(d) ? "" : d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  }

  const ISO = /^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d(\.\d+)?)?(Z|[+-]\d\d:?\d\d)?$/;
  function when(v) {
    const d = new Date(v);
    return isNaN(d) ? v : el("span", { title: v }, d.toLocaleString(undefined, { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" }));
  }

  function parse(text) {
    const t = String(text || "").trim();
    if (!t || (t[0] !== "{" && t[0] !== "[")) return undefined;
    try { return JSON.parse(t); } catch (e) { return undefined; }
  }

  function pretty(text) {
    const v = parse(text);
    return v === undefined ? String(text || "") : JSON.stringify(v, null, 2);
  }

  function tokens(text) {
    return Array.from(new Set(String(text || "").match(TOKEN) || []));
  }

  // A Session holds what every entry of one AI session shares: the real values, the names of the
  // directory entries it read, and the records it read, for the values before a change.
  class Session {
    constructor(lines) {
      this.values = {};
      this.names = {};
      this.reads = [];
      for (const l of lines || []) Object.assign(this.values, l.values || {});
      for (const l of lines || []) this.index(l);
    }

    real(tok) {
      return Object.prototype.hasOwnProperty.call(this.values, tok) ? this.values[tok] : undefined;
    }

    // fill is text with the real values in place of the placeholders. Invisible characters in a
    // value (zero-width, direction controls, tag characters) are written out as ⟨U+XXXX⟩.
    fill(text) {
      return String(text === undefined || text === null ? "" : text).replace(TOKEN, (tok) => {
        const v = this.real(tok);
        return v === undefined ? tok : showInvisible(String(v));
      });
    }

    // name is how a directory entry reads: its name when the session read one, else its first part.
    name(dn) {
      const d = String(dn);
      if (this.names[d.toLowerCase()]) return this.names[d.toLowerCase()];
      const m = /^[^=]+=([^,]+)/.exec(d);
      return m ? m[1] : d;
    }

    plainName(masked) {
      const v = this.fill(masked);
      return looksDN(v) ? this.name(v) : v;
    }

    index(l) {
      if (l.kind !== "call" || !l.ok) return;
      const out = parse(l.output_ai);
      if (!isObj(out)) return;
      const rec = (key, r) => this.reads.push({ n: l.n, time: l.time, conn: l.connection, key: String(key), rec: r });
      if (Array.isArray(out.rows)) {
        for (const r of out.rows) {
          if (!isObj(r) || !r.dn) continue;
          const dn = this.fill(r.dn);
          const cn = r.cn || r.displayName;
          if (typeof cn === "string") this.names[dn.toLowerCase()] = this.fill(cn);
          rec(dn.toLowerCase(), r);
        }
      }
      const body = out.json;
      const keep = (r) => { if (isObj(r) && r.id !== undefined) rec(this.fill(r.id), r); };
      if (Array.isArray(body)) body.forEach(keep);
      else if (isObj(body)) {
        keep(body);
        for (const v of Object.values(body)) if (Array.isArray(v)) v.forEach(keep);
      }
    }

    // before is the last value of field read for key on conn before call n.
    before(conn, key, field, n) {
      const f = String(field).toLowerCase();
      for (let i = this.reads.length - 1; i >= 0; i--) {
        const r = this.reads[i];
        if (r.n >= n || r.conn !== conn || r.key !== String(key)) continue;
        const k = Object.keys(r.rec).find((x) => x.toLowerCase() === f);
        if (k !== undefined) return { value: r.rec[k], time: r.time };
      }
      return null;
    }
  }

  // ---- values

  // rich is text with each placeholder replaced by its real value, followed by the placeholder.
  function rich(s, text) {
    const str = String(text);
    const out = [];
    let at = 0;
    for (const m of str.matchAll(TOKEN)) {
      if (m.index > at) out.push(str.slice(at, m.index));
      const v = s.real(m[0]);
      if (v === undefined) {
        out.push(m[0]);
      } else {
        const real = String(v);
        const shown = looksDN(real) ? s.name(real) : real;
        out.push(el("span", { class: "rv", title: shown !== real ? real : null }, shown), el("span", { class: "ph" }, m[0]));
      }
      at = m.index + m[0].length;
    }
    if (at < str.length) out.push(str.slice(at));
    return out;
  }

  function held(s, v) {
    return el("span", { class: "held", title: "Held back from the AI tool: it saw " + v.text + " and that the text has " + plural(v.characters, "character") + "." },
      rich(s, v.text));
  }

  // val is a value inline: text, a number, a held-back text, or a short list.
  function val(s, v) {
    if (v === null || v === undefined || v === "") return el("span", { class: "faint" }, "—");
    if (typeof v === "string") return ISO.test(v) ? when(v) : rich(s, v);
    if (typeof v === "boolean") return v ? "yes" : "no";
    if (typeof v === "number") return String(v);
    if (isHeld(v)) return held(s, v);
    if (Array.isArray(v)) {
      if (!v.length) return el("span", { class: "faint" }, "none");
      if (v.every(isScalar) || v.every((x) => isScalar(x) || isHeld(x))) {
        const out = [];
        v.forEach((x, i) => { if (i) out.push(", "); out.push(val(s, x)); });
        return out;
      }
      return plural(v.length, "item");
    }
    const keys = Object.keys(v);
    const out = [];
    keys.slice(0, 4).forEach((k, i) => {
      if (i) out.push("; ");
      out.push(label(k) + ": ", isObj(v[k]) && !isHeld(v[k]) ? plural(Object.keys(v[k]).length, "field") : val(s, v[k]));
    });
    if (keys.length > 4) out.push("; …");
    return out;
  }

  // block is a value as a block: a table, a list or a list of fields, never JSON.
  function block(s, v, depth) {
    const d = depth || 0;
    if (Array.isArray(v)) {
      if (!v.length) return el("p", { class: "faint t13" }, "Nothing.");
      if (v.every((x) => isObj(x) && !isHeld(x))) return table(s, v);
      return el("ul", { class: "tl-ul" }, v.map((x) => el("li", {}, isObj(x) && !isHeld(x) && d < 2 ? block(s, x, d + 1) : val(s, x))));
    }
    if (isObj(v) && !isHeld(v)) {
      const keys = Object.keys(v);
      if (!keys.length) return el("p", { class: "faint t13" }, "Nothing.");
      return el("dl", { class: "kv" }, keys.map((k) => {
        const x = v[k];
        const nested = (isObj(x) && !isHeld(x)) || (Array.isArray(x) && x.some((y) => isObj(y) && !isHeld(y)));
        return el("div", { class: "kv-row" + (nested ? " kv-nest" : "") }, el("dt", {}, label(k)),
          el("dd", {}, nested && d < 2 ? block(s, x, d + 1) : val(s, x)));
      }));
    }
    return el("p", { class: "tl-text" }, val(s, v));
  }

  function columns(rows) {
    const keys = [];
    for (const r of rows) for (const k of Object.keys(r)) if (!keys.includes(k)) keys.push(k);
    const rank = (k) => (/^id$/i.test(k) ? 0 : /^(cn|name|displayname|title|subject|summary)$/i.test(k) ? 1 : 2);
    const shown = (keys.length > 1 ? keys.filter((k) => k !== "dn") : keys).map((k, i) => [k, i])
      .sort((a, b) => rank(a[0]) - rank(b[0]) || a[1] - b[1]).map((x) => x[0]);
    return { cols: shown.slice(0, MAX_COLS), more: shown.length - Math.min(shown.length, MAX_COLS) };
  }

  function table(s, rows) {
    const { cols, more } = columns(rows);
    const wrap = el("div", { class: "stack s6" });
    const draw = (all) => {
      const list = all ? rows : rows.slice(0, MAX_ROWS);
      const t = el("table", { class: "tbl" },
        el("thead", {}, el("tr", {}, cols.map((c) => el("th", { scope: "col" }, label(c))))),
        el("tbody", {}, list.map((r) => el("tr", {}, cols.map((c) => el("td", {}, val(s, r[c])))))));
      const foot = [];
      if (more > 0) foot.push(el("span", { class: "faint t125" }, "+ " + plural(more, "more field") + ", under Details"));
      if (!all && rows.length > MAX_ROWS) {
        const b = el("button", { type: "button", class: "btn sm" }, "Show all " + rows.length);
        b.addEventListener("click", () => draw(true));
        foot.push(b);
      }
      wrap.replaceChildren(el("div", { class: "tbl-wrap" }, t));
      if (foot.length) wrap.append(el("div", { class: "hrow" }, foot));
    };
    draw(false);
    return wrap;
  }

  // ---- LDAP filters in words

  function parseFilter(f) {
    let i = 0;
    const node = () => {
      if (f[i] !== "(") throw new Error("filter");
      i++;
      const c = f[i];
      if (c === "&" || c === "|" || c === "!") {
        i++;
        const kids = [];
        while (f[i] === "(") kids.push(node());
        if (f[i] !== ")") throw new Error("filter");
        i++;
        return { op: c, kids };
      }
      const end = f.indexOf(")", i);
      if (end < 0) throw new Error("filter");
      const item = f.slice(i, end);
      i = end + 1;
      const m = /^([\w.-]+)(~=|>=|<=|=)(.*)$/.exec(item);
      if (!m) throw new Error("filter");
      return { attr: m[1], cmp: m[2], value: m[3] };
    };
    const n = node();
    if (i !== f.length) throw new Error("filter");
    return n;
  }

  function describe(s, n) {
    if (n.op === "&") {
      const parts = n.kids.filter((k) => k.attr === undefined || k.attr.toLowerCase() !== "objectclass").map((k) => describe(s, k));
      return parts.join(" and ");
    }
    if (n.op === "|") return "(" + n.kids.map((k) => describe(s, k)).join(" or ") + ")";
    if (n.op === "!") {
      const k = n.kids[0];
      if (k && k.cmp === "=" && k.value === "*") return "no " + lower(k.attr);
      return "not " + describe(s, k);
    }
    const what = lower(n.attr);
    const v = s.fill(n.value);
    if (n.cmp === ">=") return what + " at least “" + v + "”";
    if (n.cmp === "<=") return what + " at most “" + v + "”";
    if (n.cmp === "~=") return what + " like “" + v + "”";
    if (v === "*") return "a " + what;
    const start = v.startsWith("*"), end = v.endsWith("*");
    const core = v.replace(/^\*|\*$/g, "");
    if (start && end) return what + " containing “" + core + "”";
    if (end) return what + " starting with “" + core + "”";
    if (start) return what + " ending with “" + core + "”";
    return what + " “" + v + "”";
  }

  function filterNoun(filter) {
    const f = String(filter || "");
    if (/objectclass=(inetorgperson|person|user|organizationalperson)\)/i.test(f)) return ["person", "people"];
    if (/objectclass=(group|groupofnames|groupofuniquenames|posixgroup)\)/i.test(f)) return ["group", "groups"];
    return ["entry", "entries"];
  }

  function lookedFor(s, filter) {
    if (!filter) return null;
    try {
      const tree = parseFilter(String(filter));
      if (tree.attr && tree.attr.toLowerCase() === "objectclass") return null;
      const d = describe(s, tree);
      return d ? el("p", { class: "faint t125" }, "Looked for: " + d.replace(/^\((.*)\)$/, "$1")) : null;
    } catch (e) { return null; }
  }

  // ---- what a call did

  function singular(word) {
    const w = String(word);
    if (/people$/i.test(w)) return w.replace(/people$/i, "person");
    if (/ies$/i.test(w)) return w.replace(/ies$/i, "y");
    if (/(ss|sh|ch|x)es$/i.test(w)) return w.replace(/es$/i, "");
    if (/s$/i.test(w) && !/ss$/i.test(w)) return w.slice(0, -1);
    return w;
  }

  // resource reads an HTTP path: the kind of record, and the record's id when the path ends in one.
  function resource(s, path) {
    const segs = s.fill(String(path || "").split("?")[0]).split("/").filter(Boolean);
    if (!segs.length) return { noun: "record", nouns: "records" };
    const last = segs[segs.length - 1];
    const raw = String(path).split("?")[0].split("/").filter(Boolean).pop() || "";
    const isId = /^\d[\w.-]*$|^[0-9a-f-]{8,}$/i.test(last) || /^\[(?:id|value|name|email) \d+\]$/.test(raw);
    if (isId && segs.length > 1) {
      const base = segs[segs.length - 2].replace(/[_-]+/g, " ");
      return { noun: singular(base), nouns: base, id: last };
    }
    const base = last.replace(/[_-]+/g, " ");
    return { noun: singular(base), nouns: base };
  }

  function queryWords(s, q) {
    if (!isObj(q)) return "";
    const parts = Object.keys(q).map((k) => lower(k) + " is " + s.fill(Array.isArray(q[k]) ? q[k].join(" or ") : q[k]));
    return parts.length ? " where " + parts.join(" and ") : "";
  }

  // mainList finds the list a JSON answer is about, and what its items are called.
  function mainList(json, fallback) {
    if (Array.isArray(json)) return { list: json, nouns: fallback };
    if (!isObj(json)) return null;
    const keys = Object.keys(json).filter((k) => Array.isArray(json[k]));
    if (keys.length === 1) return { list: json[keys[0]], nouns: keys[0].replace(/[_-]+/g, " "), rest: json, key: keys[0] };
    return null;
  }

  function directoryRead(s, l, input, out) {
    const rows = Array.isArray(out.rows) ? out.rows : (out.entries || []).map((e) => Object.assign({ dn: e.dn }, flatAttrs(e.attributes)));
    const [one, many] = filterNoun(input && input.filter);
    const n = typeof out.count === "number" ? out.count : rows.length;
    const head = n === 0 ? "Found no " + many + " in " + l.connection
      : "Found " + n + " " + (n === 1 ? one : many) + " in " + l.connection;
    const body = [rows.length ? table(s, rows) : null, lookedFor(s, input && input.filter)];
    return { head, body };
  }

  function flatAttrs(a) {
    const o = {};
    for (const [k, v] of Object.entries(a || {})) o[k] = Array.isArray(v) && v.length === 1 ? v[0] : v;
    return o;
  }

  function httpRead(s, l, input, out) {
    const res = resource(s, input.path);
    const json = out.json;
    if (json !== undefined) {
      const ml = mainList(json, res.nouns);
      if (ml) {
        const n = ml.list.length;
        const nouns = ml.nouns || res.nouns;
        const word = n === 1 ? singular(nouns) : nouns;
        const head = "Read " + n + " " + word + queryWords(s, input.query);
        const rest = Object.assign({}, ml.rest || {});
        delete rest[ml.key];
        return { head, body: [block(s, ml.list), Object.keys(rest).length ? block(s, rest) : null] };
      }
      if (isObj(json)) {
        const id = json.id !== undefined ? s.fill(json.id) : res.id;
        return { head: "Read " + res.noun + (id !== undefined ? " " + id : ""), body: [block(s, json)] };
      }
      return { head: "Read " + res.nouns, body: [block(s, json)] };
    }
    if (out.body !== undefined && out.body !== "") {
      return { head: "Read " + (res.id ? res.noun + " " + res.id : res.nouns), body: [el("p", { class: "tl-text" }, val(s, out.body))] };
    }
    return { head: "Read " + res.nouns, body: [el("p", { class: "faint t13" }, "The answer had no content.")] };
  }

  // A change: what it targets, and one row per field with the value before and after.
  function ldapChange(s, l, input, out) {
    const dn = input.dn || input.group_dn;
    const target = dn ? s.plainName(dn) : l.connection;
    const action = l.action || "";
    const rows = [];
    if (input.changes && isObj(input.changes)) {
      for (const [attr, spec] of Object.entries(input.changes)) {
        const op = isObj(spec) ? spec.op : "replace";
        const values = isObj(spec) ? spec.values : spec;
        let before = null;
        const kept = isObj(out) && isObj(out.before) ? Object.keys(out.before).find((k) => k.toLowerCase() === String(attr).toLowerCase()) : undefined;
        if (kept !== undefined) before = { value: out.before[kept] };
        else if (dn) before = s.before(l.connection, s.fill(dn).toLowerCase(), attr, l.n);
        rows.push({ field: label(attr), op: { replace: "set to", add: "add", delete: (values || []).length ? "remove" : "remove all" }[op] || op, before, after: values });
      }
      const verb = rows.length === 1 ? target + "’s " + rows[0].field.toLowerCase() : plural(rows.length, "field") + " of " + target;
      return { verb: "change", what: verb, rows };
    }
    if (action === "add") {
      const attrs = Object.assign({}, input.attributes || {});
      for (const [k, v] of Object.entries(attrs)) rows.push({ field: label(k), before: null, after: v });
      return { verb: "add", what: target, rows };
    }
    if (action === "delete") return { verb: "delete", what: target, rows };
    const other = Object.assign({}, input);
    delete other.dn;
    for (const [k, v] of Object.entries(other)) rows.push({ field: label(k), before: null, after: v });
    return { verb: "do", what: humanize(action).toLowerCase() + " for " + target, rows };
  }

  function httpChange(s, l, input) {
    const method = String(input.method || "POST").toUpperCase();
    const res = resource(s, input.path);
    const target = res.noun + (res.id !== undefined ? " " + res.id : "");
    const rows = [];
    const body = input.json !== undefined ? input.json : input.body;
    if (isObj(body)) {
      for (const [k, v] of Object.entries(body)) {
        const before = res.id !== undefined ? s.before(l.connection, res.id, k, l.n) : null;
        rows.push({ field: label(k), before, after: v });
      }
    } else if (body !== undefined && body !== "") {
      rows.push({ field: "Content", before: null, after: body });
    }
    const verb = { PATCH: "change", PUT: "replace", POST: "create", DELETE: "delete" }[method] || "send";
    let what = target;
    if (method === "PATCH" && rows.length === 1) what = target + "’s " + rows[0].field.toLowerCase();
    else if (method === "PATCH" && rows.length > 1) what = plural(rows.length, "field") + " of " + target;
    else if (method === "POST") what = "a " + res.noun;
    return { verb, what, rows };
  }

  const VERBS = {
    change: ["Changed", "Change", "change"], replace: ["Replaced", "Replace", "replace"], create: ["Created", "Create", "create"],
    add: ["Added", "Add", "add"], delete: ["Deleted", "Delete", "delete"], send: ["Sent", "Send", "send"], do: ["Did", "Do", "do"],
  };

  function changeHead(c, l) {
    const v = VERBS[c.verb] || VERBS.do;
    if (l.dry_run) return "Checked: " + v[1].toLowerCase() + " " + c.what;
    if (l.approval === "requested") return "Asked to " + v[2] + " " + c.what;
    if (l.refused) return "Refused: " + v[1].toLowerCase() + " " + c.what;
    if (!l.ok) return "Could not " + v[2] + " " + c.what;
    return v[0] + " " + c.what;
  }

  function changeTable(s, l, rows) {
    if (!rows.length) return null;
    const hasBefore = rows.some((r) => r.before !== null && r.before !== undefined);
    return el("div", { class: "tbl-wrap" }, el("table", { class: "tbl chg" },
      el("thead", {}, el("tr", {}, el("th", { scope: "col" }, "Field"), hasBefore ? el("th", { scope: "col" }, "Before") : null, el("th", { scope: "col" }, "After"))),
      el("tbody", {}, rows.map((r) => {
        let before = null;
        if (hasBefore) {
          before = el("td", { class: "was" }, r.before ? val(s, r.before.value) : el("span", { class: "faint" }, "—"),
            r.before && r.before.time ? el("span", { class: "faint t12 asof" }, "as read at " + clock(r.before.time)) : null);
        }
        const after = el("td", { class: "now" }, r.op && r.op !== "set to" ? el("span", { class: "mute" }, r.op + " ") : null, val(s, r.after));
        return el("tr", {}, el("th", { scope: "row" }, r.field), before, after);
      }))));
  }

  function changeStatus(l, problems) {
    const at = l.decided_at ? " at " + clock(l.decided_at) : "";
    let text, cls = "";
    if (l.dry_run) {
      text = problems && problems.length ? "Checked, not run. The check found:" : "Checked, not run.";
    } else if (l.approval === "requested") {
      switch (l.decision) {
        case "approved": text = "You approved this" + at + ". The AI tool can now run it once."; cls = "ok-text"; break;
        case "used": text = "You approved this" + at + ", and the AI tool ran it."; cls = "ok-text"; break;
        case "rejected": text = "You rejected this" + at + ". Nothing was changed."; cls = "bad-text"; break;
        case "expired": text = "The request expired. Nothing was changed."; break;
        default: text = "Waiting for your approval.";
      }
    } else if (l.refused) {
      text = "Refused. Nothing was changed."; cls = "bad-text";
    } else if (!l.ok) {
      return null;
    } else {
      text = l.approval === "approved" ? "Done, after your approval." : "Done."; cls = "ok-text";
    }
    const parts = [el("span", { class: cls }, text)];
    return el("div", { class: "stack s4" }, el("p", { class: "t13 tl-status" }, parts),
      problems && problems.length ? el("ul", { class: "tl-ul t13" }, problems.map((p) => el("li", {}, p))) : null);
  }

  // change renders a change: from a call's input, or a dry run's would_invoke.
  function change(s, l, input, out) {
    const isHTTP = isObj(input) && (input.method !== undefined || input.path !== undefined);
    const isLDAP = isObj(input) && (input.dn !== undefined || input.group_dn !== undefined);
    let c;
    if (isHTTP) c = httpChange(s, l, input);
    else if (isLDAP) c = ldapChange(s, l, input, out);
    if (!c) {
      const what = humanize(l.action || l.tool || "change").toLowerCase() + (l.connection ? " on " + l.connection : "");
      c = { verb: "do", what, rows: isObj(input) ? Object.entries(input).map(([k, v]) => ({ field: label(k), before: null, after: v })) : [] };
    }
    return c;
  }

  // ---- errors

  function errorBody(s, l, out) {
    const who = l.connection || "The system";
    let line = null, msg = null;
    if (isObj(out) && typeof out.status === "number" && out.status >= 400) {
      line = who + " answered " + out.status + (STATUS[out.status] ? " " + STATUS[out.status] : "");
      const j = isObj(out.json) ? out.json : {};
      const m = j.message || j.error || j.title || j.detail || (typeof out.body === "string" ? out.body : null);
      if (m) msg = isObj(m) || Array.isArray(m) ? block(s, m) : val(s, m);
    }
    const parts = [];
    if (line) parts.push(el("p", { class: "w500" }, line));
    if (msg) parts.push(el("div", { class: "t13" }, msg));
    if (!line && l.output_ai && out === undefined) parts.push(el("p", { class: "tl-text" }, rich(s, l.output_ai)));
    else if (!line && isObj(out)) parts.push(block(s, out));
    if (l.detail_ai) {
      parts.push(el("p", { class: "faint t125" }, "The system’s own message, which the AI tool did not get:"),
        el("p", { class: "tl-text" }, rich(s, l.detail_ai)));
    }
    return el("div", { class: "tl-err stack s6" }, parts);
  }

  // ---- entries

  function headFor(l) {
    switch (l.tool) {
      case "connections": return "Looked up the connections";
      case "test_connection": return "Tested " + (l.connection || "a connection");
      case "discover": return "Looked at what " + (l.connection || "a connection") + " holds";
      case "search": return "Searched " + (l.connection || "a connection");
      case "run_workflow": return "Ran a workflow";
    }
    return humanize(l.action || l.tool || "call") + (l.connection ? " on " + l.connection : "");
  }

  function connectionsBody(s, out) {
    const list = isObj(out) && Array.isArray(out.connections) ? out.connections : null;
    if (!list) return null;
    return el("ul", { class: "tl-ul t13" }, list.map((c) => {
      const acts = Array.isArray(c.actions) ? c.actions : [];
      const reads = acts.filter((a) => a.read_only).map((a) => a.key);
      const changes = acts.filter((a) => !a.read_only).map((a) => a.key);
      return el("li", {}, el("span", { class: "w500" }, c.name), c.connector ? el("span", { class: "mute" }, " (" + c.connector + ")") : null,
        reads.length ? el("span", { class: "mute" }, " · reads: " + reads.join(", ")) : null,
        changes.length ? el("span", { class: "mute" }, " · changes: " + changes.join(", ")) : null);
    }));
  }

  function summaryPair(s, p) {
    const sum = p.summary || {};
    return el("div", { class: "cols" },
      el("div", { class: "stack s4 flex1" }, el("span", { class: "gl" }, "Original text"), el("p", { class: "tl-text" }, p.original)),
      el("div", { class: "stack s4 flex1" }, el("span", { class: "gl" }, "Summary the AI got"),
        sum.intent ? el("p", { class: "tl-text" }, rich(s, sum.intent)) : null,
        (sum.facts || []).length ? el("ul", { class: "tl-ul" }, sum.facts.map((f) => el("li", {}, rich(s, f)))) : null,
        (sum.concerns || []).length ? el("p", { class: "faint t125" }, "About: " + sum.concerns.join(", ")) : null));
  }

  // what the AI tool saw instead of the values, in a few words
  function sawLine(l) {
    const toks = tokens([l.input_ai, l.output_ai, l.detail_ai].join("\n"));
    const texts = toks.filter((t) => t.startsWith("[text ")).length;
    const vals = toks.length - texts;
    const parts = [];
    if (vals) parts.push("The AI saw " + plural(vals, "value") + " as placeholders");
    if (texts) parts.push(plural(texts, "free text") + " held back");
    return parts.length ? el("span", { class: "faint t125 grow" }, parts.join(" · ")) : el("span", { class: "grow" });
  }

  function pre(label, text) {
    const p = el("pre", { class: "term" }, text);
    return el("div", { class: "stack s4" }, el("div", { class: "hrow" }, el("span", { class: "gl" }, label), copyButton(text, { cls: "sm", node: p })), p);
  }

  function details(l) {
    const d = el("details", { class: "tl-det" }, el("summary", {}, "Details"));
    let filled = false;
    d.addEventListener("toggle", () => {
      if (!d.open || filled) return;
      filled = true;
      const parts = [];
      if (l.input_ai) parts.push(pre("Request, as the AI tool sent it", pretty(l.input_ai)));
      if (l.output_ai) parts.push(pre("Answer, as the AI tool got it", pretty(l.output_ai)));
      if (l.input) parts.push(pre("Request, with the real values", l.input));
      if (l.output) parts.push(pre("Answer, with the real values", l.output));
      if (l.detail) parts.push(pre("The system’s own message (not sent to the AI tool)", l.detail));
      d.append(el("div", { class: "stack s10 tl-det-body" }, parts));
    });
    return d;
  }

  function callBody(s, l) {
    const input = parse(l.input_ai);
    const out = parse(l.output_ai);
    const conn = l.connection;
    // A change, checked, held, refused, failed or done.
    if (l.change && l.tool !== "test_connection") {
      const would = isObj(out) && isObj(out.would_invoke) ? out.would_invoke : null;
      const c = change(s, l, input, out);
      const body = [changeTable(s, l, c.rows)];
      if (!l.ok && !l.refused && l.approval !== "requested") body.push(errorBody(s, l, out));
      if (l.refused && l.output_ai) body.push(el("p", { class: "t13 mute" }, rich(s, l.output_ai)));
      body.push(changeStatus(l, would && out.problems));
      if (l.ok && !l.dry_run && isObj(out) && isObj(out.json) && typeof out.status === "number") {
        body.push(el("p", { class: "faint t125" }, conn + " answered " + out.status + (STATUS[out.status] ? " " + STATUS[out.status] : (out.status < 300 ? " OK" : ""))));
      }
      return { head: changeHead(c, l), body };
    }
    if (l.refused) return { head: "Refused: " + headFor(l).toLowerCase(), body: [el("p", { class: "t13" }, rich(s, l.output_ai || ""))] };
    const failed = !l.ok || (isObj(out) && typeof out.status === "number" && out.status >= 400);
    if (failed) {
      let what = headFor(l).charAt(0).toLowerCase() + headFor(l).slice(1);
      if (isObj(input) && input.path !== undefined) {
        const r = resource(s, input.path);
        what = "read " + (r.id !== undefined ? r.noun + " " + r.id : r.nouns);
      }
      return { head: "Could not " + what, body: [errorBody(s, l, out)] };
    }
    if (l.tool === "connections") return { head: headFor(l), body: [connectionsBody(s, out) || block(s, out)] };
    if (isObj(out) && (Array.isArray(out.rows) || (Array.isArray(out.entries) && out.entries.every((e) => isObj(e) && e.dn !== undefined)))) {
      return directoryRead(s, l, input, out);
    }
    if (isObj(out) && typeof out.status === "number" && (out.json !== undefined || out.body !== undefined)) {
      return httpRead(s, l, isObj(input) ? input : {}, out);
    }
    if (out === undefined) return { head: headFor(l), body: [l.output_ai ? el("p", { class: "tl-text" }, rich(s, l.output_ai)) : null] };
    const ml = mainList(out);
    if (ml && ml.list.length && ml.list.every(isObj)) {
      return { head: headFor(l) + ": " + plural(ml.list.length, singular(ml.nouns), ml.nouns), body: [block(s, out)] };
    }
    return { head: headFor(l), body: [block(s, out)] };
  }

  function said(s, l, marked) {
    return el("section", { class: "tl-say" + (marked ? " marked" : ""), id: "call-" + l.n },
      el("div", { class: "hrow" }, el("span", { class: "faint t125 grow" }, "The AI tool wrote"), el("span", { class: "faint t125" }, clock(l.time))),
      l.title ? el("h3", { class: "tl-h" }, l.title) : null,
      el("p", { class: "tl-text" }, rich(s, l.output_ai || "")),
      el("div", { class: "hrow" }, sawLine(l)));
  }

  function entry(s, l, marked) {
    if (l.kind === "shown") return said(s, l, marked);
    const { head, body } = callBody(s, l);
    const kind = l.change ? (l.dry_run ? "Checked change" : "Change") : "Read";
    return el("section", { class: "tl-card" + (marked ? " marked" : ""), id: "call-" + l.n },
      el("div", { class: "tl-top" },
        el("h3", { class: "tl-h" }, head),
        el("span", { class: "faint t125 tl-meta" }, kind,
          l.connection ? [" · ", window.App.connectionMark(l.connection, "xs"), " ", l.connection] : null,
          clock(l.time) ? " · " + clock(l.time) : null)),
      el("div", { class: "stack s10" }, body),
      (l.summaries || []).map((p) => summaryPair(s, p)),
      el("div", { class: "hrow tl-foot" }, sawLine(l)),
      details(l));
  }

  // ---- placeholders on or off, remembered on this browser

  const PH_KEY = "incentru.timeline.placeholders";
  function phOn() {
    try { return localStorage.getItem(PH_KEY) !== "off"; } catch (e) { return true; }
  }
  function phToggle(root) {
    const box = el("input", { type: "checkbox", checked: phOn() });
    const apply = () => root.classList.toggle("no-ph", !box.checked);
    box.addEventListener("change", () => {
      try { localStorage.setItem(PH_KEY, box.checked ? "on" : "off"); } catch (e) { /* not kept */ }
      apply();
    });
    apply();
    return el("label", { class: "hrow t13 tl-toggle" }, box, "Show what the AI saw");
  }

  // render returns the entries of a session's lines, oldest first.
  function render(lines, opts) {
    const o = opts || {};
    const s = new Session(lines);
    return lines.map((l) => entry(s, l, l.n === o.mark));
  }

  // changeCard renders one change (an approval) from its input as the AI tool sent it.
  function changeCard(c) {
    const l = { kind: "call", n: 0, ok: true, change: true, tool: c.tool, connection: c.connection, action: c.action,
      input_ai: c.input_ai, values: c.values || {} };
    const s = new Session([l]);
    const ch = change(s, l, parse(l.input_ai), undefined);
    const v = VERBS[ch.verb] || VERBS.do;
    return el("div", { class: "stack s10" },
      el("h3", { class: "tl-h" }, v[1] + " " + ch.what),
      changeTable(s, l, ch.rows) || el("p", { class: "faint t13" }, "No fields."),
      el("div", { class: "hrow" }, sawLine(l)));
  }

  window.Timeline = { render, entry, rich, clock, changeCard, phToggle, Session, callBody, sawLine, details, summaryPair, tokens };
})();
