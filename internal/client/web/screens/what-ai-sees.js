/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// What AI sees: the masking level, plain fields, exceptions, the flows between systems and a live
// preview on an invented record.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, trialPanel } = window.App;

  const ORDER = ["layout", "masked", "real"]; // strictest to loosest
  const LEVELS = [
    ["layout", "Hide everything", "The AI sees field names and how many records there are. No values at all."],
    ["masked", "Hide values, keep plain fields", "Names, emails and ids become placeholders and free text is held back. Plain fields such as status and counts are sent."],
    ["real", "Send real values", "The AI sees the data as it is. Passwords and keys are still never sent."],
  ];
  const RULES = [["never", "Never"], ["standin", "Placeholder"], ["summary", "Summary"], ["record", "Names hidden"], ["real", "Real"]];
  const TEXT_RULES = RULES.filter(([rule]) => rule !== "never");
  const NOTES = {
    layout: "The AI gets the count and the field names. It can still count, compare and plan, then act through incentru.",
    masked: "Long lists are sent compact: the count, the field names and the first 20 rows.",
    real: "Every value except secrets goes to the AI tool and to whichever model it uses.",
  };

  // what a field holds, strictest first, as the owner reads it
  const CLASSES = {
    credential: "Credential", personal: "Personal", identifier: "Identifier", text: "Free text", organisational: "Organisational",
  };
  const SOURCES = { "built-in": "Built in", connector: "Connector", schema: "System schema", you: "You", values: "Its values", model: "Local model" };

  const splitList = (s) => s.split(",").map((x) => x.trim()).filter(Boolean);

  async function render(arg, ctx) {
    const [m, conns, lm0] = await Promise.all([api("GET", "/api/masking"), api("GET", "/api/connections"), api("GET", "/api/local-model")]);
    let lm = lm0 || { set: false };
    const names = (conns || []).map((c) => c.name);
    const state = {
      level: m.level,
      plain: (m.plain || []).slice(),
      exceptions: (m.exceptions || []).map((e) => ({ field: e.field, rule: e.rule, connection: e.connection || "" })),
      flows: (m.flows || []).map((f) => ({ from: f.from, to: f.to, kinds: (f.kinds || []).slice() })),
      classes: (m.classes || []).map((c) => ({ field: c.field, class: c.class, connection: c.connection || "" })),
    };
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
    if (m.enrolled) notes.push(el("p", { class: "faint t125" }, "InCentru Cloud's settings take the place of these while the node runs."));

    const levelPanel = el("section", { class: "pnl pad-l stack s14", "aria-labelledby": "lvl" },
      el("h2", { id: "lvl", class: "h2" }, "For every system"), levelBox, ...notes);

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
    // the rule a field gets from the level alone
    const levelRule = (field) => (state.level === "real" || (state.level === "masked" && state.plain.includes(field)) ? "real" : "standin");
    const textBox = el("div", { class: "stack s6 mt8" });
    const drawTexts = (texts) => {
      if (!texts.length) { textBox.replaceChildren(); return; }
      textBox.replaceChildren(el("h3", { class: "h2" }, "Free text"), ...texts.map((t) => {
        const seg = el("span", { class: "seg", role: "group", "aria-label": "What the AI gets of " + t.field },
          TEXT_RULES.map(([rule, label]) => {
            const b = el("button", { type: "button", "aria-pressed": String(t.in_force === rule), disabled: t.choices[rule] === null }, label);
            b.addEventListener("click", () => {
              state.exceptions = state.exceptions.filter((e) => e.field !== t.field || e.connection);
              if (rule !== levelRule(t.field)) state.exceptions.push({ field: t.field, rule, connection: "" });
              drawExc();
              changed();
            });
            return b;
          }));
        const choice = (rule) => {
          if (t.choices[rule] === null) return el("span", { class: "faint t125" }, "Turned off by this machine’s minimum");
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
      cmp, noteP, textBox);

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
        const row = el("div", { class: "rl" },
          el("span", { class: "who" }, el("span", { class: "mono" }, e.field), el("span", { class: "faint t12" }, e.connection || "every system")), seg, rm);
        return textFields.has(e.field.toLowerCase()) && loose(e.rule) ? el("div", { class: "stack s4" }, row, caution()) : row;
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
      el("p", { class: "faint t125 mt8" }, "Placeholders stay the same for a whole chat, so the AI can say “disable [name 1]” and incentru puts the real person back before it acts, on the system the person came from."));

    // what fields hold, per system
    let fieldRows = m.fields || [];
    const classPick = el("select", { class: "in pick", "aria-label": "System" }, names.map((n) => el("option", { value: n }, n)));
    let showBuiltIn = false;
    const builtInBtn = el("button", { type: "button", class: "btn sm quiet" });
    builtInBtn.addEventListener("click", () => { showBuiltIn = !showBuiltIn; drawFields(fieldRows); });
    const newCount = el("span", { class: "tag", hidden: true });
    const findField = el("input", { class: "in pick", type: "search", placeholder: "find a field", "aria-label": "Find a field", autocomplete: "off", spellcheck: false });
    findField.addEventListener("input", () => drawFields(fieldRows));
    const fieldBox = el("div", { class: "fcls", role: "table", "aria-label": "Field, what it holds, decided by, your choice" });
    const choiceFor = (field, conn) => state.classes.find((c) => c.field === field && c.connection === conn);
    const choose = (field, conn, cls) => {
      state.classes = state.classes.filter((c) => c.field !== field || c.connection !== conn);
      if (cls) state.classes.push({ field, class: cls, connection: conn });
      changed();
    };
    const classSelect = (label, value, first) => el("select", { class: "in", "aria-label": label },
      el("option", { value: "" }, first), classNames.map((c) => {
        const o = el("option", { value: c }, CLASSES[c] || c);
        if (c === value) o.selected = true;
        return o;
      }));
    function drawFields(rows) {
      fieldRows = rows;
      const conn = classPick.value;
      const parts = [
        el("span", { class: "hd", role: "columnheader" }, "Field"), el("span", { class: "hd", role: "columnheader" }, "Holds"),
        el("span", { class: "hd", role: "columnheader" }, "Decided by"), el("span", { class: "hd", role: "columnheader" }, "Your choice"),
      ];
      const mine = rows.filter((r) => r.connection === conn);
      for (const c of state.classes) { // a choice not shown yet, until the preview catches up
        if (c.connection === conn && !mine.some((r) => r.field === c.field)) mine.push({ field: c.field, class: c.class, source: "you" });
      }
      // the built-in list and a system's schema can name many fields: folded away unless asked
      // for, except the new ones and those with a suggestion, which wait for a review
      const review = (r) => (r.new || r.suggest) && !choiceFor(r.field, conn);
      const fixed = (r) => (r.source === "built-in" || r.source === "schema" || !r.source) && !choiceFor(r.field, conn) && !review(r);
      const folded = mine.filter(fixed).length;
      builtInBtn.textContent = showBuiltIn ? "Hide the other fields" : "Show the " + folded + " other fields";
      builtInBtn.hidden = !folded;
      const waiting = mine.filter((r) => r.new && !choiceFor(r.field, conn)).length;
      newCount.textContent = waiting + " new";
      newCount.hidden = !waiting;
      const q = findField.value.trim().toLowerCase();
      for (const r of mine.filter((r) => (q ? r.field.includes(q) : showBuiltIn || !fixed(r)))) {
        const own = choiceFor(r.field, conn);
        const sel = classSelect("What " + r.field + " holds on " + conn, own ? own.class : "", "As found");
        sel.addEventListener("change", () => choose(r.field, conn, sel.value));
        const by = r.source ? (SOURCES[r.source] || r.source) + (r.why ? ": " + r.why : "") : "Nothing: unknown fields count as personal";
        const signal = (e) => (SOURCES[e.source] || e.source) + ": " + (CLASSES[e.class] || e.class) + (e.why ? ", " + e.why : "");
        const evidence = (r.evidence || []).length > 1
          ? el("details", { class: "t12" }, el("summary", {}, r.evidence.length + " sources"), el("ul", {}, r.evidence.map((e) => el("li", {}, signal(e)))))
          : null;
        const about = [r.type, r.description].filter(Boolean).join(": ");
        // one step for a field waiting for a review: keep it hidden, or take the looser class
        // its values suggest
        let quick = null;
        if (!own && (r.new || r.suggest)) {
          const cls = r.suggest || "personal";
          quick = el("button", { type: "button", class: "btn sm quiet" }, r.suggest ? "Make it " + (CLASSES[cls] || cls).toLowerCase() : "Keep hidden");
          quick.addEventListener("click", () => { choose(r.field, conn, cls); drawFields(fieldRows); });
        }
        parts.push(el("span", { class: "mono", role: "cell", title: about || null }, r.field,
            r.new && !own ? [" ", el("span", { class: "tag" }, "new")] : null),
          el("span", { role: "cell" }, r.class === "credential" ? el("span", { class: "lock" }, icon("lock", 13), CLASSES.credential) : CLASSES[r.class] || r.class),
          el("span", { class: "faint t12 stack s4", role: "cell", title: by }, el("span", {}, by),
            r.suggest && !own ? el("span", {}, "Its values suggest " + (CLASSES[r.suggest] || r.suggest).toLowerCase() + ": a few values repeat across many records") : null,
            evidence),
          el("span", { role: "cell", class: "hrow" }, sel, quick));
      }
      fieldBox.replaceChildren(...parts);
    }
    classPick.addEventListener("change", () => drawFields(fieldRows));
    const fieldName = el("input", { class: "in", placeholder: "field name", "aria-label": "Field name", autocomplete: "off", spellcheck: false });
    const fieldClass = classSelect("What it holds", "", "Choose what it holds");
    const fieldAdd = el("button", { type: "button", class: "btn sm" }, "Add");
    fieldAdd.addEventListener("click", () => {
      const f = fieldName.value.trim().toLowerCase();
      if (!f) { fieldName.focus(); return; }
      if (!fieldClass.value) { fieldClass.focus(); return; }
      choose(f, classPick.value, fieldClass.value);
      fieldName.value = "";
      fieldClass.value = "";
      drawFields(fieldRows);
    });
    const classPanel = el("section", { class: "pnl pad-l stack s6", "aria-labelledby": "fh" },
      el("div", { class: "hrow" }, el("h2", { id: "fh", class: "h2 flex1" }, "What fields hold ", newCount), names.length ? findField : null, names.length ? classPick : null),
      el("p", { class: "faint t125" }, "A credential is never sent. Only the built-in list or your choice makes a field plain, sent as it is at Hide values. Of every source, the strictest wins. Values shaped like keys, tokens or webhook addresses are never sent, whatever field holds them."),
      names.length ? fieldBox : el("p", { class: "faint t125" }, "Add a connection to see what its fields hold."),
      names.length ? el("div", { class: "addrow" }, fieldName, fieldClass, fieldAdd) : null,
      names.length ? builtInBtn : null,
      el("p", { class: "faint t12" }, "A system’s own schema is read when its connection is tested or first used. The values of each result are read on this machine, and only counts are kept: they can make a field stricter, never looser. A field that first appears a day after a system was first used stays hidden until you choose what it holds."));
    if (names.length) drawFields(fieldRows);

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
    const flowAddBtn = el("button", { type: "button", class: "btn sm", disabled: names.length < 2 }, "Allow a flow");
    flowAddBtn.addEventListener("click", () => {
      const pick = (label) => el("select", { class: "in", "aria-label": label }, names.map((n) => el("option", { value: n }, n)));
      const from = pick("From system"), to = pick("To system");
      if (names.length > 1) to.value = names[1];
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

    runPreview();
    return el("div", { class: "view" }, levelPanel, el("div", { class: "cols stretch" }, previewPanel, exPanel), classPanel, flowPanel);
  }

  window.Screens["what-ai-sees"] = { render };
})();
