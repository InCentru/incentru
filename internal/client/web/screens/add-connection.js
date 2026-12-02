/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// The "Add a connection" dialog: pick a system, fill in its fields, test the draft, save.
(function () {
  "use strict";
  const { el, icon, api, errorBox, initials, parsePlain, toast } = window.App;

  // open shows the dialog. onSaved(connection) runs after the connection is saved.
  async function open(onSaved) {
    let connectors;
    try {
      connectors = (await api("GET", "/api/connectors")) || [];
    } catch (e) {
      toast(e.message, true);
      return;
    }
    if (connectors.length === 0) { toast("No systems are available to connect.", true); return; }

    let chosen = connectors[0];
    const inputs = new Map(); // field name -> {input, secret}
    const sysBox = el("div", { class: "sys" });
    const nameInput = el("input", { class: "in", id: "ac-name", placeholder: "my-connection", autocomplete: "off", autocapitalize: "off", spellcheck: false });
    const fieldsBox = el("div", { class: "fgrid" });
    const result = el("div", { class: "testbox", "aria-live": "polite" });
    const cli = el("span", { class: "mono t12" }, "");
    const testBtn = el("button", { type: "button", class: "btn" }, "Test");
    const saveBtn = el("button", { type: "button", class: "btn pri" }, "Save connection");
    const dlg = el("dialog", { class: "dlg", "aria-labelledby": "ac-title" });

    function showIdle() {
      result.replaceChildren(el("p", { class: "lab" }, "Test"),
        el("p", { class: "chk faint" }, "Run a test to see what it can reach. It reports counts only."));
    }

    function renderSystems() {
      sysBox.replaceChildren(...connectors.map((c) => {
        const b = el("button", { type: "button", class: "sb", "aria-pressed": String(c.key === chosen.key) },
          el("span", { class: "mk" }, initials(c.key)), c.key);
        b.addEventListener("click", () => { chosen = c; renderSystems(); renderFields(); showIdle(); });
        return b;
      }));
    }

    function renderFields() {
      inputs.clear();
      fieldsBox.replaceChildren(el("div", { class: "fl full" },
        el("label", { for: "ac-name" }, "Name the AI will use"), nameInput));
      let hasSecret = false;
      (chosen.fields || []).forEach((f, i) => {
        const id = "ac-f" + i;
        const input = el("input", {
          class: "in", id, type: f.secret ? "password" : "text", autocomplete: f.secret ? "new-password" : "off",
          autocapitalize: "off", spellcheck: false,
        });
        inputs.set(f.name, { input, secret: f.secret });
        if (f.secret) hasSecret = true;
        fieldsBox.append(el("div", { class: "fl" }, el("label", { for: id }, f.name), input));
      });
      if (hasSecret) {
        fieldsBox.append(el("p", { class: "note full" }, icon("lock", 13),
          "Secrets are encrypted on this machine as soon as you save. Nobody can read them back: not this page, not any AI."));
      }
      cli.textContent = "incentru connection add " + chosen.key;
    }

    function draft() {
      const set = {}, secrets = {};
      for (const [name, f] of inputs) {
        const v = f.input.value;
        if (v === "") continue;
        if (f.secret) secrets[name] = v; else set[name] = parsePlain(v);
      }
      return { name: nameInput.value.trim(), connector: chosen.key, set, secrets };
    }

    function showResult(r) {
      const rows = [el("p", { class: "lab" }, "Test")];
      rows.push(el("p", { class: "chk" }, el("span", { class: "dot " + (r.works ? "ok" : "bad"), "aria-hidden": "true" }),
        el("span", { class: "flex1" }, r.works ? "Works" : (r.message || "Does not work"))));
      const counts = (r.counts || []).filter((c) => c.n > 0).map((c) => c.label.replace(/_/g, " ") + " " + c.n).join(" · ");
      if (r.works && counts) {
        rows.push(el("p", { class: "chk" }, el("span", { class: "dot ok", "aria-hidden": "true" }),
          el("span", { class: "flex1" }, "Can see " + counts), el("span", { class: "faint t12" }, "counts only")));
      }
      result.replaceChildren(...rows);
    }

    testBtn.addEventListener("click", async () => {
      testBtn.disabled = true;
      result.replaceChildren(el("p", { class: "lab" }, "Test"), el("p", { class: "chk faint" }, "Testing…"));
      try {
        showResult(await api("POST", "/api/connections/test", draft()));
      } catch (e) {
        result.replaceChildren(el("p", { class: "lab" }, "Test"), errorBox(e.message));
      }
      testBtn.disabled = false;
    });

    saveBtn.addEventListener("click", async () => {
      saveBtn.disabled = true;
      try {
        const conn = await api("POST", "/api/connections", draft());
        dlg.close();
        if (onSaved) onSaved(conn);
      } catch (e) {
        result.replaceChildren(el("p", { class: "lab" }, "Test"), errorBox(e.message));
        saveBtn.disabled = false;
      }
    });

    const closeBtn = el("button", { type: "button", class: "btn icon", "aria-label": "Close" }, icon("close", 16));
    closeBtn.addEventListener("click", () => dlg.close());
    dlg.addEventListener("click", (ev) => { if (ev.target === dlg) dlg.close(); });
    dlg.addEventListener("close", () => dlg.remove());

    renderSystems();
    renderFields();
    showIdle();
    dlg.append(
      el("div", { class: "dlg-head" }, el("h1", { id: "ac-title" }, "Add a connection"), closeBtn),
      el("div", { class: "dlg-body" },
        el("fieldset", {}, el("legend", {}, "System"), sysBox),
        fieldsBox, result),
      el("div", { class: "foot" },
        el("span", { class: "faint t125 flex1" }, "Same as ", cli), testBtn, saveBtn));
    document.body.append(dlg);
    dlg.showModal();
    nameInput.focus();
  }

  window.Screens.addConnection = { open };
})();
