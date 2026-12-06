/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// The settings form of a connection, built from what its connector declares: the simple fields
// first, the advanced ones folded away, help and an example under each field, and secrets that
// are only ever written. Adding and editing a connection use the same form.
(function () {
  "use strict";
  const { el, icon, humanize, parsePlain, showPlain } = window.App;

  const NUMERIC = new Set(["integer", "number"]);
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
    const changed = () => listeners.forEach((fn) => fn());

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
    const simple = rows.filter((r) => r.f.group !== "advanced");
    const advanced = rows.filter((r) => r.f.group === "advanced");

    const node = el("div", { class: "stack s14" }, simple.map((r) => r.node));
    let adv = null;
    if (advanced.length) {
      adv = el("details", { class: "adv" },
        el("summary", {}, "Advanced settings", el("span", { class: "faint t125" }, " · " + advanced.length)),
        el("div", { class: "stack s14" }, advanced.map((r) => r.node)));
      if (edit && advanced.some((r) => r.hasValue())) adv.open = true;
      node.append(adv);
    }
    if (rows.length === 0) node.append(el("p", { class: "faint t13" }, "This system needs no settings."));

    // fieldShell lays out one field: its label with Required or optional, the input, the help,
    // the example and room for a problem.
    function fieldShell(f, id, control) {
      const err = el("span", { class: "ferr", id: id + "-err", hidden: true });
      const label = f.label || humanize(f.name);
      const parts = [
        el("span", { class: "flab" }, el("label", { for: id }, label),
          f.required ? el("span", { class: "req" }, "Required") : el("span", { class: "opt" }, "optional")),
        control,
      ];
      if (f.help) parts.push(el("span", { class: "fhelp" }, f.help));
      if (f.placeholder && !f.secret && f.type !== "boolean") {
        parts.push(el("span", { class: "fex" }, "Example: ", el("span", { class: "mono" }, String(f.placeholder))));
      }
      if (f.default !== undefined && f.default !== null && f.default !== "" && f.type !== "boolean") {
        parts.push(el("span", { class: "fhelp" }, "Left empty, it is ", el("span", { class: "mono" }, showPlain(f.default)), "."));
      }
      parts.push(err);
      return { node: el("div", { class: "fl" }, ...parts), err };
    }

    function plainRow(f, i) {
      const id = prefix + i;
      const has = Object.prototype.hasOwnProperty.call(config, f.name);
      const cur = has ? config[f.name] : undefined;
      const type = f.type || "";
      let input;
      if (type === "boolean") {
        input = el("input", { type: "checkbox", id, disabled });
        input.checked = has ? cur === true : f.default === true;
      } else if (type === "select") {
        input = el("select", { class: "in", id, disabled },
          el("option", { value: "" }, f.default !== undefined && f.default !== null ? "Default (" + showPlain(f.default) + ")" : "Choose…"),
          (f.options || []).map((o) => el("option", { value: String(o.value) }, o.label || String(o.value))));
        input.value = has ? String(cur) : "";
      } else if (MULTILINE.has(type)) {
        let text = "";
        if (has) text = type === "list" && Array.isArray(cur) ? cur.join("\n") : type === "json" ? JSON.stringify(cur, null, 2) : showPlain(cur);
        input = el("textarea", { class: "in ta", id, disabled, spellcheck: false, placeholder: type === "list" ? "One per line" : (f.placeholder || "") }, text);
      } else {
        input = el("input", {
          class: "in", id, disabled, autocomplete: "off", autocapitalize: "off", spellcheck: false,
          type: NUMERIC.has(type) ? "number" : "text", inputmode: type === "url" ? "url" : null,
          placeholder: f.placeholder ? String(f.placeholder) : "",
          value: has ? showPlain(cur) : "",
        });
        if (NUMERIC.has(type)) {
          if (f.min !== undefined && f.min !== null) input.min = String(f.min);
          if (f.max !== undefined && f.max !== null) input.max = String(f.max);
          if (type === "integer") input.step = "1";
        }
      }
      const shell = fieldShell(f, id, type === "boolean"
        ? el("span", { class: "hrow" }, input, el("span", { class: "t13" }, f.default === true ? "On unless turned off" : "Off unless turned on"))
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
          return type === "text" ? v : v.trim();
        },
        // problem says what is wrong with the value, or "" when it is fine.
        problem() {
          if (type === "boolean") return "";
          const v = input.value.trim();
          if (v === "") return f.required ? "Required." : "";
          if (NUMERIC.has(type)) {
            const n = Number(v);
            if (!Number.isFinite(n)) return "Enter a number.";
            if (type === "integer" && !Number.isInteger(n)) return "Enter a whole number.";
            if (f.min !== undefined && f.min !== null && n < f.min) return "At least " + f.min + ".";
            if (f.max !== undefined && f.max !== null && n > f.max) return "At most " + f.max + ".";
          }
          if (type === "json") {
            try { JSON.parse(v); } catch (e) { return "This is not valid JSON: " + e.message; }
          }
          if (f.pattern && !MULTILINE.has(type)) {
            try {
              if (!new RegExp("^(?:" + f.pattern + ")$").test(v)) return "This is not in the expected form" + (f.placeholder ? ", such as " + f.placeholder : "") + ".";
            } catch (e) { /* a pattern this browser can't read is not checked here */ }
          }
          return "";
        },
      };
      return r;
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
        problem: () => (f.required && !set && !(r.input && r.input.value !== "") ? "Required." : ""),
      };
      const note = el("span", { class: "note" }, icon("lock", 13), "Stored encrypted on this machine. It can’t be shown again, here or to any AI.");
      const entry = () => {
        const input = el("input", {
          class: "in", id, type: "password", autocomplete: "new-password", disabled,
          placeholder: set ? "New value" : "", "aria-describedby": id + "-err",
        });
        input.addEventListener("input", changed);
        r.input = input;
        const parts = [input];
        if (set) {
          const keep = el("button", { type: "button", class: "btn sm quiet" }, "Keep the current one");
          keep.addEventListener("click", () => { r.input = null; shown(); changed(); });
          parts.push(el("span", { class: "hrow" }, keep));
        }
        holder.replaceChildren(...parts, note);
      };
      const shown = () => {
        const replace = el("button", { type: "button", class: "btn sm", disabled }, "Replace");
        replace.addEventListener("click", () => { entry(); r.input.focus(); changed(); });
        holder.replaceChildren(
          el("span", { class: "sealed" }, icon("lock", 14), el("span", {}, "Set · encrypted on this machine"), replace),
          el("span", { class: "faint t12" }, "It can’t be shown again, here or to any AI."));
      };
      if (set) shown(); else entry();
      return r;
    }

    return {
      node,
      onChange(fn) { listeners.push(fn); },
      dirty: () => rows.some((r) => r.dirty()),
      // validate marks each field with a problem and returns the first one's input, or null.
      // Editing checks only the fields that changed, so a setting that was already missing does
      // not block saving another change.
      validate() {
        let first = null;
        for (const r of rows) {
          const p = edit && !r.dirty() ? "" : r.problem();
          r.err.textContent = p;
          r.err.hidden = !p;
          const target = r.input;
          if (target) {
            if (p) target.setAttribute("aria-invalid", "true"); else target.removeAttribute("aria-invalid");
          }
          if (p && !first) {
            first = target || r.node.querySelector("button");
            if (adv && r.f.group === "advanced") adv.open = true;
          }
        }
        return first;
      },
      // draft is {set, secrets, unset}: in new mode every filled field, in edit mode only what
      // changed, with a cleared setting in unset.
      draft() {
        const out = { set: {}, secrets: {}, unset: [] };
        for (const r of rows) {
          const v = r.value();
          if (r.secret) {
            if (v !== undefined) out.secrets[r.f.name] = v;
            continue;
          }
          if (edit && !r.dirty()) continue;
          if (!edit && r.f.type === "boolean" && v === (r.f.default === true)) continue;
          if (v === undefined) {
            if (edit && r.existing) out.unset.push(r.f.name);
          } else {
            out.set[r.f.name] = v;
          }
        }
        return out;
      },
    };
  }

  // setupPanel lists the steps to prepare a system for a connection, with its guide.
  function setupPanel(connector, opts) {
    const o = opts || {};
    const steps = (connector && connector.setup) || [];
    const parts = [];
    if (o.title !== false) parts.push(el("h3", {}, "Setting up " + ((connector && connector.name) || "this system")));
    if (steps.length) {
      parts.push(el("ol", { class: "setup" }, steps.map((s) => el("li", {}, s))));
    } else {
      parts.push(el("p", { class: "mute t13" }, "Have the system’s address at hand, and an account for incentru with the rights it should use. " +
        "Give it only the rights the AI needs."));
    }
    if (connector && connector.docs) {
      parts.push(el("a", { class: "ul t13", href: connector.docs, target: "_blank", rel: "noopener noreferrer" }, "Read the guide"));
    }
    return el("div", { class: "stack s10" }, ...parts);
  }

  window.ConnectionForm = { build, setupPanel };
})();
