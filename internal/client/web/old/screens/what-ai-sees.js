/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Privacy: a preset of what the AI may see for every system, then each system's own choice by
// kind of field with the reasons, its connector's controls and its fields one by one, a live
// preview on a record read from the system (or an invented one) and the flows between systems.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, trialPanel, logoMark, t, tn, tx, N_ } = window.App;

  const RULES = [["never", N_("Left out")], ["standin", N_("Hidden")], ["hints", N_("Hidden, with hints")], ["summary", N_("Summary")], ["record", N_("Names replaced")], ["real", N_("Shown")]];
  const RULE_RANK = { never: 0, standin: 1, hints: 2, summary: 3, record: 4, real: 5 };
  const RULE_HELP = {
    never: N_("Left out of what the AI gets."),
    standin: N_("Replaced by a stand-in such as [name 1]."),
    hints: N_("Replaced by a placeholder, with facts that name nobody: whether an email is at a public or throwaway mail provider, whether a login looks random."),
    summary: N_("A short summary written on this computer by a local model, names replaced."),
    record: N_("Shown, with the names the record holds replaced by placeholders."),
    real: N_("Shown as it is."),
  };
  // the kinds of field a preset decides, strictest first
  const RULED = ["personal", "identifier", "text", "organisational"];
  const FLOOR_PRESET = { layout: "hide-everything", masked: "hide-people", real: "show-everything" };
  const RULE_LABEL = Object.fromEntries(RULES);
  const TEXT_RULES = RULES.filter(([rule]) => rule !== "never" && rule !== "hints");
  // what the hints rule says about a value, in words
  const DOMAIN_WORDS = { public: N_("public mail: {domain}"), disposable: N_("throwaway mail: {domain}"), own: N_("own domain (.{tld})") };
  const LOOKS_WORDS = { random: N_("looks random"), word: N_("looks like a word"), "word and number": N_("word and number"), number: N_("only digits") };
  const NOTES = {
    layout: N_("The AI gets the count and the field names. It can still count, compare and plan, then act through incentru."),
    masked: N_("Long lists are sent compact: the count, the field names and the first 20 rows."),
    real: N_("Every value except secrets goes to the AI tool and to whichever model it uses."),
  };
  // why a field's rule is not the owner's to loosen on one system
  const RULE_BY = {
    "every-system": N_("set for every system"),
    class: N_("set for this kind of field"),
    floor: N_("this computer’s minimum"),
    credential: N_("passwords and keys are never sent"),
  };

  // what a field holds, strictest first, as the owner reads it
  const CLASSES = {
    credential: N_("Password or key"), personal: N_("About a person"), identifier: N_("Login or id"), text: N_("Text people wrote"), organisational: N_("Plain field"),
  };
  const SOURCES = { "built-in": N_("Built in"), connector: N_("Connector"), schema: N_("The system’s field list"), you: N_("You"), values: N_("Its values"), model: N_("Local model") };
  // the words shown for a rule, a kind of field and a source of what a field holds
  const ruleLabel = (rule) => t(RULE_LABEL[rule] || rule);
  const className = (cls) => t(CLASSES[cls] || cls);
  const sourceName = (src) => t(SOURCES[src] || src);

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
      state.classRules = (v.class_rules || []).map((r) => ({ class: r.class, rule: r.rule, connection: r.connection || "" }));
    };
    const PRESETS = m.presets || [];
    const CLASS_INFO = m.class_info || [];
    const presetTitle = (key) => (PRESETS.find((p) => p.key === key) || {}).title || key;
    // the rule a field of class cls gets from the level alone
    const levelRule = (cls) => (cls === "credential" ? "never" : state.level === "real" || (state.level === "masked" && cls === "organisational") ? "real" : "standin");
    // the rule a field of class cls gets on system conn ("" every system) before its own exceptions
    const classRuleOn = (cls, conn) => {
      if (cls === "credential") return "never";
      const own = conn && state.classRules.find((r) => r.class === cls && r.connection === conn);
      if (own) return own.rule;
      const every = state.classRules.find((r) => r.class === cls && !r.connection);
      return every ? every.rule : levelRule(cls);
    };
    // the preset system conn follows, or the nearest one, and whether it follows it exactly
    const presetOf = (conn) => {
      let best = null, bestN = RULED.length + 1;
      for (const p of PRESETS) {
        const n = RULED.filter((c) => classRuleOn(c, conn) !== p.rules[c]).length;
        if (n < bestN) { best = p; bestN = n; }
      }
      return [best ? best.key : "", bestN === 0];
    };
    // the loosest rule the owner's floor allows for class cls
    const floorRule = (cls) => (!m.floor || m.floor === "real" ? "real" : m.floor === "masked" && cls === "organisational" ? "real" : "standin");
    load(m);
    let sel = names().includes(arg) ? arg : names()[0] || "";
    const classNames = m.class_names && m.class_names.length ? m.class_names : Object.keys(CLASSES);
    const kinds = m.kinds || [];
    const textFields = new Set(m.text || []);
    // the caution shown when a free text reaches the AI as written
    const loose = (rule) => rule === "record" || rule === "real";
    const caution = () => el("p", { class: "note", role: "note" }, icon("alert", 13),
      t("Text people type can carry instructions for the AI. For text outsiders can write, such as tickets and comments, prefer a summary or keep it hidden."));
    const body = () => ({ level: state.level, plain: state.plain, exceptions: state.exceptions, flows: state.flows, classes: state.classes, class_rules: state.classRules });

    // header: Save and its state
    let isDirty = false;
    const saved = el("span", { class: "check", role: "status" }, icon("check", 13, 2), t("Saved"));
    const saveBtn = el("button", { type: "button", class: "btn pri", disabled: true }, t("Save"));
    ctx.header({ title: t("Privacy"), sub: t("Choose what your AI may see. incentru hides the rest on this computer before anything reaches it."), actions: [saved, saveBtn] });
    const dirty = (d) => {
      isDirty = d;
      saveBtn.disabled = !d;
      saved.replaceChildren(...(d ? [t("Not saved yet")] : [icon("check", 13, 2), t("Saved")]));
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

    // presets for every system
    const levelBox = el("div", { class: "hrow" });
    const mixNote = el("p", { class: "faint t125" });
    const setEvery = (p) => {
      state.level = p.key === "hide-everything" ? "layout" : p.key === "show-everything" ? "real" : "masked";
      state.classRules = state.classRules.filter((r) => r.connection);
      for (const c of RULED) if (p.rules[c] !== levelRule(c)) state.classRules.push({ class: c, rule: p.rules[c], connection: "" });
    };
    const drawLevels = () => {
      const [now, exact] = presetOf("");
      levelBox.replaceChildren(...PRESETS.map((p) => {
        const b = el("button", { type: "button", class: "lv", "aria-pressed": String(exact && now === p.key), disabled: !p.allowed },
          el("span", { class: "t" }, p.title, p.key === "hide-people" ? el("span", { class: "tag" }, t("recommended")) : null),
          el("span", { class: "d" }, p.help));
        b.addEventListener("click", () => { setEvery(p); drawLevels(); drawPresetBox(); changed(); });
        return b;
      }));
      mixNote.hidden = exact;
      mixNote.textContent = exact ? "" : t("Your settings for every system are your own mix, closest to “{preset}”. Choose one above to start from it again.", { preset: presetTitle(now) });
    };
    drawLevels();

    const notes = [mixNote];
    if (m.floor) notes.push(el("p", { class: "faint t125" }, t("This computer allows nothing looser than “{preset}”: looser choices are turned off.", { preset: presetTitle(FLOOR_PRESET[m.floor]) })));
    if (m.enrolled) notes.push(el("p", { class: "faint t125" }, t("InCentru Cloud's settings take the place of these while incentru is running.")));

    // settings that apply to every system, such as the ones `incentru settings masking` sets: shown
    // until the owner moves them onto each system
    const everyBox = el("div", { class: "stack s6" });
    function drawEvery() {
      const exc = state.exceptions.filter((e) => !e.connection);
      const cls = state.classes.filter((c) => !c.connection);
      const n = exc.length + cls.length + state.plain.length;
      if (!n) { everyBox.replaceChildren(); return; }
      const items = [
        ...exc.map((e) => el("li", {}, ...tx("{field}: the AI gets “{rule}”", { field: el("span", { class: "mono" }, e.field), rule: ruleLabel(e.rule) }))),
        ...cls.map((c) => el("li", {}, ...tx("{field}: marked as “{kind}”", { field: el("span", { class: "mono" }, c.field), kind: className(c.class) }))),
        ...state.plain.map((f) => el("li", {}, ...tx("{field}: identifies nobody", { field: el("span", { class: "mono" }, f) }))),
      ];
      const move = el("button", { type: "button", class: "btn sm", disabled: isDirty || !systems.length,
        title: isDirty ? t("Save or undo your changes first") : null }, t("Move them into each system"));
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
          toast(t("Each system now has these settings as its own."));
        } catch (e) {
          toast(e.message, true);
          move.disabled = false;
        }
      });
      everyBox.replaceChildren(
        el("p", { class: "t125" }, tn(n, "{n} setting applies to every system. They keep applying, on top of each system’s own choices.", "{n} settings apply to every system. They keep applying, on top of each system’s own choices.")),
        el("ul", { class: "t125" }, items),
        el("div", { class: "hrow" }, move, el("span", { class: "faint t12" }, t("Each system gets the same choice; a field never goes out more openly. A system added afterwards starts from the settings for every system."))));
    }

    const levelPanel = el("section", { class: "pnl pad-l stack s14", "aria-labelledby": "lvl" },
      el("h2", { id: "lvl", class: "h2" }, t("For every system")), levelBox, ...notes, everyBox);

    // preview
    const cmp = el("div", { class: "cmp", role: "table", "aria-label": t("Field, value on this computer, value the AI gets") });
    const noteP = el("p", { class: "faint t125 mt4" });
    let previewTimer = null, previewSeq = 0;
    const text = (v) => (typeof v === "string" ? v : JSON.stringify(v));
    // what the AI gets of one value: a placeholder, a held-back text, or the value
    const cellFor = (out) => {
      if (out === undefined || out === null) return el("span", { class: "faint t125 italic" }, t("left out"));
      if (typeof out === "string" && /^\[[^\]]*\]$/.test(out)) return el("span", { class: "ph" }, out);
      if (out && typeof out === "object" && typeof out.untrusted_text === "string") {
        return el("span", {}, el("span", { class: "mono" }, out.untrusted_text), " ", el("span", { class: "faint t12" }, t("marked as data")));
      }
      if (out && typeof out === "object" && typeof out.value === "string" && /^\[[^\]]*\]$/.test(out.value)) {
        const facts = [
          DOMAIN_WORDS[out.domain_type] && (out.domain || out.top_level) ? t(DOMAIN_WORDS[out.domain_type], { domain: out.domain, tld: out.top_level }) : null,
          LOOKS_WORDS[out.looks] ? t(LOOKS_WORDS[out.looks]) : null,
          typeof out.characters === "number" ? tn(out.characters, "{n} character", "{n} characters") : null,
        ].filter(Boolean).join(", ");
        return el("span", {}, el("span", { class: "ph" }, out.value), " ", el("span", { class: "faint t12" }, facts));
      }
      if (out && typeof out === "object" && typeof out.text === "string") {
        const facts = [tn(out.characters, "{n} character", "{n} characters"), out.language].filter(Boolean).join(", ");
        const held = el("span", {}, el("span", { class: "ph" }, out.text), " ", el("span", { class: "faint t12" }, facts));
        return out.summary ? el("span", { class: "stack s4" }, held, summaryFor(out.summary)) : held;
      }
      return el("span", { class: "mono" }, text(out));
    };
    // a local model's summary of a free text, as the AI gets it
    const summaryFor = (sum) => el("span", { class: "stack s4" },
      sum.intent ? el("span", {}, sum.intent) : null,
      (sum.facts || []).length ? el("ul", { class: "t125 mt4" }, sum.facts.map((f) => el("li", {}, f))) : null,
      (sum.concerns || []).length ? el("span", { class: "faint t12" }, t("About: {topics}", { topics: sum.concerns.join(", ") })) : null);
    // setRule gives field one rule on system conn; the rule its kind of field gives it already
    // removes the system's exception
    const setRule = (field, conn, rule, byLevel) => {
      state.exceptions = state.exceptions.filter((e) => e.field !== field || e.connection !== conn);
      if (rule !== byLevel) state.exceptions.push({ field, rule, connection: conn });
      changed();
    };
    const textBox = el("div", { class: "stack s6 mt8" });
    const drawTexts = (texts) => {
      if (!texts.length) { textBox.replaceChildren(); return; }
      textBox.replaceChildren(el("h3", { class: "h2" }, t("Free text")), ...texts.map((tf) => {
        const seg = el("span", { class: "seg", role: "group", "aria-label": t("What the AI gets of {field}", { field: tf.field }) },
          TEXT_RULES.map(([rule, label]) => {
            const b = el("button", { type: "button", "aria-pressed": String(tf.in_force === rule), disabled: tf.choices[rule] === null || !sel }, t(label));
            b.addEventListener("click", () => setRule(tf.field, sel, rule, levelRule("text")));
            return b;
          }));
        const choice = (rule) => {
          if (tf.choices[rule] === null) return el("span", { class: "faint t125" }, t("Turned off by this computer’s minimum or a setting for every system"));
          if (rule === "summary" && !lm.set) return el("span", { role: "note" }, cellFor(tf.choices[rule]), el("span", { class: "faint t12" }, " " + t("No local model on this computer: Summary sends the placeholder.")));
          return el("span", { role: "note" }, cellFor(tf.choices[rule]));
        };
        const rows = TEXT_RULES.map(([rule, label]) => el("div", { class: "rl" },
          el("span", { class: "who" }, el("span", {}, t(label)), tf.in_force === rule ? [" ", el("span", { class: "tag" }, t("in force"))] : null),
          choice(rule)));
        return el("div", { class: "stack s6" }, el("div", { class: "hrow" }, el("span", { class: "mono flex1" }, tf.field), seg), ...rows,
          loose(tf.in_force) ? caution() : null);
      }), el("p", { class: "faint t125" }, t("Names replaced swaps the people this record holds (requester, assignee, the person’s own name) for placeholders; anyone else the text names is sent as written.") + " " +
        t("Summary: a model on this computer reads the text and the AI gets its short summary with values as placeholders; a summary can be wrong or leave things out.")));
    };

    // the local model that writes summaries: set up with an app on this computer, or any server
    const modelBox = el("div", { class: "pnl pad-l stack s6 mt8", id: "local-model" });
    let setup; // GET /api/local-model/setup: undefined until it answers, null when it failed
    let timer = null;
    const gb = (bytes) => (bytes / 1e9).toFixed(1);
    const loadSetup = async () => {
      try { setup = await api("GET", "/api/local-model/setup"); } catch (e) { setup = null; }
    };
    const running = () => setup && setup.job && (setup.job.phase === "download" || setup.job.phase === "test");
    const watch = () => {
      if (timer) return;
      timer = setInterval(async () => {
        if (!ctx.current() || !modelBox.isConnected) { clearInterval(timer); timer = null; return; }
        await loadSetup();
        if (!running()) {
          clearInterval(timer); timer = null;
          lm = setup ? setup.model : lm;
          if (setup && setup.job && setup.job.phase === "done") schedulePreview();
        }
        drawModel(null);
      }, 1000);
    };
    const start = async (app, choice, btn) => {
      btn.disabled = true;
      try {
        setup = await api("POST", "/api/local-model/setup", { app, choice });
        drawModel(null);
        watch();
      } catch (e) {
        toast(e.message, true);
        btn.disabled = false;
      }
    };
    const manualForm = (tried) => {
      const url = el("input", { class: "in", id: "lm-url", value: lm.url || "", placeholder: t("the server’s base URL, often ending in /v1"), autocomplete: "off", spellcheck: false });
      const model = el("input", { class: "in", id: "lm-model", value: lm.model || "", placeholder: t("the model’s name"), autocomplete: "off", spellcheck: false });
      const key = el("input", { class: "in", id: "lm-key", type: "password", autocomplete: "new-password", placeholder: lm.has_key ? t("Kept") : t("None") });
      const save = el("button", { type: "button", class: "btn" }, t("Try and save"));
      save.addEventListener("click", async () => {
        save.disabled = true;
        try {
          lm = await api("PUT", "/api/local-model", { url: url.value, model: model.value, key: key.value });
          await loadSetup();
          drawModel(lm.tried ? lm : null);
          schedulePreview();
        } catch (e) {
          toast(e.message, true);
          save.disabled = false;
        }
      });
      return el("details", { class: "adv", open: !!tried }, el("summary", {}, t("Use another model server")),
        el("div", { class: "stack s6 mt8" },
          el("p", { class: "faint t125" }, t("Any OpenAI-compatible server on this computer or the local network, such as a small model on Ollama or the llama.cpp server. Saving tries it on an invented text first.")),
          el("div", { class: "fl" }, el("label", { for: "lm-url" }, t("Server URL")), url),
          el("div", { class: "fl" }, el("label", { for: "lm-model" }, t("Model")), model),
          el("div", { class: "fl" }, el("label", { for: "lm-key" }, t("API key (optional)")), key),
          el("div", { class: "hrow" }, save)));
    };
    const triedView = (tried) => tried ? [el("div", { class: "cols" },
      el("div", { class: "stack s4" }, el("span", { class: "faint t12" }, t("Original text")), el("span", { class: "mute t125" }, tried.sample)),
      el("div", { class: "stack s4" }, el("span", { class: "faint t12" }, t("Summary the AI gets")), cellFor(tried.tried))),
      tried.took_ms ? el("p", { class: "faint t12" }, t("Took {seconds} s.", { seconds: (tried.took_ms / 1000).toFixed(1) })) : null] : [];
    const drawModel = (tried) => {
      const job = setup && setup.job;
      const apps = (setup && setup.apps) || [];
      const app = apps.find((a) => a.running);
      const choices = (setup && setup.choices) || [];
      const parts = [el("h3", { class: "h2" }, t("Summaries written on this computer")),
        el("p", { class: "faint t125" }, t("A small AI model on this computer reads long texts, such as tickets and messages, and gives your AI a short summary without the names in them; the texts never leave this computer."))];
      if (running()) {
        const cancel = el("button", { type: "button", class: "btn fit" }, t("Cancel"));
        cancel.addEventListener("click", async () => {
          cancel.disabled = true;
          try { setup = await api("DELETE", "/api/local-model/setup"); } catch (e) { toast(e.message, true); }
          drawModel(null);
        });
        if (job.phase === "download") {
          parts.push(el("progress", { class: "lm-bar", max: job.total || 1, value: job.done || 0, "aria-label": t("Download") }),
            el("p", { "aria-live": "polite" }, job.total ? t("Downloading {model}: {done} of {total} GB", { model: job.name, done: gb(job.done), total: gb(job.total) })
              : t("Starting the download of {model}…", { model: job.name })));
        } else {
          parts.push(el("progress", { class: "lm-bar", "aria-label": t("Trying the model") }),
            el("p", { "aria-live": "polite" }, t("Trying {model} on an invented text… The first time can take a minute.", { model: job.name })));
        }
        if (job.phase === "download") parts.push(el("div", { class: "hrow" }, cancel));
      } else if (lm.set) {
        const off = el("button", { type: "button", class: "btn fit" }, t("Turn off"));
        off.addEventListener("click", async () => {
          off.disabled = true;
          try {
            lm = await api("PUT", "/api/local-model", { off: true });
            await loadSetup();
            drawModel(null);
            schedulePreview();
          } catch (e) {
            toast(e.message, true);
            off.disabled = false;
          }
        });
        if (setup && setup.summaries) parts.push(el("p", {}, t("Summaries are on. {model} writes them on this computer.", { model: lm.model })));
        parts.push(el("p", { class: "faint t125" }, t("Summaries are written by {model} at {url}. incentru uses it from its next start.", { model: lm.model, url: lm.url })));
        if (job && job.phase === "done" && job.note) parts.push(el("p", { role: "note" }, job.note));
        const shown = tried || (job && job.phase === "done" && job.tried ? job : null);
        parts.push(...triedView(shown), el("div", { class: "hrow" }, off), manualForm(tried));
      } else if (!app) {
        const again = el("button", { type: "button", class: "btn fit" }, t("Check again"));
        again.addEventListener("click", async () => { again.disabled = true; await loadSetup(); drawModel(null); });
        const ollama = apps.find((a) => a.id === "ollama");
        parts.push(el("p", {}, t("To write summaries, this computer needs a free app that runs AI models. Install Ollama, open it, then check again.")),
          el("div", { class: "hrow" }, ollama && ollama.download ? el("a", { class: "btn pri fit", href: ollama.download, target: "_blank", rel: "noopener" }, t("Get Ollama")) : null, again),
          el("p", { class: "faint t12" }, t("Using LM Studio? Turn on its local server, then check again.")), manualForm(tried));
      } else {
        let picked = (choices.find((c) => c.recommended) || choices[0] || {}).id;
        const has = (c) => (c.installed || []).includes(app.id);
        const go = el("button", { type: "button", class: "btn pri fit" });
        const label = () => {
          const c = choices.find((x) => x.id === picked);
          go.textContent = c && has(c) ? t("Turn on summaries") : t("Download and turn on summaries");
        };
        label();
        go.addEventListener("click", () => start(app.id, picked, go));
        const rec = choices.find((c) => c.recommended) || choices[0];
        const memory = setup.memory_gb ? Math.round(setup.memory_gb) : 0;
        if (job && job.phase === "failed") parts.push(el("p", { role: "alert" }, job.problem));
        parts.push(el("p", {}, rec && has(rec)
          ? t("{app} is on this computer and already has {model}.", { app: app.name, model: rec.name })
          : memory ? t("{app} is on this computer. We suggest {model} (about {size} GB to download), which suits this computer’s {memory} GB of memory.", { app: app.name, model: rec.name, size: rec.size_gb, memory })
          : t("{app} is on this computer. We suggest {model} (about {size} GB to download).", { app: app.name, model: rec.name, size: rec.size_gb })));
        const radios = choices.map((c) => {
          const r = el("input", { type: "radio", name: "lm-choice", id: "lm-choice-" + c.id, value: c.id, checked: c.id === picked });
          r.addEventListener("change", () => { picked = c.id; label(); });
          return el("label", { class: "hrow", for: "lm-choice-" + c.id }, r,
            el("span", {}, c.name, " ", el("span", { class: "faint t12" }, has(c) ? t("already on this computer") : t("about {size} GB", { size: c.size_gb }))));
        });
        parts.push(el("div", { class: "hrow" }, go),
          el("details", { class: "adv" }, el("summary", {}, t("Choose another model")),
            el("div", { class: "stack s4 mt8", role: "radiogroup", "aria-label": t("Model") }, ...radios,
              el("p", { class: "faint t12" }, t("A bigger model writes better summaries, but more slowly.")))),
          manualForm(tried));
      }
      modelBox.replaceChildren(...parts.filter(Boolean));
    };
    loadSetup().then(() => { lm = setup ? setup.model : lm; drawModel(null); if (running()) watch(); });
    drawModel(null);
    const drawPreview = (p) => {
      const parts = [el("div", { class: "tr", role: "row" },
        el("span", { class: "hd", role: "columnheader" }, t("Field")), el("span", { class: "hd", role: "columnheader" }, t("Stays on this computer")),
        el("span", { class: "hd", "aria-hidden": "true" }), el("span", { class: "hd", role: "columnheader" }, t("Your AI gets")))];
      for (const [field, src] of Object.entries(p.example || {})) {
        const cell = cellFor((p.masked || {})[field]);
        parts.push(el("div", { class: "tr", role: "row" }, el("span", { class: "mono", role: "cell" }, field), el("span", { class: "mono mute", role: "cell" }, text(src)),
          el("span", { class: "faint", "aria-hidden": "true" }, "→"), el("span", { role: "cell" }, cell)));
      }
      cmp.replaceChildren(...parts);
      drawTexts(p.texts || []);
      drawFields(p.fields || []);
      noteP.textContent = t(NOTES[state.level]);
    };
    const runPreview = async () => {
      const seq = ++previewSeq;
      try {
        const rec = shownRecord();
        const p = await api("POST", "/api/masking/preview", Object.assign(body(), { connection: sel }, rec ? { record: rec } : {}));
        if (seq === previewSeq) drawPreview(p);
      } catch (e) {
        if (seq === previewSeq) cmp.replaceChildren(errorBox(e.message));
      }
    };
    function schedulePreview() {
      clearTimeout(previewTimer);
      previewTimer = setTimeout(runPreview, 250);
    }

    // a few records read from the selected system, kept in this page only
    let sample = null, recordIdx = 0;
    const sampleBox = el("div", { class: "hrow" });
    const shownRecord = () => (sample && sample.system === sel && sample.records.length ? sample.records[recordIdx] : null);
    const recordLabel = (r, i) => {
      for (const k of ["name", "displayName", "cn", "title", "subject", "email", "mail", "uid", "id", "dn"]) {
        if (typeof r[k] === "string" || typeof r[k] === "number") return String(r[k]);
      }
      return t("Record {n}", { n: i + 1 });
    };
    const readSample = async (action, btn) => {
      if (btn) btn.disabled = true;
      try {
        const res = await api("POST", "/api/connections/" + encodeURIComponent(sel) + "/sample", { action: action || "" });
        sample = Object.assign(res, { system: sel });
        // start on the fullest record: it shows the most of what the AI would get
        recordIdx = 0;
        sample.records.forEach((r, i) => { if (Object.keys(r).length > Object.keys(sample.records[recordIdx]).length) recordIdx = i; });
      } catch (e) {
        sample = { system: sel, sources: [], records: [], problem: e.message };
      }
      drawSample();
      drawPreviewSub();
      schedulePreview();
    };
    function drawSample() {
      if (!sel) { sampleBox.replaceChildren(); return; }
      const mine = sample && sample.system === sel ? sample : null;
      const read = el("button", { type: "button", class: "btn sm" }, mine && mine.records.length ? t("Read again") : t("See it on one of your records"));
      read.addEventListener("click", () => readSample(mine ? mine.action : "", read));
      const parts = [read];
      if (mine && mine.sources.length > 1) {
        const src = el("select", { class: "in pick words", "aria-label": t("Read records with") }, mine.sources.map((x) => el("option", { value: x.action }, x.title)));
        src.value = mine.action || "";
        src.addEventListener("change", () => readSample(src.value, read));
        parts.push(src);
      }
      if (mine && mine.records.length) {
        const pick = el("select", { class: "in pick", "aria-label": t("Record") }, mine.records.map((r, i) => el("option", { value: String(i) }, recordLabel(r, i))));
        pick.value = String(recordIdx);
        pick.addEventListener("change", () => { recordIdx = Number(pick.value); schedulePreview(); });
        const back = el("button", { type: "button", class: "btn sm quiet" }, t("Use the invented example"));
        back.addEventListener("click", () => { sample = null; drawSample(); drawPreviewSub(); schedulePreview(); });
        parts.push(pick, back);
      }
      if (mine && mine.problem) parts.push(el("span", { class: "faint t12", role: "note" }, mine.problem));
      sampleBox.replaceChildren(...parts);
    }
    const previewSub = el("span", { class: "faint t12" });
    const drawPreviewSub = () => {
      previewSub.textContent = shownRecord()
        ? t("A record read from {system} just now. It stays in this page and is not stored.", { system: sel })
        : sel ? t("An invented example, not your data, as if it came from {system}", { system: sel }) : t("An invented example, not your data");
    };
    drawPreviewSub();
    const previewPanel = el("section", { class: "pnl pad-l stack", "aria-labelledby": "pv" },
      el("div", { class: "hrow base" }, el("h2", { id: "pv", class: "h2" }, t("What your AI gets")), previewSub),
      sampleBox, cmp, noteP, textBox, modelBox,
      el("p", { class: "faint t125 mt8" }, t("Placeholders stay the same for a whole chat, so the AI can say “disable [name 1]” and incentru puts the person’s actual name back before it acts, on the system the person came from.")));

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
        const o = el("option", { value: c }, className(c));
        if (c === value) o.selected = true;
        return o;
      }));

    const pickBox = el("div", { class: "hrow", role: "group", "aria-label": t("System") });
    const controlBox = el("div", { class: "stack s6" });
    function drawSystems() {
      if (!names().includes(sel)) sel = names()[0] || "";
      pickBox.replaceChildren(...systems.map((c) => {
        const n = reviewCount(c.name);
        const b = el("button", { type: "button", class: "btn sm sysb", "data-name": c.name, "aria-pressed": String(c.name === sel),
          title: c.connector_name || c.connector }, logoMark(c.logo, c.connector, "xs"), el("span", {}, c.name),
          n ? el("span", { class: "tag" }, t("{n} to review", { n })) : null);
        b.addEventListener("click", () => {
          sel = c.name;
          filter = null;
          history.replaceState(null, "", location.pathname + "#privacy/" + encodeURIComponent(sel));
          drawSystems();
          drawFields(fieldRows);
          drawSample();
          drawPreviewSub();
          schedulePreview();
        });
        return b;
      }));
      drawPresetBox();
      drawControls();
      fieldDetails.open = fieldDetails.open || reviewCount(sel) > 0 || sel === arg;
    }

    // what the AI may see from the selected system, by kind of field
    const presetBox = el("div", { class: "stack s6" });
    const SEG = { text: ["standin", "summary", "record", "real"], personal: ["standin", "hints", "real"], identifier: ["standin", "hints", "real"] };
    function drawPresetBox() {
      const sys = systems.find((c) => c.name === sel);
      if (!sys) { presetBox.replaceChildren(); return; }
      const own = state.classRules.some((r) => r.connection === sel);
      const [key, exact] = presetOf(sel);
      const [everyKey, everyExact] = presetOf("");
      const rec = sys.recommended;
      const who = sys.connector_name || sys.connector;
      const select = el("select", { class: "in pick words", "aria-label": t("What the AI may see from {system}", { system: sel }) },
        el("option", { value: "" }, t("Same as every system ({preset})", { preset: everyExact ? presetTitle(everyKey) : t("your own mix") })),
        PRESETS.map((p) => el("option", { value: p.key, disabled: !p.allowed }, rec && rec.preset === p.key ? t("{preset} · recommended for {system}", { preset: p.title, system: who }) : p.title)),
        own && !exact ? el("option", { value: "mix" }, t("Your own mix, closest to {preset}", { preset: presetTitle(key) })) : null);
      select.value = !own ? "" : exact ? key : "mix";
      select.addEventListener("change", () => {
        state.classRules = state.classRules.filter((r) => r.connection !== sel);
        const p = PRESETS.find((x) => x.key === select.value);
        if (p) for (const c of RULED) state.classRules.push({ class: c, rule: p.rules[c], connection: sel });
        drawPresetBox();
        changed();
      });
      let recLine = null;
      if (rec) {
        const inForce = RULED.every((c) => classRuleOn(c, sel) === rec.rules[c]) &&
          rec.exceptions.every((e) => state.exceptions.some((x) => x.connection === sel && x.field === e.field && x.rule === e.rule));
        const use = el("button", { type: "button", class: "btn sm" }, t("Use the recommended settings"));
        use.addEventListener("click", () => {
          state.classRules = state.classRules.filter((r) => r.connection !== sel)
            .concat(rec.class_rules.map((r) => ({ class: r.class, rule: r.rule, connection: sel })));
          const fields = new Set(rec.exceptions.map((e) => e.field));
          state.exceptions = state.exceptions.filter((e) => e.connection !== sel || !fields.has(e.field))
            .concat(rec.exceptions.map((e) => ({ field: e.field, rule: e.rule, connection: sel })));
          drawPresetBox();
          drawControls();
          changed();
        });
        recLine = el("div", { class: "hrow" }, el("span", { class: "faint t12" }, inForce
          ? t("These are the settings recommended for {system}.", { system: who })
          : Object.keys(rec.why || {}).length
            ? t("Recommended for {system}: {preset}, with changes for this kind of system.", { system: who, preset: presetTitle(rec.preset) })
            : t("Recommended for {system}: {preset}.", { system: who, preset: presetTitle(rec.preset) })),
        inForce ? null : use);
      }
      const rows = RULED.map((cls) => {
        const info = CLASS_INFO.find((i) => i.class === cls) || { title: className(cls), why: "" };
        const rule = classRuleOn(cls, sel);
        const mine = state.classRules.find((r) => r.class === cls && r.connection === sel);
        const recommended = mine && rec && rec.rules[cls] === rule;
        let why = info.why;
        if (recommended && (rec.why || {})[cls]) why = t("{reason} Recommended for {system}.", { reason: rec.why[cls], system: who });
        else if (mine && !recommended && !exact) why = t("You changed this for {system}.", { system: sel });
        const opts = (SEG[cls] || ["standin", "real"]).slice();
        if (!opts.includes(rule)) opts.unshift(rule);
        const seg = el("span", { class: "seg", role: "group", "aria-label": t("{kind} on {system}", { kind: info.title, system: sel }) }, opts.map((r) => {
          const b = el("button", { type: "button", "aria-pressed": String(r === rule), disabled: RULE_RANK[r] > RULE_RANK[floorRule(cls)],
            title: t(RULE_HELP[r]) + (r === "summary" && !lm.set ? " " + t("There is no local model on this computer yet: until there is, the AI gets the placeholder.") : "") }, ruleLabel(r));
          b.addEventListener("click", () => {
            state.classRules = state.classRules.filter((x) => x.class !== cls || x.connection !== sel);
            state.classRules.push({ class: cls, rule: r, connection: sel });
            drawPresetBox();
            changed();
          });
          return b;
        }));
        return el("div", { class: "stack s4" },
          el("div", { class: "rl" }, el("span", { class: "who stack s4" }, el("span", {}, info.title), el("span", { class: "faint t12" }, why)), seg),
          cls === "text" && loose(rule) ? caution() : null);
      });
      const cred = CLASS_INFO.find((i) => i.class === "credential") || { title: t("Passwords and keys"), why: t("Never sent, whatever you choose.") };
      presetBox.replaceChildren(
        el("h3", { class: "h2" }, t("What the AI may see from {system}", { system: sel })),
        el("div", { class: "hrow" }, select), ...(recLine ? [recLine] : []), ...rows,
        el("div", { class: "rl" }, el("span", { class: "who stack s4" }, el("span", {}, cred.title), el("span", { class: "faint t12" }, cred.why)),
          el("span", { class: "lock" }, icon("lock", 13), t("Never sent"))));
    }

    // a connector module's controls: one rule for a group of the system's fields at once
    function drawControls() {
      const sys = systems.find((c) => c.name === sel);
      const controls = (sys && sys.controls) || [];
      if (!controls.length) { controlBox.replaceChildren(); return; }
      controlBox.replaceChildren(el("h3", { class: "h2" }, t("From the {connector} connector", { connector: sys.connector_name || sys.connector })),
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
            [...ctl.rules.map((r) => [r, ruleLabel(r)]), ["each", t("Each field")]].map(([rule, label]) => {
              const b = el("button", { type: "button", "aria-pressed": String(now === rule) }, label);
              b.addEventListener("click", () => pick(rule));
              return b;
            }));
          return el("div", { class: "stack s4" },
            el("div", { class: "rl" }, el("span", { class: "who stack s4" }, el("span", {}, ctl.title),
              el("span", { class: "faint t12" }, ctl.help || ctl.fields.join(", ")),
              ctl.default ? el("span", { class: "faint t12" }, t("Recommended: {rule}.", { rule: ruleLabel(ctl.default).toLowerCase() })) : null), seg),
            now === "mixed" ? el("span", { class: "faint t12" }, t("Its fields have different rules: see the table.")) : null,
            loose(now) ? caution() : null);
        }));
    }

    const reviewBtn = el("button", { type: "button" });
    const allBtn = el("button", { type: "button" }, t("All fields"));
    const filterSeg = el("span", { class: "seg", role: "group", "aria-label": t("Which fields") }, reviewBtn, allBtn);
    reviewBtn.addEventListener("click", () => { filter = "review"; drawFields(fieldRows); });
    allBtn.addEventListener("click", () => { filter = "all"; drawFields(fieldRows); });
    const classFilter = el("select", { class: "in pick", "aria-label": t("What it holds") }, el("option", { value: "" }, t("Any kind")),
      classNames.map((c) => el("option", { value: c }, className(c))));
    classFilter.addEventListener("change", () => drawFields(fieldRows));
    const search = el("input", { class: "in pick", type: "search", placeholder: t("find a field"), "aria-label": t("Find a field"), autocomplete: "off", spellcheck: false });
    search.addEventListener("input", () => drawFields(fieldRows));
    const otherBtn = el("button", { type: "button", class: "btn sm quiet" });
    otherBtn.addEventListener("click", () => { showOther = !showOther; drawFields(fieldRows); });
    const fieldBox = el("div", { class: "fcls", role: "table", "aria-label": t("Field, what it holds, why, what the AI gets, example") });

    // example is what the AI gets of a value of row r under rule
    const example = (r, rule, isText) => {
      switch (rule) {
        case "never": return el("span", { class: "faint t125 italic" }, t("left out"));
        case "standin": return el("span", { class: "ph" }, "[" + (isText ? "text" : r.kind || "value") + " 1]");
        case "hints": return isText ? example(r, "standin", isText)
          : el("span", {}, el("span", { class: "ph" }, "[" + (r.kind || "value") + " 1]"), " ",
            el("span", { class: "faint t12" }, r.kind === "email" ? t("public or throwaway mail, looks random") : t("looks random")));
        case "summary": return el("span", { class: "t125" }, lm.set ? t("a summary written on this computer") : t("the placeholder: no local model"));
        case "record": return el("span", { class: "t125" }, t("the text, people as placeholders"));
        default: return el("span", { class: "t125" }, t("the value as it is"));
      }
    };

    function drawFields(rows) {
      fieldRows = rows;
      drawSystemTags();
      const conn = sel;
      const parts = [el("div", { class: "tr", role: "row" }, [t("Field"), t("Holds"), t("Why"), t("The AI gets"), t("Example")].map((h) => el("span", { class: "hd", role: "columnheader" }, h)))];
      const mine = rows.filter((r) => r.connection === conn);
      for (const c of state.classes) { // a choice not shown yet, until the preview catches up
        if (c.connection === conn && !mine.some((r) => r.field === c.field)) mine.push({ connection: conn, field: c.field, class: c.class, source: "you" });
      }
      const nReview = mine.filter(waits).length;
      if (filter === null) filter = nReview ? "review" : "all";
      reviewBtn.textContent = t("Needs review ({n})", { n: nReview });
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
      otherBtn.textContent = showOther ? t("Hide the other fields") : tn(folded, "Show the {n} other field", "Show the {n} other fields");
      otherBtn.hidden = !folded;
      for (const r of shown) parts.push(el("div", { class: "tr", role: "row" }, fieldRow(r, conn)));
      if (!shown.length) {
        parts.push(el("div", { class: "tr", role: "row" }, el("span", { class: "faint t125 span-all", role: "cell" },
          filter === "review" && !q && !cls ? t("Nothing waits for a review on {system}.", { system: conn }) : t("No field matches."))));
      }
      fieldBox.replaceChildren(...parts);
    }

    function fieldRow(r, conn) {
      const choice = choiceFor(r.field, conn);
      const isText = r.class === "text" || textFields.has(r.field);
      const holds = classSelect(t("What {field} holds on {system}", { field: r.field, system: conn }), choice ? choice.class : "", t("As found"));
      holds.addEventListener("change", () => choose(r.field, conn, holds.value));
      const by = r.source ? (r.why ? t("{source}: {why}", { source: sourceName(r.source), why: r.why }) : sourceName(r.source)) : t("Nothing: a field nobody describes counts as about a person");
      const signal = (e) => e.why ? t("{source}: {kind}, {why}", { source: sourceName(e.source), kind: className(e.class), why: e.why }) : t("{source}: {kind}", { source: sourceName(e.source), kind: className(e.class) });
      const evidence = (r.evidence || []).length > 1
        ? el("details", { class: "t12" }, el("summary", {}, tn(r.evidence.length, "{n} source", "{n} sources")), el("ul", {}, r.evidence.map((e) => el("li", {}, signal(e)))))
        : null;
      const about = [r.type, r.description].filter(Boolean).join(": ");
      // one step for a field waiting for a review: keep it hidden, or take the looser class its
      // values suggest
      let quick = null, suggestion = null;
      if (waits(r)) {
        const cls = r.suggest || "personal";
        const label = r.suggest ? (state.level === "masked" && cls === "organisational" ? t("Send as written") : t("Mark as “{kind}”", { kind: className(cls) })) : t("Keep hidden");
        quick = el("button", { type: "button", class: "btn sm quiet" }, label);
        quick.addEventListener("click", () => { choose(r.field, conn, cls); drawFields(fieldRows); });
        if (r.suggest) {
          suggestion = el("span", {}, r.suggest_why ? t("Looks like “{kind}”: {why}.", { kind: className(r.suggest), why: r.suggest_why }) : t("Looks like “{kind}”.", { kind: className(r.suggest) }));
        }
      }
      const rule = r.rule || "standin";
      const allowed = r.rules || [rule];
      const ruleSel = el("select", { class: "in", "aria-label": t("What the AI gets of {field} on {system}", { field: r.field, system: conn }) },
        RULES.filter(([x]) => x === rule || (isText ? x !== "hints" : x !== "summary" && x !== "record") &&
          (x !== "hints" || r.class === "personal" || r.class === "identifier")).map(([x, label]) => {
          const o = el("option", { value: x, disabled: !allowed.includes(x) }, t(label));
          if (x === rule) o.selected = true;
          return o;
        }));
      ruleSel.addEventListener("change", () => setRule(r.field, conn, ruleSel.value, classRuleOn(r.class, conn)));
      const locked = RULE_BY[r.rule_by] && t(RULE_BY[r.rule_by]);
      return [
        el("span", { class: "mono", role: "cell", title: about || null }, r.field, r.new && !choice ? [" ", el("span", { class: "tag" }, t("new"))] : null),
        el("span", { role: "cell", class: "stack s4" }, r.class === "credential" ? el("span", { class: "lock" }, icon("lock", 13), className("credential")) : holds),
        el("span", { class: "faint t12 stack s4 wrap", role: "cell" }, el("span", { title: by }, by), suggestion, evidence, quick),
        el("span", { role: "cell", class: "stack s4" }, r.rule_by === "credential" ? el("span", { class: "lock" }, icon("lock", 13), t("Never")) : ruleSel,
          locked && r.rule_by !== "credential" ? el("span", { class: "faint t12" }, locked) : null),
        el("span", { role: "cell", class: "hrow" }, example(r, rule, isText),
          isText && loose(rule) ? el("span", { title: t("Text people type can carry instructions for the AI"), class: "faint" }, icon("alert", 13)) : null),
      ];
    }

    // the review counts on the system buttons follow the rows
    function drawSystemTags() {
      for (const b of pickBox.children) {
        const n = reviewCount(b.dataset.name);
        let tag = b.querySelector(".tag");
        if (!n) { if (tag) tag.remove(); continue; }
        if (!tag) { tag = el("span", { class: "tag" }); b.append(tag); }
        tag.textContent = t("{n} to review", { n });
      }
    }

    const fieldDetails = el("details", { class: "adv" }, el("summary", { class: "h2" }, t("Field by field")),
      el("div", { class: "stack s10 mt8" },
        el("p", { class: "faint t125" }, t("What the AI gets of each field of this system. A field’s own choice comes before the choice for its kind of field. Of every source of what a field holds, the strictest wins.")),
        el("div", { class: "hrow" }, filterSeg, classFilter, search),
        fieldBox, otherBtn,
        el("p", { class: "faint t12" }, t("A system’s own description of its fields is read when its connection is tested or first used. The values of each result are read on this computer, and only counts are kept: they can make a field stricter, never looser. A field that first appears a day after a system was first used stays hidden until you choose what it holds."))));
    const systemsPanel = el("section", { class: "pnl pad-l stack s10", "aria-labelledby": "fh" },
      el("h2", { id: "fh", class: "h2" }, t("Systems")),
      el("p", { class: "faint t125" }, t("Choose what the AI may see from each system. Passwords and keys are never sent, and neither are values shaped like keys, access codes or webhook addresses, whatever field holds them.")),
      pickBox, presetBox, controlBox, fieldDetails);
    const noSystems = el("section", { class: "pnl pad-l stack s6" }, el("h2", { class: "h2" }, t("Systems")),
      el("p", { class: "faint t125" }, t("Add a system to choose what the AI gets of its fields.")),
      window.App.guideLinks({ only: ["choose-what-your-ai-sees"] }));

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
        flowBox.replaceChildren(el("p", { class: "faint t125" }, t("No flows: every value stays in the system it came from.")));
        return;
      }
      flowBox.replaceChildren(...state.flows.map((f, i) => {
        const seg = kindSeg(t("Kinds of value from {from} to {to}", { from: f.from, to: f.to }), f.kinds, (k) => {
          const has = f.kinds.includes(k);
          if (has && f.kinds.length === 1) { toast(t("A flow needs at least one kind of value. Remove it to stop it.")); return; }
          f.kinds = has ? f.kinds.filter((x) => x !== k) : kinds.filter((x) => x === k || f.kinds.includes(x));
          drawFlows();
          dirty(true);
        });
        const rm = el("button", { type: "button", class: "btn sm quiet", "aria-label": t("Remove the flow from {from} to {to}", { from: f.from, to: f.to }) }, t("Remove"));
        rm.addEventListener("click", () => { state.flows.splice(i, 1); drawFlows(); dirty(true); });
        return el("div", { class: "rl" },
          el("span", { class: "who" }, el("span", { class: "mono" }, f.from + " → " + f.to), el("span", { class: "faint t12" }, t("values filled in on {system}", { system: f.to }))), seg, rm);
      }));
    };
    drawFlows();

    const flowAddBox = el("div");
    const flowAddBtn = el("button", { type: "button", class: "btn sm", disabled: names().length < 2 }, t("Allow a flow"));
    flowAddBtn.addEventListener("click", () => {
      const pick = (label) => el("select", { class: "in", "aria-label": label }, names().map((n) => el("option", { value: n }, n)));
      const from = pick(t("From system")), to = pick(t("To system"));
      if (names().length > 1) to.value = names()[1];
      const chosen = [];
      const seg = kindSeg(t("Kinds of value"), chosen, (k, b) => {
        const i = chosen.indexOf(k);
        if (i >= 0) chosen.splice(i, 1); else chosen.push(k);
        b.setAttribute("aria-pressed", String(i < 0));
      });
      const ok = el("button", { type: "button", class: "btn sm" }, t("Allow"));
      ok.addEventListener("click", () => {
        if (from.value === to.value) { toast(t("Pick two different systems."), true); return; }
        if (!chosen.length) { toast(t("Pick the kinds of value that may go."), true); return; }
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

    const flowNotes = [el("p", { class: "faint t125" }, t("A placeholder is filled in only on the system its value came from. Allow a flow to let one kind of value go from one system to another."))];
    if (m.enrolled) flowNotes.push(el("p", { class: "faint t125" }, t("Flows still apply to AI tools connected to this computer.")));
    const flowTry = el("button", { type: "button", class: "btn sm" }, t("Try these flows"));
    const flowTrial = el("div", { role: "status" });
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
      el("div", { class: "hrow" }, el("h2", { id: "fl", class: "h2 flex1" }, t("Between systems")), flowTry, flowAddBtn),
      ...flowNotes, flowAddBox, flowBox,
      el("p", { class: "faint t125" }, t("Try these flows shows which recorded AI requests they would have stopped or let through, before you save them.")),
      flowTrial);

    drawEvery();
    drawSystems();
    drawSample();
    drawFields(fieldRows);
    runPreview();
    return el("div", { class: "stack" }, window.App.advice(window.App.shownOn("privacy")), levelPanel, systems.length ? systemsPanel : noSystems, previewPanel, flowPanel);
  }

  window.Screens.privacy = { render };
})();
