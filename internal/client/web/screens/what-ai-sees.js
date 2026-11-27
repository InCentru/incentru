/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// What AI sees: the masking level, plain fields, exceptions and a live preview on an invented record.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox } = window.App;

  const ORDER = ["layout", "masked", "real"]; // strictest to loosest
  const LEVELS = [
    ["layout", "Hide everything", "The AI sees field names and how many records there are. No values at all."],
    ["masked", "Hide values, keep plain fields", "Names, emails and ids become placeholders. Plain fields such as status and counts are sent."],
    ["real", "Send real values", "The AI sees the data as it is. Passwords and keys are still never sent."],
  ];
  const RULES = [["never", "Never"], ["standin", "Placeholder"], ["real", "Real"]];
  const NOTES = {
    layout: "The AI gets the count and the field names. It can still count, compare and plan, then act through incentru.",
    masked: "Long lists are sent compact: the count, the field names and the first 20 rows.",
    real: "Every value except secrets goes to the AI tool and to whichever model it uses.",
  };

  const splitList = (s) => s.split(",").map((x) => x.trim()).filter(Boolean);

  async function render(arg, ctx) {
    const [m, conns] = await Promise.all([api("GET", "/api/masking"), api("GET", "/api/connections")]);
    const names = (conns || []).map((c) => c.name);
    const state = {
      level: m.level,
      plain: (m.plain || []).slice(),
      exceptions: (m.exceptions || []).map((e) => ({ field: e.field, rule: e.rule, connection: e.connection || "" })),
    };
    const floorIdx = m.floor ? ORDER.indexOf(m.floor) : -1;
    const body = () => ({ level: state.level, plain: state.plain, exceptions: state.exceptions });

    // header: Save and its state
    const saved = el("span", { class: "check" }, icon("check", 13, 2), "Saved");
    const saveBtn = el("button", { type: "button", class: "btn pri", disabled: true }, "Save");
    ctx.header({ title: "What AI sees", sub: "incentru hides values on this machine before anything reaches an AI", actions: [saved, saveBtn] });
    const dirty = (d) => {
      saveBtn.disabled = !d;
      saved.replaceChildren(...(d ? ["Not saved yet"] : [icon("check", 13, 2), "Saved"]));
    };
    saveBtn.addEventListener("click", async () => {
      saveBtn.disabled = true;
      try {
        await api("PUT", "/api/masking", body());
        dirty(false);
        await window.App.refreshOverview();
      } catch (e) {
        toast(e.message, true);
        saveBtn.disabled = false;
      }
    });

    const changed = () => { dirty(true); schedulePreview(); };

    // levels
    const levelBox = el("div", { class: "hrow" });
    const drawLevels = () => levelBox.replaceChildren(...LEVELS.map(([id, title, desc]) => {
      const b = el("button", { type: "button", class: "lv", "aria-pressed": String(state.level === id), disabled: floorIdx >= 0 && ORDER.indexOf(id) > floorIdx },
        el("span", { class: "t" }, title, id === "masked" ? el("span", { class: "tag" }, "recommended") : null),
        el("span", { class: "d" }, desc));
      b.addEventListener("click", () => { state.level = id; drawLevels(); changed(); });
      return b;
    }));
    drawLevels();

    const notes = [];
    if (m.floor) notes.push(el("p", { class: "faint t125" }, "This machine’s minimum is “" + m.floor + "”: looser levels are turned off."));
    if (m.enrolled) notes.push(el("p", { class: "faint t125" }, "The control plane's settings take the place of these while the node runs."));

    const levelPanel = el("section", { class: "pnl pad-l stack s14", "aria-labelledby": "lvl" },
      el("h2", { id: "lvl", class: "h2" }, "For every system"), levelBox, ...notes);

    // preview
    const cmp = el("div", { class: "cmp", role: "table", "aria-label": "Field, value on this machine, value the AI gets" });
    const noteP = el("p", { class: "faint t125 mt4" });
    let previewTimer = null, previewSeq = 0;
    const text = (v) => (typeof v === "string" ? v : JSON.stringify(v));
    const drawPreview = (p) => {
      const parts = [
        el("span", { class: "hd", role: "columnheader" }, "Field"), el("span", { class: "hd", role: "columnheader" }, "On this machine"),
        el("span", { class: "hd", "aria-hidden": "true" }), el("span", { class: "hd", role: "columnheader" }, "The AI gets"),
      ];
      for (const [field, src] of Object.entries(p.example || {})) {
        const out = (p.masked || {})[field];
        let cell;
        if (out === undefined || out === null) cell = el("span", { class: "faint t125 italic" }, "left out");
        else if (typeof out === "string" && /^\[.*\]$/.test(out)) cell = el("span", { class: "ph" }, out);
        else cell = el("span", { class: "mono" }, text(out));
        parts.push(el("span", { class: "mono", role: "cell" }, field), el("span", { class: "mono mute", role: "cell" }, text(src)),
          el("span", { class: "faint", "aria-hidden": "true" }, "→"), el("span", { role: "cell" }, cell));
      }
      cmp.replaceChildren(...parts);
      noteP.textContent = NOTES[state.level] + (state.level === "masked" && state.plain.length ? " Plain fields: " + state.plain.join(", ") + "." : "");
    };
    const runPreview = async () => {
      const seq = ++previewSeq;
      try {
        const p = await api("POST", "/api/masking/preview", body());
        if (seq === previewSeq) drawPreview(p);
      } catch (e) {
        if (seq === previewSeq) cmp.replaceChildren(errorBox(e.message));
      }
    };
    function schedulePreview() {
      clearTimeout(previewTimer);
      previewTimer = setTimeout(runPreview, 250);
    }

    const previewPanel = el("section", { class: "pnl pad-l w-main stack", "aria-labelledby": "pv" },
      el("div", { class: "hrow base" }, el("h2", { id: "pv", class: "h2" }, "How a person reaches the AI"),
        el("span", { class: "faint t12" }, "An invented example, not your data")),
      cmp, noteP);

    // plain fields and exceptions
    const plainInput = el("input", { class: "in", id: "plain", value: state.plain.join(", "), placeholder: "status, count", autocomplete: "off", spellcheck: false });
    plainInput.addEventListener("input", () => { state.plain = splitList(plainInput.value); changed(); });

    const excBox = el("div");
    const drawExc = () => {
      const rows = state.exceptions.map((e, i) => {
        const seg = el("span", { class: "seg", role: "group", "aria-label": e.field },
          RULES.map(([rule, label]) => {
            const b = el("button", { type: "button", "aria-pressed": String(e.rule === rule) }, label);
            b.addEventListener("click", () => { e.rule = rule; drawExc(); changed(); });
            return b;
          }));
        const rm = el("button", { type: "button", class: "btn sm quiet", "aria-label": "Remove the exception for " + e.field }, "Remove");
        rm.addEventListener("click", () => { state.exceptions.splice(i, 1); drawExc(); changed(); });
        return el("div", { class: "rl" },
          el("span", { class: "who" }, el("span", { class: "mono" }, e.field), el("span", { class: "faint t12" }, e.connection || "every system")), seg, rm);
      });
      rows.push(el("div", { class: "rl" },
        el("span", { class: "who" }, el("span", { class: "mono" }, "passwords, tokens, keys"), el("span", { class: "faint t12" }, "every system")),
        el("span", { class: "lock" }, icon("lock", 13), "Never, always")));
      excBox.replaceChildren(...rows);
    };
    drawExc();

    const addBox = el("div");
    const addBtn = el("button", { type: "button", class: "btn sm" }, "Add an exception");
    addBtn.addEventListener("click", () => {
      const field = el("input", { class: "in", placeholder: "field name", "aria-label": "Field name", autocomplete: "off", spellcheck: false });
      const conn = el("select", { class: "in", "aria-label": "System" }, el("option", { value: "" }, "every system"),
        names.map((n) => el("option", { value: n }, n)));
      const ok = el("button", { type: "button", class: "btn sm" }, "Add");
      ok.addEventListener("click", () => {
        const f = field.value.trim();
        if (!f) { field.focus(); return; }
        state.exceptions.push({ field: f, rule: "never", connection: conn.value });
        addBox.replaceChildren();
        drawExc();
        changed();
      });
      addBox.replaceChildren(el("div", { class: "addrow" }, field, conn, ok));
      field.focus();
    });

    const exPanel = el("section", { class: "pnl pad-l w-side stack s6", "aria-labelledby": "ex" },
      el("div", { class: "hrow" }, el("h2", { id: "ex", class: "h2 flex1" }, "Exceptions"), addBtn),
      addBox, excBox,
      el("div", { class: "fl mt8" }, el("label", { for: "plain" }, "Plain fields, sent as they are"), plainInput,
        el("span", { class: "faint t12" }, "Comma-separated field names, such as status or count.")),
      el("p", { class: "faint t125 mt8" }, "Placeholders stay the same for a whole chat, so the AI can say “disable [name 1]” and incentru puts the real person back before it acts."));

    runPreview();
    return el("div", { class: "view" }, levelPanel, el("div", { class: "cols stretch" }, previewPanel, exPanel));
  }

  window.Screens["what-ai-sees"] = { render };
})();
