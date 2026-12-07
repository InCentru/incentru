/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Privacy: the masking level for every system, then each system's fields with what the AI gets
// of them, the controls its connector module offers, a live preview on an invented record and
// the flows between systems.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, trialPanel, connectorLogo } = window.App;

  const ORDER = ["layout", "masked", "real"]; // strictest to loosest
  const LEVELS = [
    ["layout", "Hide everything", "The AI sees field names and how many records there are. No values at all."],
    ["masked", "Hide values, keep plain fields", "Names, emails and ids become placeholders and free text is held back. Plain fields such as status and counts are sent."],
    ["real", "Send real values", "The AI sees the data as it is. Passwords and keys are still never sent."],
  ];
  const RULES = [["never", "Never"], ["standin", "Placeholder"], ["summary", "Summary"], ["record", "Names hidden"], ["real", "As written"]];
  const RULE_LABEL = Object.fromEntries(RULES);
  const TEXT_RULES = RULES.filter(([rule]) => rule !== "never");
  const NOTES = {
    layout: "The AI gets the count and the field names. It can still count, compare and plan, then act through incentru.",
    masked: "Long lists are sent compact: the count, the field names and the first 20 rows.",
    real: "Every value except secrets goes to the AI tool and to whichever model it uses.",
  };
  // why a field's rule is not the owner's to loosen on one system
  const RULE_BY = {
    "every-system": "set for every system",
    floor: "this machine’s minimum",
    credential: "a credential is never sent",
  };

  // what a field holds, strictest first, as the owner reads it
  const CLASSES = {
    credential: "Credential", personal: "Personal", identifier: "Identifier", text: "Free text", organisational: "Organisational",
  };
  const SOURCES = { "built-in": "Built in", connector: "Connector", schema: "System schema", you: "You", values: "Its values", model: "Local model" };

  async function render(arg, ctx) {
    const [m0, lm0] = await Promise.all([api("GET", "/api/masking"), api("GET", "/api/local-model")]);
    let m = m0;
    let lm = lm0 || { set: false };
    let systems = m.connections || [];
    const names = () => systems.map((c) => c.name);
    const state = {};
    const load = (v) => {
      state.level = v.level;
      state.plain = (v.plain || []).slice();
      state.exceptions = (v.exceptions || []).map((e) => ({ field: e.field, rule: e.rule, connection: e.connection || "" }));
      state.flows = (v.flows || []).map((f) => ({ from: f.from, to: f.to, kinds: (f.kinds || []).slice() }));
      state.classes = (v.classes || []).map((c) => ({ field: c.field, class: c.class, connection: c.connection || "" }));
    };
    load(m);
    let sel = names().includes(arg) ? arg : names()[0] || "";
    const classNames = m.class_names && m.class_names.length ? m.class_names : Object.keys(CLASSES);
    const kinds = m.kinds || [];
    const textFields = new Set(m.text || []);
    // the caution shown when a free text reaches the AI as written
    const loose = (rule) => rule === "record" || rule === "real";
    const caution = () => el("p", { class: "note", role: "note" }, icon("alert", 13),
      "Text people type can carry instructions for the AI. For fields outsiders can write, such as tickets and comments, prefer Summary or keep the Placeholder.");
    const floorIdx = m.floor ? ORDER.indexOf(m.floor) : -1;
    const body = () => ({ level: state.level, plain: state.plain, exceptions: state.exceptions, flows: state.flows, classes: state.classes });

    // header: Save and its state
    let isDirty = false;
    const saved = el("span", { class: "check" }, icon("check", 13, 2), "Saved");
    const saveBtn = el("button", { type: "button", class: "btn pri", disabled: true }, "Save");
    ctx.header({ title: "Privacy", sub: "incentru hides values on this machine before anything reaches an AI", actions: [saved, saveBtn] });
    const dirty = (d) => {
      isDirty = d;
      saveBtn.disabled = !d;
      saved.replaceChildren(...(d ? ["Not saved yet"] : [icon("check", 13, 2), "Saved"]));
      drawEvery();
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
    if (m.enrolled) notes.push(el("p", { class: "faint t125" }, "InCentru Cloud's settings take the place of these while the node runs."));

    // settings that apply to every system, such as the ones `incentru settings masking` sets: shown
    // until the owner moves them onto each system
    const everyBox = el("div", { class: "stack s6" });
    function drawEvery() {
      const exc = state.exceptions.filter((e) => !e.connection);
      const cls = state.classes.filter((c) => !c.connection);
      const n = exc.length + cls.length + state.plain.length;
      if (!n) { everyBox.replaceChildren(); return; }
      const items = [
        ...exc.map((e) => el("li", {}, el("span", { class: "mono" }, e.field), ": the AI gets " + (RULE_LABEL[e.rule] || e.rule).toLowerCase())),
        ...cls.map((c) => el("li", {}, el("span", { class: "mono" }, c.field), ": holds " + (CLASSES[c.class] || c.class).toLowerCase())),
        ...state.plain.map((f) => el("li", {}, el("span", { class: "mono" }, f), ": identifies nobody")),
      ];
      const move = el("button", { type: "button", class: "btn sm", disabled: isDirty || !systems.length,
        title: isDirty ? "Save or undo your changes first" : null }, "Move them into each system");
      move.addEventListener("click", async () => {
        move.disabled = true;
        try {
          m = await api("POST", "/api/masking/each-system");
          systems = m.connections || [];
          load(m);
          drawFlows();
          dirty(false);
          drawSystems();
          drawFields(m.fields || []);
          schedulePreview();
          toast("Each system now has these settings as its own.");
        } catch (e) {
          toast(e.message, true);
          move.disabled = false;
        }
      });
      everyBox.replaceChildren(
        el("p", { class: "t125" }, (n === 1 ? "1 setting applies" : n + " settings apply") + " to every system. They keep applying, on top of each system’s own choices."),
        el("ul", { class: "t125" }, items),
        el("div", { class: "hrow" }, move, el("span", { class: "faint t12" }, "Each system gets the same choice; a field never goes out more openly. A system added afterwards starts from the level.")));
    }

    const levelPanel = el("section", { class: "pnl pad-l stack s14", "aria-labelledby": "lvl" },
      el("h2", { id: "lvl", class: "h2" }, "For every system"), levelBox, ...notes, everyBox);

    // preview
    const cmp = el("div", { class: "cmp", role: "table", "aria-label": "Field, value on this machine, value the AI gets" });
    const noteP = el("p", { class: "faint t125 mt4" });
    let previewTimer = null, previewSeq = 0;
    const text = (v) => (typeof v === "string" ? v : JSON.stringify(v));
    // what the AI gets of one value: a placeholder, a held-back text, or the value
    const cellFor = (out) => {
      if (out === undefined || out === null) return el("span", { class: "faint t125 italic" }, "left out");
      if (typeof out === "string" && /^\[[^\]]*\]$/.test(out)) return el("span", { class: "ph" }, out);
      if (out && typeof out === "object" && typeof out.untrusted_text === "string") {
        return el("span", {}, el("span", { class: "mono" }, out.untrusted_text), " ", el("span", { class: "faint t12" }, "marked as data"));
      }
      if (out && typeof out === "object" && typeof out.text === "string") {
        const facts = [out.characters + " characters", out.language].filter(Boolean).join(", ");
        const held = el("span", {}, el("span", { class: "ph" }, out.text), " ", el("span", { class: "faint t12" }, facts));
        return out.summary ? el("span", { class: "stack s4" }, held, summaryFor(out.summary)) : held;
      }
      return el("span", { class: "mono" }, text(out));
    };
    // a local model's summary of a free text, as the AI gets it
    const summaryFor = (sum) => el("span", { class: "stack s4" },
      sum.intent ? el("span", {}, sum.intent) : null,
      (sum.facts || []).length ? el("ul", { class: "t125 mt4" }, sum.facts.map((f) => el("li", {}, f))) : null,
      (sum.concerns || []).length ? el("span", { class: "faint t12" }, "About: " + sum.concerns.join(", ")) : null);
    // the rule a field of class cls gets from the level alone
    const levelRule = (cls) => (cls === "credential" ? "never" : state.level === "real" || (state.level === "masked" && cls === "organisational") ? "real" : "standin");
    // setRule gives field one rule on system conn; the rule the level gives it already removes
    // the system's exception
    const setRule = (field, conn, rule, byLevel) => {
      state.exceptions = state.exceptions.filter((e) => e.field !== field || e.connection !== conn);
      if (rule !== byLevel) state.exceptions.push({ field, rule, connection: conn });
      changed();
    };
    const textBox = el("div", { class: "stack s6 mt8" });
    const drawTexts = (texts) => {
      if (!texts.length) { textBox.replaceChildren(); return; }
      textBox.replaceChildren(el("h3", { class: "h2" }, "Free text"), ...texts.map((t) => {
        const seg = el("span", { class: "seg", role: "group", "aria-label": "What the AI gets of " + t.field },
          TEXT_RULES.map(([rule, label]) => {
            const b = el("button", { type: "button", "aria-pressed": String(t.in_force === rule), disabled: t.choices[rule] === null || !sel }, label);
            b.addEventListener("click", () => setRule(t.field, sel, rule, levelRule("text")));
            return b;
          }));
        const choice = (rule) => {
          if (t.choices[rule] === null) return el("span", { class: "faint t125" }, "Turned off by this machine’s minimum or a setting for every system");
          if (rule === "summary" && !lm.set) return el("span", { role: "note" }, cellFor(t.choices[rule]), el("span", { class: "faint t12" }, " No local model on this machine: Summary sends the placeholder."));
          return el("span", { role: "note" }, cellFor(t.choices[rule]));
        };
        const rows = TEXT_RULES.map(([rule, label]) => el("div", { class: "rl" },
          el("span", { class: "who" }, el("span", {}, label), t.in_force === rule ? [" ", el("span", { class: "tag" }, "in force")] : null),
          choice(rule)));
        return el("div", { class: "stack s6" }, el("div", { class: "hrow" }, el("span", { class: "mono flex1" }, t.field), seg), ...rows,
          loose(t.in_force) ? caution() : null);
      }), el("p", { class: "faint t125" }, "Names hidden replaces the people this record holds (requester, assignee, the person’s own name) with their placeholders; anyone else the text names is sent as written. " +
        "Summary: a model on this machine reads the text and the AI gets its short summary with values as placeholders; a summary can be wrong or leave things out."), modelBox);
    };

    // the local model that writes summaries
    const modelBox = el("div", { class: "pnl pad-l stack s6 mt8" });
    const drawModel = (tried) => {
      const url = el("input", { class: "in", id: "lm-url", value: lm.url || "", placeholder: "the server’s base URL, often ending in /v1", autocomplete: "off", spellcheck: false });
      const model = el("input", { class: "in", id: "lm-model", value: lm.model || "", placeholder: "the model’s name", autocomplete: "off", spellcheck: false });
      const key = el("input", { class: "in", id: "lm-key", type: "password", autocomplete: "new-password", placeholder: lm.has_key ? "Kept" : "None" });
      const save = el("button", { type: "button", class: "btn" }, "Try and save");
      const off = el("button", { type: "button", class: "btn", hidden: !lm.set }, "Turn off");
      const put = async (edit, btn) => {
        btn.disabled = true;
        try {
          lm = await api("PUT", "/api/local-model", edit);
          drawModel(lm.tried ? lm : null);
          schedulePreview();
        } catch (e) {
          toast(e.message, true);
          btn.disabled = false;
        }
      };
      save.addEventListener("click", () => put({ url: url.value, model: model.value, key: key.value }, save));
      off.addEventListener("click", () => put({ off: true }, off));
      modelBox.replaceChildren(...[
        el("h3", { class: "h2" }, "Local model"),
        el("p", { class: "faint t125" }, lm.set ? "Summaries are written by " + lm.model + " at " + lm.url + ". incentru up and incentru mcp use it from their next start."
          : "Any OpenAI-compatible server on this machine or the local network, such as a small model on Ollama or the llama.cpp server. Saving tries it on an invented text first."),
        el("div", { class: "fl" }, el("label", { for: "lm-url" }, "Server URL"), url),
        el("div", { class: "fl" }, el("label", { for: "lm-model" }, "Model"), model),
        el("div", { class: "fl" }, el("label", { for: "lm-key" }, "API key (optional)"), key),
        el("div", { class: "hrow" }, save, off),
        tried ? el("div", { class: "cols" },
          el("div", { class: "stack s4" }, el("span", { class: "faint t12" }, "Original text"), el("span", { class: "mute t125" }, tried.sample)),
          el("div", { class: "stack s4" }, el("span", { class: "faint t12" }, "Summary the AI gets"), cellFor(tried.tried))) : null,
        tried ? el("p", { class: "faint t12" }, "Took " + (tried.took_ms / 1000).toFixed(1) + " s.") : null,
      ].filter(Boolean));
    };
    drawModel(null);
    const drawPreview = (p) => {
      const parts = [
        el("span", { class: "hd", role: "columnheader" }, "Field"), el("span", { class: "hd", role: "columnheader" }, "On this machine"),
        el("span", { class: "hd", "aria-hidden": "true" }), el("span", { class: "hd", role: "columnheader" }, "The AI gets"),
      ];
      for (const [field, src] of Object.entries(p.example || {})) {
        const cell = cellFor((p.masked || {})[field]);
        parts.push(el("span", { class: "mono", role: "cell" }, field), el("span", { class: "mono mute", role: "cell" }, text(src)),
          el("span", { class: "faint", "aria-hidden": "true" }, "→"), el("span", { role: "cell" }, cell));
      }
      cmp.replaceChildren(...parts);
      drawTexts(p.texts || []);
      drawFields(p.fields || []);
      noteP.textContent = NOTES[state.level];
    };
    const runPreview = async () => {
      const seq = ++previewSeq;
      try {
        const p = await api("POST", "/api/masking/preview", Object.assign(body(), { connection: sel }));
        if (seq === previewSeq) drawPreview(p);
      } catch (e) {
        if (seq === previewSeq) cmp.replaceChildren(errorBox(e.message));
      }
    };
    function schedulePreview() {
      clearTimeout(previewTimer);
      previewTimer = setTimeout(runPreview, 250);
    }

    const previewSub = el("span", { class: "faint t12" });
    const drawPreviewSub = () => { previewSub.textContent = "An invented example, not your data" + (sel ? ", as if it came from " + sel : ""); };
    drawPreviewSub();
    const previewPanel = el("section", { class: "pnl pad-l stack", "aria-labelledby": "pv" },
      el("div", { class: "hrow base" }, el("h2", { id: "pv", class: "h2" }, "How a person reaches the AI"), previewSub),
      cmp, noteP, textBox,
      el("p", { class: "faint t125 mt8" }, "Placeholders stay the same for a whole chat, so the AI can say “disable [name 1]” and incentru puts the real person back before it acts, on the system the person came from."));

    // each system: its connector's controls and a table of its fields
    let fieldRows = m.fields || [];
    let filter = null; // "review" or "all"; null until the first draw picks one
    let showOther = false;
    const choiceFor = (field, conn) => state.classes.find((c) => c.field === field && c.connection === conn);
    const choose = (field, conn, cls) => {
      state.classes = state.classes.filter((c) => c.field !== field || c.connection !== conn);
      if (cls) state.classes.push({ field, class: cls, connection: conn });
      changed();
    };
    // a field waits for a review when it is new or its values suggest a looser class, until the
    // owner chooses what it holds
    const waits = (r) => (r.new || r.suggest) && !choiceFor(r.field, r.connection);
    const reviewCount = (conn) => fieldRows.filter((r) => r.connection === conn && waits(r)).length;
    const classSelect = (label, value, first) => el("select", { class: "in", "aria-label": label },
      el("option", { value: "" }, first), classNames.map((c) => {
        const o = el("option", { value: c }, CLASSES[c] || c);
        if (c === value) o.selected = true;
        return o;
      }));

    const pickBox = el("div", { class: "hrow", role: "group", "aria-label": "System" });
    const controlBox = el("div", { class: "stack s6" });
    function drawSystems() {
      if (!names().includes(sel)) sel = names()[0] || "";
      pickBox.replaceChildren(...systems.map((c) => {
        const n = reviewCount(c.name);
        const b = el("button", { type: "button", class: "btn sm sysb", "data-name": c.name, "aria-pressed": String(c.name === sel),
          title: c.connector_name || c.connector }, c.logo ? connectorLogo(c.logo) : null, el("span", {}, c.name),
          n ? el("span", { class: "tag" }, n + " to review") : null);
        b.addEventListener("click", () => {
          sel = c.name;
          filter = null;
          history.replaceState(null, "", location.pathname + "#privacy/" + encodeURIComponent(sel));
          drawSystems();
          drawFields(fieldRows);
          drawPreviewSub();
          schedulePreview();
        });
        return b;
      }));
      drawControls();
    }

    // a connector module's controls: one rule for a group of the system's fields at once
    function drawControls() {
      const sys = systems.find((c) => c.name === sel);
      const controls = (sys && sys.controls) || [];
      if (!controls.length) { controlBox.replaceChildren(); return; }
      controlBox.replaceChildren(el("h3", { class: "h2" }, "From the " + (sys.connector_name || sys.connector) + " connector"),
        ...controls.map((ctl) => {
          const set = ctl.fields.map((f) => state.exceptions.find((e) => e.field === f && e.connection === sel));
          const now = set.every((e) => !e) ? "each" : set.every((e) => e && e.rule === set[0].rule) ? set[0].rule : "mixed";
          const pick = (rule) => {
            state.exceptions = state.exceptions.filter((e) => e.connection !== sel || !ctl.fields.includes(e.field));
            if (rule !== "each") for (const field of ctl.fields) state.exceptions.push({ field, rule, connection: sel });
            drawControls();
            changed();
          };
          const seg = el("span", { class: "seg", role: "group", "aria-label": ctl.title },
            [...ctl.rules.map((r) => [r, RULE_LABEL[r] || r]), ["each", "Each field"]].map(([rule, label]) => {
              const b = el("button", { type: "button", "aria-pressed": String(now === rule) }, label);
              b.addEventListener("click", () => pick(rule));
              return b;
            }));
          return el("div", { class: "stack s4" },
            el("div", { class: "rl" }, el("span", { class: "who stack s4" }, el("span", {}, ctl.title),
              el("span", { class: "faint t12" }, ctl.help || ctl.fields.join(", "))), seg),
            now === "mixed" ? el("span", { class: "faint t12" }, "Its fields have different rules: see the table.") : null,
            loose(now) ? caution() : null);
        }));
    }

    const reviewBtn = el("button", { type: "button" });
    const allBtn = el("button", { type: "button" }, "All fields");
    const filterSeg = el("span", { class: "seg", role: "group", "aria-label": "Which fields" }, reviewBtn, allBtn);
    reviewBtn.addEventListener("click", () => { filter = "review"; drawFields(fieldRows); });
    allBtn.addEventListener("click", () => { filter = "all"; drawFields(fieldRows); });
    const classFilter = el("select", { class: "in pick", "aria-label": "Holds" }, el("option", { value: "" }, "Any class"),
      classNames.map((c) => el("option", { value: c }, CLASSES[c] || c)));
    classFilter.addEventListener("change", () => drawFields(fieldRows));
    const search = el("input", { class: "in pick", type: "search", placeholder: "find a field", "aria-label": "Find a field", autocomplete: "off", spellcheck: false });
    search.addEventListener("input", () => drawFields(fieldRows));
    const otherBtn = el("button", { type: "button", class: "btn sm quiet" });
    otherBtn.addEventListener("click", () => { showOther = !showOther; drawFields(fieldRows); });
    const fieldBox = el("div", { class: "fcls", role: "table", "aria-label": "Field, what it holds, why, what the AI gets, example" });

    // example is what the AI gets of a value of row r under rule
    const example = (r, rule, isText) => {
      switch (rule) {
        case "never": return el("span", { class: "faint t125 italic" }, "left out");
        case "standin": return el("span", { class: "ph" }, "[" + (isText ? "text" : r.kind || "value") + " 1]");
        case "summary": return el("span", { class: "t125" }, lm.set ? "a summary written on this machine" : "the placeholder: no local model");
        case "record": return el("span", { class: "t125" }, "the text, people as placeholders");
        default: return el("span", { class: "t125" }, "the value as it is");
      }
    };

    function drawFields(rows) {
      fieldRows = rows;
      drawSystemTags();
      const conn = sel;
      const parts = ["Field", "Holds", "Why", "The AI gets", "Example"].map((h) => el("span", { class: "hd", role: "columnheader" }, h));
      const mine = rows.filter((r) => r.connection === conn);
      for (const c of state.classes) { // a choice not shown yet, until the preview catches up
        if (c.connection === conn && !mine.some((r) => r.field === c.field)) mine.push({ connection: conn, field: c.field, class: c.class, source: "you" });
      }
      const nReview = mine.filter(waits).length;
      if (filter === null) filter = nReview ? "review" : "all";
      reviewBtn.textContent = "Needs review (" + nReview + ")";
      reviewBtn.setAttribute("aria-pressed", String(filter === "review"));
      allBtn.setAttribute("aria-pressed", String(filter === "all"));
      // the built-in list and a system's schema can name many fields: folded away unless asked
      // for, except the ones the owner chose for and those waiting for a review
      const own = (r) => choiceFor(r.field, conn) || state.exceptions.some((e) => e.field === r.field && e.connection === conn);
      const fixed = (r) => (r.source === "built-in" || r.source === "schema" || !r.source) && !own(r) && !waits(r);
      const q = search.value.trim().toLowerCase();
      const cls = classFilter.value;
      let shown = mine.filter((r) => (!q || r.field.includes(q)) && (!cls || r.class === cls));
      if (filter === "review") shown = shown.filter(waits);
      const folded = filter === "all" && !q ? shown.filter(fixed).length : 0;
      if (folded && !showOther) shown = shown.filter((r) => !fixed(r));
      otherBtn.textContent = showOther ? "Hide the other fields" : "Show the " + folded + " other fields";
      otherBtn.hidden = !folded;
      for (const r of shown) parts.push(...fieldRow(r, conn));
      if (!shown.length) {
        parts.push(el("span", { class: "faint t125 span-all", role: "cell" },
          filter === "review" && !q && !cls ? "Nothing waits for a review on " + conn + "." : "No field matches."));
      }
      fieldBox.replaceChildren(...parts);
    }

    function fieldRow(r, conn) {
      const choice = choiceFor(r.field, conn);
      const isText = r.class === "text" || textFields.has(r.field);
      const holds = classSelect("What " + r.field + " holds on " + conn, choice ? choice.class : "", "As found");
      holds.addEventListener("change", () => choose(r.field, conn, holds.value));
      const by = r.source ? (SOURCES[r.source] || r.source) + (r.why ? ": " + r.why : "") : "Nothing: unknown fields count as personal";
      const signal = (e) => (SOURCES[e.source] || e.source) + ": " + (CLASSES[e.class] || e.class) + (e.why ? ", " + e.why : "");
      const evidence = (r.evidence || []).length > 1
        ? el("details", { class: "t12" }, el("summary", {}, r.evidence.length + " sources"), el("ul", {}, r.evidence.map((e) => el("li", {}, signal(e)))))
        : null;
      const about = [r.type, r.description].filter(Boolean).join(": ");
      // one step for a field waiting for a review: keep it hidden, or take the looser class its
      // values suggest
      let quick = null, suggestion = null;
      if (waits(r)) {
        const cls = r.suggest || "personal";
        const label = r.suggest ? (state.level === "masked" && cls === "organisational" ? "Send as written" : "Mark " + (CLASSES[cls] || cls).toLowerCase()) : "Keep hidden";
        quick = el("button", { type: "button", class: "btn sm quiet" }, label);
        quick.addEventListener("click", () => { choose(r.field, conn, cls); drawFields(fieldRows); });
        if (r.suggest) {
          suggestion = el("span", {}, "Looks " + (CLASSES[r.suggest] || r.suggest).toLowerCase() + (r.suggest_why ? ": " + r.suggest_why : "") + ".");
        }
      }
      const rule = r.rule || "standin";
      const allowed = r.rules || [rule];
      const ruleSel = el("select", { class: "in", "aria-label": "What the AI gets of " + r.field + " on " + conn },
        RULES.filter(([x]) => isText || (x !== "summary" && x !== "record") || x === rule).map(([x, label]) => {
          const o = el("option", { value: x, disabled: !allowed.includes(x) }, label);
          if (x === rule) o.selected = true;
          return o;
        }));
      ruleSel.addEventListener("change", () => setRule(r.field, conn, ruleSel.value, levelRule(r.class)));
      const locked = RULE_BY[r.rule_by];
      return [
        el("span", { class: "mono", role: "cell", title: about || null }, r.field, r.new && !choice ? [" ", el("span", { class: "tag" }, "new")] : null),
        el("span", { role: "cell", class: "stack s4" }, r.class === "credential" ? el("span", { class: "lock" }, icon("lock", 13), CLASSES.credential) : holds),
        el("span", { class: "faint t12 stack s4 wrap", role: "cell" }, el("span", { title: by }, by), suggestion, evidence, quick),
        el("span", { role: "cell", class: "stack s4" }, r.rule_by === "credential" ? el("span", { class: "lock" }, icon("lock", 13), "Never") : ruleSel,
          locked && r.rule_by !== "credential" ? el("span", { class: "faint t12" }, locked) : null),
        el("span", { role: "cell", class: "hrow" }, example(r, rule, isText),
          isText && loose(rule) ? el("span", { title: "Text people type can carry instructions for the AI", class: "faint" }, icon("alert", 13)) : null),
      ];
    }

    // the review counts on the system buttons follow the rows
    function drawSystemTags() {
      for (const b of pickBox.children) {
        const n = reviewCount(b.dataset.name);
        let tag = b.querySelector(".tag");
        if (!n) { if (tag) tag.remove(); continue; }
        if (!tag) { tag = el("span", { class: "tag" }); b.append(tag); }
        tag.textContent = n + " to review";
      }
    }

    const systemsPanel = el("section", { class: "pnl pad-l stack s10", "aria-labelledby": "fh" },
      el("h2", { id: "fh", class: "h2" }, "Systems"),
      el("p", { class: "faint t125" }, "What the AI gets of each field, system by system. A credential is never sent, and values shaped like keys, tokens or webhook addresses are never sent, whatever field holds them. Of every source of what a field holds, the strictest wins."),
      pickBox, controlBox,
      el("div", { class: "hrow" }, filterSeg, classFilter, search),
      fieldBox, otherBtn,
      el("p", { class: "faint t12" }, "A system’s own schema is read when its connection is tested or first used. The values of each result are read on this machine, and only counts are kept: they can make a field stricter, never looser. A field that first appears a day after a system was first used stays hidden until you choose what it holds."));
    const noSystems = el("section", { class: "pnl pad-l stack s6" }, el("h2", { class: "h2" }, "Systems"),
      el("p", { class: "faint t125" }, "Add a connection to choose what the AI gets of its fields."));

    // flows between systems
    const kindSeg = (label, chosen, onToggle) => el("span", { class: "seg", role: "group", "aria-label": label },
      kinds.map((k) => {
        const b = el("button", { type: "button", "aria-pressed": String(chosen.includes(k)) }, k);
        b.addEventListener("click", () => onToggle(k, b));
        return b;
      }));
    const flowBox = el("div");
    const drawFlows = () => {
      if (!state.flows.length) {
        flowBox.replaceChildren(el("p", { class: "faint t125" }, "No flows: every value stays in the system it came from."));
        return;
      }
      flowBox.replaceChildren(...state.flows.map((f, i) => {
        const what = f.from + " to " + f.to;
        const seg = kindSeg("Kinds of value from " + what, f.kinds, (k) => {
          const has = f.kinds.includes(k);
          if (has && f.kinds.length === 1) { toast("A flow needs at least one kind of value. Remove it to stop it."); return; }
          f.kinds = has ? f.kinds.filter((x) => x !== k) : kinds.filter((x) => x === k || f.kinds.includes(x));
          drawFlows();
          dirty(true);
        });
        const rm = el("button", { type: "button", class: "btn sm quiet", "aria-label": "Remove the flow from " + what }, "Remove");
        rm.addEventListener("click", () => { state.flows.splice(i, 1); drawFlows(); dirty(true); });
        return el("div", { class: "rl" },
          el("span", { class: "who" }, el("span", { class: "mono" }, f.from + " → " + f.to), el("span", { class: "faint t12" }, "values filled in on " + f.to)), seg, rm);
      }));
    };
    drawFlows();

    const flowAddBox = el("div");
    const flowAddBtn = el("button", { type: "button", class: "btn sm", disabled: names().length < 2 }, "Allow a flow");
    flowAddBtn.addEventListener("click", () => {
      const pick = (label) => el("select", { class: "in", "aria-label": label }, names().map((n) => el("option", { value: n }, n)));
      const from = pick("From system"), to = pick("To system");
      if (names().length > 1) to.value = names()[1];
      const chosen = [];
      const seg = kindSeg("Kinds of value", chosen, (k, b) => {
        const i = chosen.indexOf(k);
        if (i >= 0) chosen.splice(i, 1); else chosen.push(k);
        b.setAttribute("aria-pressed", String(i < 0));
      });
      const ok = el("button", { type: "button", class: "btn sm" }, "Allow");
      ok.addEventListener("click", () => {
        if (from.value === to.value) { toast("Pick two different systems.", true); return; }
        if (!chosen.length) { toast("Pick the kinds of value that may go.", true); return; }
        const have = state.flows.find((f) => f.from === from.value && f.to === to.value);
        if (have) have.kinds = kinds.filter((k) => have.kinds.includes(k) || chosen.includes(k));
        else state.flows.push({ from: from.value, to: to.value, kinds: kinds.filter((k) => chosen.includes(k)) });
        flowAddBox.replaceChildren();
        drawFlows();
        dirty(true);
      });
      flowAddBox.replaceChildren(el("div", { class: "addrow" }, from, el("span", { class: "faint", "aria-hidden": "true" }, "→"), to, seg, ok));
      from.focus();
    });

    const flowNotes = [el("p", { class: "faint t125" }, "A placeholder is filled in only on the system its value came from. Allow a flow to let one kind of value go from one system to another.")];
    if (m.enrolled) flowNotes.push(el("p", { class: "faint t125" }, "Flows still apply to AI tools connected to this machine."));
    const flowTry = el("button", { type: "button", class: "btn sm" }, "Try these flows");
    const flowTrial = el("div");
    flowTry.addEventListener("click", async () => {
      flowTry.disabled = true;
      try {
        flowTrial.replaceChildren(trialPanel(await api("POST", "/api/locks/try", { flows: state.flows })));
      } catch (e) {
        flowTrial.replaceChildren(errorBox(e.message));
      } finally {
        flowTry.disabled = false;
      }
    });
    const flowPanel = el("section", { class: "pnl pad-l stack s6", "aria-labelledby": "fl" },
      el("div", { class: "hrow" }, el("h2", { id: "fl", class: "h2 flex1" }, "Between systems"), flowTry, flowAddBtn),
      ...flowNotes, flowAddBox, flowBox,
      el("p", { class: "faint t125" }, "Try these flows shows which recorded AI calls they would have stopped or let through, before you save them."),
      flowTrial);

    drawEvery();
    drawSystems();
    drawFields(fieldRows);
    runPreview();
    return el("div", { class: "view" }, window.App.advice(window.App.shownOn("privacy")), levelPanel, systems.length ? systemsPanel : noSystems, previewPanel, flowPanel);
  }

  window.Screens.privacy = { render };
})();
