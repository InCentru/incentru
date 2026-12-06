/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Connections: the list with test status, and one connection's detail.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, initials, humanize, shortDate, ago, parsePlain, showPlain } = window.App;

  // What the last test says, as {cls, text, short}.
  function status(t) {
    if (!t) return { cls: "", text: "Not tested yet", short: "Not tested yet" };
    const when = ago(t.tested);
    if (!t.works) {
      return { cls: "bad", text: "Can’t sign in" + (when ? " · tested " + when : ""), short: "Can’t sign in" + (when ? " · " + when : ""), bad: true };
    }
    const counts = (t.counts || []).filter((c) => c.n > 0).map((c) => c.label.replace(/_/g, " ") + " " + c.n).join(" · ");
    return { cls: "ok", text: "Works" + (when ? " · tested " + when : "") + (counts ? " · " + counts : ""), short: "works" };
  }

  const importText = (c) => ({
    imported: "Brought into the organisation as " + c.imported_as,
    pending: "Waiting to be sent to the organisation",
    declined: "Kept on this machine only",
    refused: "The organisation refused it: " + c.import_problem,
  })[c.import] || "";

  async function render(arg, ctx) {
    const list = (await api("GET", "/api/connections")) || [];
    const details = new Map();
    await Promise.all(list.map(async (c) => {
      try { details.set(c.name, await api("GET", "/api/connections/" + encodeURIComponent(c.name))); } catch (e) { /* shown without status */ }
    }));

    const addBtn = el("button", { type: "button", class: "btn pri" }, window.App.icon("plus", 15), "Add a connection");
    const add = () => window.Screens.addConnection.open((c) => { location.hash = "#connections/" + encodeURIComponent(c.name); });
    addBtn.addEventListener("click", add);
    ctx.header({ title: "Connections", sub: "The systems your AI tools can reach through incentru", actions: [addBtn] });

    if (arg === "new") {
      history.replaceState(null, "", "#connections");
      add();
      arg = null;
    }

    if (list.length === 0) {
      return el("section", { class: "pnl empty stack s10" },
        el("h2", { class: "h2" }, "No connections yet"),
        el("p", { class: "mute t13" }, "Add the first system your AI tools can reach. Its password is encrypted on this machine."));
    }

    const selected = list.find((c) => c.name === arg) || list[0];
    const side = el("aside", { class: "pnl pad-s w-list", "aria-label": "Connections on this machine" },
      list.map((c) => {
        const d = details.get(c.name);
        const st = status(d && d.last_test);
        const row = el("button", { type: "button", class: "nr", "aria-pressed": String(c.name === selected.name) },
          el("span", { class: "mk" }, initials(c.connector)),
          el("span", { class: "flex1" }, el("span", { class: "mono" }, c.name),
            el("small", { class: st.bad ? "bad-text" : "" }, c.connector + " · " + st.short)),
          el("span", { class: "dot " + st.cls, "aria-label": st.bad ? "Failing" : st.cls ? "Works" : "Not tested" }));
        row.addEventListener("click", () => { location.hash = "#connections/" + encodeURIComponent(c.name); });
        return row;
      }));

    const detail = el("section", { class: "pnl pad-xl w-main stack s18", "aria-labelledby": "cd" });
    await renderDetail(detail, selected.name, ctx);
    return el("div", { class: "cols stretch" }, side, detail);
  }

  async function renderDetail(box, name, ctx) {
    const c = await api("GET", "/api/connections/" + encodeURIComponent(name));
    const q = encodeURIComponent(name);
    const managed = c.import === "imported";
    const pill = el("span", { class: "pill", "aria-live": "polite" });
    const showStatus = (t) => {
      const st = status(t);
      pill.replaceChildren(el("span", { class: "dot " + st.cls, "aria-hidden": "true" }), st.text);
    };
    showStatus(c.last_test);

    const testBtn = el("button", { type: "button", class: "btn right" }, "Test again");
    testBtn.addEventListener("click", async () => {
      testBtn.disabled = true;
      pill.replaceChildren("Testing…");
      try {
        const r = await api("POST", "/api/connections/" + q + "/test", {});
        showStatus(r);
        if (!r.works && r.message) toast(r.message, true);
      } catch (e) {
        showStatus(c.last_test);
        toast(e.message, true);
      }
      testBtn.disabled = false;
    });

    const head = el("div", { class: "hrow" },
      el("span", { class: "mk lg" }, initials(c.connector)),
      el("span", { class: "dhead" }, el("h2", { id: "cd", class: "mono" }, c.name),
        el("span", { class: "faint t125" }, c.connector + (c.created ? " · added " + shortDate(c.created) : ""))),
      pill, el("a", { href: "#privacy/" + q, class: "btn" }, "Fields and privacy"), testBtn);

    // Settings form
    const config = c.config || {};
    const declared = c.fields || [];
    const known = new Set(declared.map((f) => f.name));
    const rows = []; // {name, secret, input, start, existing}
    const form = el("div", { class: "sec s14" }, el("h3", {}, "Settings"));
    const saveBtn = el("button", { type: "button", class: "btn", disabled: true }, "Save changes");
    const state = el("span", { class: "faint t125" }, "No changes");
    const about = el("textarea", { class: "in ta", id: "cdesc", disabled: managed, spellcheck: false,
      placeholder: "The endpoints, objects and fields this system offers, in your words" }, c.description || "");
    const aboutStart = c.description || "";
    const outside = el("input", { type: "checkbox", id: "coutside", disabled: managed });
    outside.checked = !!c.outside_content;
    const outsideStart = outside.checked;
    let docClasses = null; // the fields an OpenAPI document describes, once one was read
    const changed = () => about.value.trim() !== aboutStart || docClasses !== null || outside.checked !== outsideStart ||
      rows.some((r) => (r.secret ? r.input && r.input.value !== "" : r.input.value !== r.start));
    const refreshSave = () => {
      const dirty = changed();
      saveBtn.disabled = !dirty;
      saveBtn.className = "btn" + (dirty ? " pri" : "");
      state.textContent = dirty ? "Unsaved changes" : "No changes";
    };

    const plainRow = (name, i) => {
      const id = "cf" + i;
      const input = el("input", { class: "in", id, value: name in config ? showPlain(config[name]) : "", disabled: managed, autocomplete: "off", spellcheck: false });
      input.addEventListener("input", refreshSave);
      rows.push({ name, secret: false, input, start: input.value, existing: name in config });
      return el("div", { class: "fl" }, el("label", { for: id }, name), input);
    };
    const secretRow = (f, i) => {
      const r = { name: f.name, secret: true, input: null };
      rows.push(r);
      const holder = el("div", { class: "fl" });
      const label = el("span", { class: "lab" }, f.name);
      const entry = () => {
        const input = el("input", { class: "in", type: "password", autocomplete: "new-password", "aria-label": f.name, placeholder: f.set ? "New value" : "Not set" });
        input.addEventListener("input", refreshSave);
        r.input = input;
        const parts = [label, input];
        if (f.set) {
          const cancel = el("button", { type: "button", class: "btn sm quiet" }, "Keep the current one");
          cancel.addEventListener("click", () => { r.input = null; sealed(); refreshSave(); });
          parts.push(cancel);
        }
        holder.replaceChildren(...parts);
      };
      const sealed = () => {
        const replace = el("button", { type: "button", class: "btn sm", disabled: managed }, "Replace");
        replace.addEventListener("click", () => { entry(); r.input.focus(); });
        holder.replaceChildren(label,
          el("span", { class: "sealed" }, icon("lock", 14), el("span", {}, "Set · encrypted on this machine"), replace),
          el("span", { class: "faint t12" }, "It can’t be shown again, here or to any AI."));
      };
      if (f.set) sealed(); else entry();
      return holder;
    };
    declared.forEach((f, i) => form.append(f.secret ? secretRow(f, i) : plainRow(f.name, i)));
    Object.keys(config).filter((k) => !known.has(k)).forEach((k, i) => form.append(plainRow(k, 100 + i)));
    about.addEventListener("input", refreshSave);
    outside.addEventListener("change", refreshSave);
    const openapi = el("input", { type: "file", accept: ".json,.yaml,.yml,application/json", "aria-label": "OpenAPI document", hidden: true });
    const fromDoc = el("button", { type: "button", class: "btn sm", disabled: managed }, "Fill in from an OpenAPI document");
    fromDoc.addEventListener("click", () => openapi.click());
    openapi.addEventListener("change", async () => {
      const f = openapi.files && openapi.files[0];
      openapi.value = "";
      if (!f) return;
      if (f.size > 1000000) { toast("That document is larger than 1 MB.", true); return; }
      try {
        const r = await api("POST", "/api/openapi/summary", { document: await f.text() });
        about.value = r.description || "";
        docClasses = r.fields || r.credentials || [];
        refreshSave();
      } catch (e) {
        toast(e.message, true);
      }
    });
    form.append(el("div", { class: "fl" }, el("label", { for: "cdesc" }, "What it offers"), about,
      el("span", { class: "hrow" }, fromDoc, openapi,
        el("span", { class: "faint t12" }, "AI tools get this as written: put no data or secrets in it."))));
    form.append(el("div", { class: "fl" },
      el("span", { class: "hrow" }, outside, el("label", { for: "coutside" }, "Holds outside content")),
      el("span", { class: "faint t12" }, "Text in this system can be written by people outside this AI session " +
        "(tickets, issues, comments, articles, mail). Once a session reads such text, every change it asks for " +
        "waits for your approval here." + (c.outside_content_default ? " On by default for this connector." : ""))));
    if (managed) {
      form.append(el("p", { class: "faint t125" }, "The organisation manages this connection, so it can’t be changed here."));
    } else {
      form.append(el("div", { class: "hrow mt4" }, saveBtn, state));
    }

    saveBtn.addEventListener("click", async () => {
      const set = {}, secrets = {}, unset = [];
      for (const r of rows) {
        if (r.secret) {
          if (r.input && r.input.value !== "") secrets[r.name] = r.input.value;
        } else if (r.input.value !== r.start) {
          if (r.input.value === "" && r.existing) unset.push(r.name);
          else if (r.input.value !== "") set[r.name] = parsePlain(r.input.value);
        }
      }
      saveBtn.disabled = true;
      try {
        const edit = { set, secrets, unset };
        if (about.value.trim() !== aboutStart) edit.description = about.value.trim();
        if (docClasses) edit.classes = docClasses;
        if (outside.checked !== outsideStart) edit.outside_content = outside.checked;
        await api("PUT", "/api/connections/" + q, edit);
        toast("Saved.");
        window.App.route();
      } catch (e) {
        toast(e.message, true);
        saveBtn.disabled = false;
      }
    });

    // What an AI can do here
    const actions = c.actions || [];
    const reads = actions.filter((a) => a.kind === "read");
    const changes = actions.filter((a) => a.kind !== "read");
    const doBox = el("div", { class: "sec" }, el("h3", {}, "What an AI can do here"));
    if (reads.length) {
      doBox.append(el("p", { class: "gl" }, "Reads"),
        el("div", {}, reads.map((a) => el("p", { class: "row" }, el("span", { class: "grow" }, humanize(a.key)),
          el("span", { class: "faint t125" }, a.locked ? "turned off" : "reads")))));
    }
    if (changes.length) {
      const held = !!(window.App.overview() || {}).approve_changes;
      doBox.append(el("p", { class: "gl" }, held ? "Changes you approve" : "Changes"),
        el("div", {}, changes.map((a) => el("p", { class: "row" }, el("span", { class: "grow" }, humanize(a.key)),
          a.locked
            ? el("span", { class: "faint t125" }, "locked")
            : el("span", { class: "ask" }, el("span", { class: "dot warn", "aria-hidden": "true" }),
              held ? "you approve each one here" : "your AI tool decides whether to ask")))));
    }
    if (actions.length === 0) doBox.append(el("p", { class: "faint t13" }, "This system offers no actions."));
    if (actions.some((a) => a.locked)) {
      doBox.append(el("p", { class: "faint t125" }, "Locked means a setting on this machine or in the organisation turns it off."));
    }
    doBox.append(el("p", { class: "faint t125" }, "An AI can check a change without making it. To turn changes off entirely, switch on Reads only in ",
      el("a", { href: "#settings", class: "ul" }, "your locks"), "."));

    const note = importText(c);
    const remove = el("button", { type: "button", class: "btn quiet danger" }, "Remove connection");
    remove.addEventListener("click", async () => {
      if (!window.confirm("Remove the connection " + c.name + "?")) return;
      try {
        await api("DELETE", "/api/connections/" + q);
        location.hash = "#connections";
        window.App.route();
      } catch (e) {
        toast(e.message, true);
      }
    });

    box.replaceChildren(...[head,
      note ? el("p", { class: "faint t125" }, note) : null,
      el("div", { class: "cols tight" }, el("div", { class: "w-a stack" }, form), el("div", { class: "w-b stack" }, doBox)),
      el("div", { class: "hrow btm foot" },
        el("span", { class: "faint t125 flex1" }, "Removing it deletes its settings and its encrypted secrets from this machine."), remove),
      el("p", { class: "faint t125" }, "Same as ", el("span", { class: "mono t12" }, "incentru connection test " + c.name))].filter(Boolean));
  }

  window.Screens.connections = { render };
})();
