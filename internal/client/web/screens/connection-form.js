/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// The settings form of a connection, built from what its connector declares: the simple fields
// first, the advanced ones folded away, help, an example and "Where do I find this?" under each
// field, a link to the system's own page for a value, values checked as they are typed, secrets
// that are only ever written, and signing in through the system's own page where it offers it.
// Adding and editing a connection use the same form.
(function () {
  "use strict";
  const { el, icon, humanize, parsePlain, showPlain, api, t, tx, N_ } = window.App;

  const NUMERIC = new Set(["integer", "number"]);
  const SCHEME = /^[a-z][a-z0-9+.-]*:\/\//i;
  const ADDRESS_HINT = N_("Enter the site’s address, such as www.example.org.");
  const SECURE = "https:";

  // fullAddress puts the secure web scheme in front of an address typed without one.
  function fullAddress(v) {
    const t = String(v || "").trim();
    return t && !SCHEME.test(t) ? SECURE + "//" + t : t;
  }

  // addressProblem says what is wrong with a web address, or "" when it is one.
  function addressProblem(v) {
    if (/\s/.test(v)) return t(ADDRESS_HINT);
    try {
      const u = new URL(v);
      if ((u.protocol === "http:" || u.protocol === "https:") && /^(\[[0-9a-f:.]+\]|[^%]+)$/i.test(u.hostname)) return "";
    } catch (e) { /* not an address */ }
    return t(ADDRESS_HINT);
  }

  // onThisComputer says whether the Client is open at a loopback address, the only place the
  // system's sign-in page can send the browser back to.
  function onThisComputer() {
    return ["127.0.0.1", "localhost", "[::1]"].includes(location.hostname);
  }
  const MULTILINE = new Set(["text", "json", "list"]);
  let forms = 0;

  // build returns {node, draft(), dirty(), validate(), onChange(fn)}.
  //   connector: an entry of GET /api/connectors, or null when the connector is not known here.
  //   mode: "new" or "edit".
  //   detail: in edit mode, the connection (config and fields with whether each secret is set).
  //   disabled: shows the values without letting them change.
  function build({ connector, mode, detail, disabled }) {
    const edit = mode === "edit";
    const prefix = "cf" + (++forms) + "-";
    const config = (detail && detail.config) || {};
    const isSet = new Map(((detail && detail.fields) || []).map((f) => [f.name, !!f.set]));
    const listeners = [];
    const links = [];
    const changed = () => { links.forEach((fn) => fn()); listeners.forEach((fn) => fn()); };
    // signIn is the sign-in the person finished in this form: {handle} once they have.
    const signInFields = new Set((connector && connector.sign_in && connector.sign_in_fields) || []);
    let signedIn = null;

    // The fields: the connector's, or the connection's own list when the connector is unknown,
    // and in edit mode any setting the connector does not declare, as an advanced text field.
    // Without the connector's types, a number, boolean, list or object is read as one and the rest as text.
    let fields = (connector && connector.fields) ||
      ((detail && detail.fields) || []).map((f) => ({ name: f.name, secret: f.secret, undeclared: true }));
    const declared = new Set(fields.map((f) => f.name));
    if (edit) {
      fields = fields.concat(Object.keys(config).filter((k) => !declared.has(k))
        .map((k) => ({ name: k, type: "", group: "advanced", undeclared: true })));
    }

    const rows = fields.map((f, i) => (f.secret ? secretRow(f, i) : plainRow(f, i)));
    rows.forEach(watch);
    links.forEach((fn) => fn());

    const simple = rows.filter((r) => r.f.group !== "advanced");
    const advanced = rows.filter((r) => r.f.group === "advanced");

    const node = el("div", { class: "stack s14" }, simple.map((r) => r.node));
    let adv = null;
    if (advanced.length) {
      adv = el("details", { class: "adv" },
        el("summary", {}, t("Advanced settings"), el("span", { class: "faint t125" }, " · " + advanced.length)),
        el("div", { class: "stack s14" }, advanced.map((r) => r.node)));
      if (edit && advanced.some((r) => r.hasValue())) adv.open = true;
      node.append(adv);
    }
    if (rows.length === 0) node.append(el("p", { class: "faint t13" }, t("This system needs no settings.")));
    if (signInFields.size && !disabled) {
      const first = rows.find((r) => signInFields.has(r.f.name));
      if (first) first.node.before(signInPanel());
    }

    // fieldShell lays out one field: its label with Required or optional, the input, the help,
    // the example and room for a problem.
    function fieldShell(f, id, control) {
      const err = el("span", { class: "ferr", id: id + "-err", hidden: true });
      const label = f.label || humanize(f.name);
      const parts = [
        el("span", { class: "flab" }, el("label", { for: id }, label),
          f.required ? el("span", { class: "req" }, t("Required")) : el("span", { class: "opt" }, t("optional"))),
        control,
      ];
      if (f.help) parts.push(el("span", { class: "fhelp" }, f.help));
      if (f.where) {
        parts.push(el("details", { class: "where" }, el("summary", {}, t("Where do I find this?")),
          el("p", { class: "t13" }, f.where)));
      }
      if (f.link && f.link.url) parts.push(fieldLink(f.link));
      if (f.placeholder && !f.secret && f.type !== "boolean") {
        parts.push(el("span", { class: "fex" }, ...tx("Example: {value}", { value: el("span", { class: "mono" }, String(f.placeholder)) })));
      }
      if (edit && f.default !== undefined && f.default !== null && f.default !== "" && f.type !== "boolean") {
        parts.push(el("span", { class: "fhelp" }, ...tx("Left empty, it is {value}.", { value: el("span", { class: "mono" }, showPlain(f.default)) })));
      }
      parts.push(err);
      return { node: el("div", { class: "fl" }, ...parts), err };
    }

    // fieldLink is a link to the system's page for a value. Its address may take other fields'
    // values, and it shows once they are filled in.
    function fieldLink(link) {
      const a = el("a", { class: "btn sm quiet fit", target: "_blank", rel: "noopener noreferrer", hidden: true },
        link.label, el("span", { "aria-hidden": "true" }, " ↗"));
      links.push(() => {
        let ok = true;
        const href = link.url.replace(/\{([^{}]*)\}/g, (_, key) => {
          const r = rows.find((x) => x.f.name === key && !x.secret);
          let v = r ? r.value() : undefined;
          if (v === undefined && r && edit && Object.prototype.hasOwnProperty.call(config, key)) v = config[key];
          if (v === undefined || v === null || v === "") { ok = false; return ""; }
          v = String(v);
          if (r && r.f.type === "url") {
            v = fullAddress(v).replace(/\/+$/, "");
            if (addressProblem(v)) ok = false;
          }
          return v;
        });
        if (ok && addressProblem(href)) ok = false;
        a.hidden = !ok;
        if (ok) a.href = href; else a.removeAttribute("href");
      });
      return a;
    }

    // watch checks a field as it is typed: when it loses focus, and while typing once it has
    // shown a problem. A field not yet filled in is called required only on Test or Save.
    function watch(r) {
      let timer = 0;
      const show = () => {
        let p = edit && !r.dirty() ? "" : r.problem();
        if (p === t("Required.") && r.err.hidden) p = "";
        mark(r, p);
      };
      r.node.addEventListener("focusout", (e) => {
        if (!e.target.matches || !e.target.matches("input, textarea, select")) return;
        if (r.f.type === "url" && r.input && r.input.value.trim() !== "") {
          const full = fullAddress(r.input.value);
          if (full !== r.input.value) { r.input.value = full; changed(); }
        }
        r.touched = true;
        show();
      });
      r.node.addEventListener("input", () => {
        if (!r.touched && r.err.hidden) return;
        clearTimeout(timer);
        timer = setTimeout(show, 300);
      });
    }

    function mark(r, p) {
      r.err.textContent = p;
      r.err.hidden = !p;
      if (r.input) {
        if (p) r.input.setAttribute("aria-invalid", "true"); else r.input.removeAttribute("aria-invalid");
      }
    }

    function plainRow(f, i) {
      const id = prefix + i;
      const has = Object.prototype.hasOwnProperty.call(config, f.name);
      const cur = has ? config[f.name] : undefined;
      // A new connection starts with the field's default filled in.
      const prefill = !edit && !has && f.default !== undefined && f.default !== null && !MULTILINE.has(f.type || "");
      const type = f.type || "";
      let input;
      if (type === "boolean") {
        input = el("input", { type: "checkbox", id, disabled });
        input.checked = has ? cur === true : f.default === true;
      } else if (type === "select") {
        input = el("select", { class: "in", id, disabled },
          el("option", { value: "" }, f.default !== undefined && f.default !== null ? t("Default ({value})", { value: showPlain(f.default) }) : t("Choose…")),
          (f.options || []).map((o) => el("option", { value: String(o.value) }, o.label || String(o.value))));
        input.value = has ? String(cur) : "";
      } else if (MULTILINE.has(type)) {
        let text = "";
        if (has) text = type === "list" && Array.isArray(cur) ? cur.join("\n") : type === "json" ? JSON.stringify(cur, null, 2) : showPlain(cur);
        input = el("textarea", { class: "in ta", id, disabled, spellcheck: false, placeholder: type === "list" ? t("One per line") : (f.placeholder || "") }, text);
      } else {
        input = el("input", {
          class: "in", id, disabled, autocomplete: "off", autocapitalize: "off", spellcheck: false,
          type: NUMERIC.has(type) ? "number" : "text", inputmode: type === "url" ? "url" : null,
          placeholder: f.placeholder ? String(f.placeholder) : "",
          value: has ? showPlain(cur) : prefill ? showPlain(f.default) : "",
        });
        if (NUMERIC.has(type)) {
          if (f.min !== undefined && f.min !== null) input.min = String(f.min);
          if (f.max !== undefined && f.max !== null) input.max = String(f.max);
          if (type === "integer") input.step = "1";
        }
      }
      const shell = fieldShell(f, id, type === "boolean"
        ? el("span", { class: "hrow" }, input, el("span", { class: "t13" }, f.default === true ? t("On unless turned off") : t("Off unless turned on")))
        : input);
      input.setAttribute("aria-describedby", id + "-err");
      const text = () => (type === "boolean" ? String(input.checked) : input.value);
      const start = text();
      input.addEventListener(type === "boolean" || type === "select" ? "change" : "input", changed);
      const r = {
        f, node: shell.node, err: shell.err, input, secret: false, existing: has,
        hasValue: () => (type === "boolean" ? input.checked !== (f.default === true) : input.value.trim() !== ""),
        dirty: () => text() !== start,
        // value is the field as it is saved; undefined when it is empty.
        value() {
          if (type === "boolean") return input.checked;
          const v = input.value;
          if (v.trim() === "") return undefined;
          if (NUMERIC.has(type)) return Number(v);
          if (type === "list") return v.split("\n").map((s) => s.trim()).filter(Boolean);
          if (type === "json") return JSON.parse(v);
          if (type === "select") {
            const o = (f.options || []).find((x) => String(x.value) === v);
            return o ? o.value : v;
          }
          if (f.undeclared) return parsePlain(v);
          if (type === "url") return fullAddress(v);
          return type === "text" ? v : v.trim();
        },
        // problem says what is wrong with the value, or "" when it is fine.
        problem() {
          if (type === "boolean") return "";
          const v = input.value.trim();
          if (v === "") return f.required ? t("Required.") : "";
          if (NUMERIC.has(type)) {
            const n = Number(v);
            if (!Number.isFinite(n)) return t("Enter a number.");
            if (type === "integer" && !Number.isInteger(n)) return t("Enter a whole number.");
            if (f.min !== undefined && f.min !== null && n < f.min) return t("At least {min}.", { min: f.min });
            if (f.max !== undefined && f.max !== null && n > f.max) return t("At most {max}.", { max: f.max });
          }
          if (type === "json") {
            try { JSON.parse(v); } catch (e) { return t("This is not valid JSON: {reason}", { reason: e.message }); }
          }
          if (type === "url") {
            const p = addressProblem(fullAddress(v));
            if (p) return p;
          }
          if (f.pattern && !MULTILINE.has(type)) {
            try {
              if (!new RegExp(f.pattern).test(type === "url" ? fullAddress(v) : v)) return f.placeholder ? t("This is not in the expected form, such as {example}.", { example: f.placeholder }) : t("This is not in the expected form.");
            } catch (e) { /* a pattern this browser can't read is not checked here */ }
          }
          return "";
        },
      };
      return r;
    }

    // signInPanel offers to sign in through the system's own page, in a new tab, instead of
    // pasting a token. The page sends the browser back to this computer, where incentru takes
    // the token; the browser only ever holds a reference to it.
    function signInPanel() {
      const label = connector.sign_in;
      const secretRows = rows.filter((r) => r.secret && signInFields.has(r.f.name));
      const showRows = (on) => secretRows.forEach((r) => { r.node.hidden = !on; });
      const box = el("div", { class: "signin stack s8" });
      if (!onThisComputer()) {
        box.append(el("p", { class: "faint t125" }, t("{label} works when this page is opened on the computer incentru runs on. Here, paste an access key instead.", { label })));
        return box;
      }
      const status = el("p", { class: "t13", role: "status", hidden: true });
      const btn = el("button", { type: "button", class: "btn pri fit" }, label);
      const paste = el("button", { type: "button", class: "btn sm quiet fit" }, t("or paste an access key instead"));
      paste.addEventListener("click", () => { showRows(true); paste.hidden = true; });
      const say = (...parts) => { status.replaceChildren(...parts); status.hidden = false; };
      const failed = (text, detail) => {
        say(el("span", { class: "ferr" }, text),
          detail ? el("details", { class: "where" }, el("summary", {}, t("Show details")), el("p", { class: "mono t12" }, detail)) : "");
        btn.disabled = false;
      };
      const done = () => {
        showRows(false);
        paste.hidden = true;
        btn.textContent = t("Sign in again");
        btn.className = "btn sm fit";
        btn.disabled = false;
        say(el("span", { class: "sealed" }, icon("lock", 14), el("span", {}, t("Signed in · stored encrypted on this computer"))));
        changed();
      };
      btn.addEventListener("click", async () => {
        btn.disabled = true;
        // In the incentru app's window the sign-in page opens in the browser, which the app
        // hands it to. Elsewhere the tab opens now, while the click lets it; it goes to the
        // sign-in page once incentru has prepared it.
        const app = window.incentruApp;
        const tab = app ? null : window.open("about:blank", "_blank");
        let started;
        try {
          started = await api("POST", "/api/sign-in/start", { connector: connector.key, connection: (detail && detail.name) || "", set: currentDraft().set });
        } catch (e) {
          if (tab) tab.close();
          failed(t("The sign-in could not start. Check the settings above."), e.message);
          return;
        }
        if (!app && !tab) { failed(t("Your browser blocked the sign-in tab. Allow pop-ups for this page and try again.")); return; }
        say(app ? t("Finish signing in in your browser…") : t("Finish signing in on the page that opened…"));
        let over = false;
        const channel = new BroadcastChannel("incentru-sign-in");
        const back = async (d) => {
          if (over || d.state !== started.state) return;
          over = true;
          channel.close();
          if (d.error) {
            failed(d.error === "access_denied" ? t("You cancelled the sign-in.") : t("The sign-in did not finish. Try again."),
              d.error + (d.description ? ": " + d.description : ""));
            return;
          }
          try {
            const r = await api("POST", "/api/sign-in/finish", { state: d.state, code: d.code });
            signedIn = { handle: r.handle };
            done();
          } catch (e) {
            failed(t("The sign-in did not finish. Try again."), e.message);
          }
        };
        channel.onmessage = (m) => back(m.data || {});
        // A page the sign-in tab cannot reach, such as the app's window, asks incentru what the
        // sign-in sent back, each second for ten minutes or until the person leaves the form.
        const until = Date.now() + 10 * 60 * 1000;
        const ask = async () => {
          if (over || !btn.isConnected || Date.now() > until) { if (!over) channel.close(); return; }
          try {
            const r = await api("GET", "/api/sign-in/" + encodeURIComponent(started.state));
            if (!r.waiting) { back(r); return; }
          } catch (e) { /* asked again in a second */ }
          setTimeout(ask, 1000);
        };
        setTimeout(ask, 1000);
        if (app) app.open(started.url);
        else tab.location.href = started.url;
      });
      if (!edit) showRows(false);
      box.append(btn, status, paste);
      if (edit) paste.hidden = true;
      return box;
    }

    // secretRow is a secret: a password field to write it, or, once one is set, a line that says
    // so with an explicit Replace.
    function secretRow(f, i) {
      const id = prefix + i;
      const set = edit && isSet.get(f.name);
      const holder = el("div", { class: "stack s6" });
      const shell = fieldShell(f, id, holder);
      const r = {
        f, node: shell.node, err: shell.err, input: null, secret: true,
        hasValue: () => set || !!(r.input && r.input.value !== ""),
        dirty: () => !!(r.input && r.input.value !== ""),
        value: () => (r.input && r.input.value !== "" ? r.input.value : undefined),
        problem: () => (f.required && !set && !(signedIn && signInFields.has(f.name)) &&
          !(r.input && r.input.value !== "") ? t("Required.") : ""),
      };
      const note = el("span", { class: "note" }, icon("lock", 13), t("Stored encrypted on this computer. It can’t be shown again, here or to any AI."));
      const entry = () => {
        const input = el("input", {
          class: "in", id, type: "password", autocomplete: "new-password", disabled,
          placeholder: set ? t("New value") : "", "aria-describedby": id + "-err",
        });
        input.addEventListener("input", changed);
        r.input = input;
        const parts = [input];
        if (set) {
          const keep = el("button", { type: "button", class: "btn sm quiet" }, t("Keep the current one"));
          keep.addEventListener("click", () => { r.input = null; shown(); changed(); });
          parts.push(el("span", { class: "hrow" }, keep));
        }
        holder.replaceChildren(...parts, note);
      };
      const shown = () => {
        const replace = el("button", { type: "button", class: "btn sm", disabled }, t("Replace"));
        replace.addEventListener("click", () => { entry(); r.input.focus(); changed(); });
        holder.replaceChildren(
          el("span", { class: "sealed" }, icon("lock", 14), el("span", {}, t("Set · encrypted on this computer")), replace),
          el("span", { class: "faint t12" }, t("It can’t be shown again, here or to any AI.")));
      };
      if (set) shown(); else entry();
      return r;
    }

    function currentDraft() { return api_.draft(); }
    const api_ = {
      node,
      onChange(fn) { listeners.push(fn); },
      dirty: () => !!signedIn || rows.some((r) => r.dirty()),
      // validate marks each field with a problem and returns the first one's input, or null.
      // Editing checks only the fields that changed, so a setting that was already missing does
      // not block saving another change.
      validate() {
        let first = null;
        for (const r of rows) {
          const p = edit && !r.dirty() ? "" : r.problem();
          mark(r, p);
          if (p && !first) {
            first = r.input || r.node.querySelector("button");
            if (adv && r.f.group === "advanced") adv.open = true;
          }
        }
        return first;
      },
      // draft is {set, secrets, unset, sign_in}: in new mode every filled field that is not
      // its default, in edit mode only what changed, with a cleared setting in unset; sign_in
      // is the sign-in finished in this form.
      draft() {
        const out = { set: {}, secrets: {}, unset: [] };
        if (signedIn) out.sign_in = signedIn.handle;
        for (const r of rows) {
          const v = r.value();
          if (r.secret) {
            if (v !== undefined && !(signedIn && signInFields.has(r.f.name))) out.secrets[r.f.name] = v;
            continue;
          }
          if (edit && !r.dirty()) continue;
          if (!edit && r.f.type === "boolean" && v === (r.f.default === true)) continue;
          if (!edit && v !== undefined && r.f.default !== undefined && r.f.default !== null &&
            JSON.stringify(v) === JSON.stringify(r.f.default)) continue;
          if (v === undefined) {
            if (edit && r.existing) out.unset.push(r.f.name);
          } else {
            out.set[r.f.name] = v;
          }
        }
        return out;
      },
    };
    return api_;
  }

  // setupPanel lists the steps to prepare a system for a connection, with its guide.
  function setupPanel(connector, opts) {
    const o = opts || {};
    const steps = (connector && connector.setup) || [];
    const parts = [];
    if (o.title !== false) parts.push(el("h3", {}, connector && connector.name ? t("Setting up {name}", { name: connector.name }) : t("Setting up this system")));
    if (steps.length) {
      parts.push(el("ol", { class: "setup" }, steps.map((s) => el("li", {}, s))));
    } else {
      parts.push(el("p", { class: "mute t13" }, t("Have the system’s address at hand, and an account for incentru with the rights it should use. Give it only the rights the AI needs.")));
    }
    if (connector && connector.docs) {
      parts.push(el("a", { class: "ul t13", href: connector.docs, target: "_blank", rel: "noopener noreferrer" }, t("Read the guide")));
    }
    if (connector && connector.key) parts.push(window.App.guideLinks({ system: connector.key, heading: "" }));
    return el("div", { class: "stack s10" }, ...parts);
  }

  window.ConnectionForm = { build, setupPanel };
})();
