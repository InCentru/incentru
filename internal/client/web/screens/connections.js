/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Connections: the list with test status, and one connection's detail.
(function () {
  "use strict";
  const { el, api, toast, logoMark, connectionsChanged, humanize, shortDate, ago, t, tx } = window.App;

  // What the last test says, as {cls, text, short}.
  function status(test) {
    if (!test) return { cls: "", text: t("Not tested yet"), short: t("Not tested yet") };
    const when = ago(test.tested);
    if (!test.works) {
      return { cls: "bad", text: when ? t("Can’t sign in · tested {when}", { when }) : t("Can’t sign in"),
        short: when ? t("Can’t sign in · {when}", { when }) : t("Can’t sign in"), bad: true };
    }
    const counts = (test.counts || []).filter((c) => c.n > 0).map((c) => c.label.replace(/_/g, " ") + " " + c.n).join(" · ");
    return { cls: "ok", text: (when ? t("Works · tested {when}", { when }) : t("Works")) + (counts ? " · " + counts : ""), short: t("works") };
  }

  const importText = (c) => ({
    imported: () => t("Brought into the organisation as {name}", { name: c.imported_as }),
    pending: () => t("Waiting to be sent to the organisation"),
    declined: () => t("Kept on this computer only"),
    refused: () => t("The organisation refused it: {reason}", { reason: c.import_problem }),
  })[c.import]?.() || "";

  async function render(arg, ctx) {
    const list = (await api("GET", "/api/connections")) || [];
    const details = new Map();
    await Promise.all(list.map(async (c) => {
      try { details.set(c.name, await api("GET", "/api/connections/" + encodeURIComponent(c.name))); } catch (e) { /* shown without status */ }
    }));

    const addBtn = el("button", { type: "button", class: "btn pri" }, window.App.icon("plus", 15), t("Add a system"));
    addBtn.addEventListener("click", () => { location.hash = "#connect"; });
    ctx.header({ title: t("Systems"), sub: t("The systems your AI tools can reach through incentru"), actions: [addBtn] });

    if (arg === "new") {
      history.replaceState(null, "", "#connect");
      return window.Screens.connect.render(null, ctx);
    }

    if (list.length === 0) {
      return el("section", { class: "pnl empty stack s10" },
        el("h2", { class: "h2" }, t("No systems yet")),
        el("p", { class: "mute t13" }, t("Add the first system your AI tools can reach. Its password is encrypted on this computer.")),
        window.App.guideLinks());
    }

    const selected = list.find((c) => c.name === arg) || list[0];
    const side = el("aside", { class: "pnl pad-s w-list", "aria-label": t("Systems on this computer") },
      list.map((c) => {
        const d = details.get(c.name);
        const st = status(d && d.last_test);
        const row = el("button", { type: "button", class: "nr", "aria-pressed": String(c.name === selected.name) },
          logoMark(c.logo, c.connector),
          el("span", { class: "flex1" }, el("span", { class: "mono" }, c.name),
            el("small", { class: st.bad ? "bad-text" : "" }, c.connector + " · " + st.short)),
          el("span", { class: "dot " + st.cls, "aria-label": st.bad ? t("Failing") : st.cls ? t("Works") : t("Not tested") }));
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
    const pill = el("span", { class: "pill", role: "status" });
    const showStatus = (t) => {
      const st = status(t);
      pill.replaceChildren(el("span", { class: "dot " + st.cls, "aria-hidden": "true" }), st.text);
    };
    showStatus(c.last_test);

    const testBtn = el("button", { type: "button", class: "btn right" }, t("Test again"));
    testBtn.addEventListener("click", async () => {
      testBtn.disabled = true;
      pill.replaceChildren(t("Testing…"));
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
      logoMark(c.logo, c.connector, "lg"),
      el("span", { class: "dhead" }, el("h2", { id: "cd", class: "mono" }, c.name),
        el("span", { class: "faint t125" }, c.created ? t("{connector} · added {date}", { connector: c.connector, date: shortDate(c.created) }) : c.connector),
        c.privacy ? el("a", { href: "#privacy/" + q, class: "t125" }, t("What the AI may see: {level}", { level: c.privacy })) : null),
      pill, el("a", { href: "#privacy/" + q, class: "btn" }, t("Fields and privacy")), testBtn);

    // Settings form
    const connector = ((await api("GET", "/api/connectors").catch(() => null)) || []).find((x) => x.key === c.connector) || null;
    const settings = window.ConnectionForm.build({ connector, mode: "edit", detail: c, disabled: managed });
    const form = el("div", { class: "sec s14" }, el("h3", {}, t("Settings")), settings.node);
    const saveBtn = el("button", { type: "button", class: "btn", disabled: true }, t("Save changes"));
    const state = el("span", { class: "faint t125", role: "status" }, t("No changes"));
    const about = el("textarea", { class: "in ta", id: "cdesc", disabled: managed, spellcheck: false,
      placeholder: t("The kinds of records and fields this system offers, in your words") }, c.description || "");
    const aboutStart = c.description || "";
    const outside = el("input", { type: "checkbox", id: "coutside", disabled: managed });
    outside.checked = !!c.outside_content;
    const outsideStart = outside.checked;
    let docClasses = null; // the fields an OpenAPI document describes, once one was read
    const changed = () => about.value.trim() !== aboutStart || docClasses !== null || outside.checked !== outsideStart || settings.dirty();
    const refreshSave = () => {
      const dirty = changed();
      saveBtn.disabled = !dirty;
      saveBtn.className = "btn" + (dirty ? " pri" : "");
      state.textContent = dirty ? t("Unsaved changes") : t("No changes");
    };
    settings.onChange(refreshSave);
    form.append(el("details", { class: "adv" }, el("summary", {}, t("Setup steps")),
      window.ConnectionForm.setupPanel(connector || { name: c.connector }, { title: false })));
    about.addEventListener("input", refreshSave);
    outside.addEventListener("change", refreshSave);
    const openapi = el("input", { type: "file", accept: ".json,.yaml,.yml,application/json", "aria-label": t("OpenAPI document"), hidden: true });
    const fromDoc = el("button", { type: "button", class: "btn sm", disabled: managed }, t("Fill in from an OpenAPI document"));
    fromDoc.addEventListener("click", () => openapi.click());
    openapi.addEventListener("change", async () => {
      const f = openapi.files && openapi.files[0];
      openapi.value = "";
      if (!f) return;
      if (f.size > 1000000) { toast(t("That document is larger than 1 MB."), true); return; }
      try {
        const r = await api("POST", "/api/openapi/summary", { document: await f.text() });
        about.value = r.description || "";
        docClasses = r.fields || r.credentials || [];
        refreshSave();
      } catch (e) {
        toast(e.message, true);
      }
    });
    form.append(el("div", { class: "fl" }, el("label", { for: "cdesc" }, t("What it offers")), about,
      el("span", { class: "hrow" }, fromDoc, openapi,
        el("span", { class: "faint t12" }, t("AI tools get this as written: put no data or secrets in it.")))));
    form.append(el("div", { class: "fl" },
      el("span", { class: "hrow" }, outside, el("label", { for: "coutside" }, t("Holds outside content"))),
      el("span", { class: "faint t12" }, t("Text in this system can be written by people outside this AI session (tickets, issues, comments, articles, mail). Once a session reads such text, every change it asks for waits for your approval here.") +
        (c.outside_content_default ? " " + t("On by default for this kind of system.") : ""))));
    if (managed) {
      form.append(el("p", { class: "faint t125" }, t("The organisation manages this system, so it can’t be changed here.")));
    } else {
      form.append(el("div", { class: "hrow mt4" }, saveBtn, state));
    }

    saveBtn.addEventListener("click", async () => {
      const bad = settings.validate();
      if (bad) { bad.focus(); return; }
      saveBtn.disabled = true;
      try {
        const edit = settings.draft();
        if (about.value.trim() !== aboutStart) edit.description = about.value.trim();
        if (docClasses) edit.classes = docClasses;
        if (outside.checked !== outsideStart) edit.outside_content = outside.checked;
        await api("PUT", "/api/connections/" + q, edit);
        connectionsChanged();
        toast(t("Saved."));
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
    const doBox = el("div", { class: "sec" }, el("h3", {}, t("What an AI can do here")));
    if (reads.length) {
      doBox.append(el("p", { class: "gl" }, t("Reads")),
        el("div", {}, reads.map((a) => el("p", { class: "row" }, el("span", { class: "grow" }, humanize(a.key)),
          el("span", { class: "faint t125" }, a.locked ? t("turned off") : t("reads"))))));
    }
    const held = !!(window.App.overview() || {}).approve_changes;
    if (changes.length) {
      doBox.append(el("p", { class: "gl" }, held ? t("Changes you approve") : t("Changes")),
        el("div", {}, changes.map((a) => el("p", { class: "row" }, el("span", { class: "grow" }, humanize(a.key)),
          a.locked
            ? el("span", { class: "faint t125" }, t("locked"))
            : el("span", { class: "ask" }, el("span", { class: "dot warn", "aria-hidden": "true" }),
              held || a.always_approve ? t("you approve each one here") : t("your AI tool decides whether to ask"))))));
    }
    if (actions.length === 0) doBox.append(el("p", { class: "faint t13" }, t("This system offers no actions.")));
    if (!held && changes.some((a) => a.always_approve && !a.locked)) {
      doBox.append(el("p", { class: "faint t125" }, t("The integration of this system asks for your approval of some changes every time, whatever your safety rules say.")));
    }
    if (actions.some((a) => a.locked)) {
      doBox.append(el("p", { class: "faint t125" }, t("Locked means a setting on this computer or in the organisation turns it off.")));
    }
    doBox.append(el("p", { class: "faint t125" }, ...tx("An AI can check a change without making it. To turn changes off entirely, switch on Reads only in {link}.",
      { link: el("a", { href: "#settings", class: "ul" }, t("your safety rules")) })));

    const note = importText(c);
    const remove = el("button", { type: "button", class: "btn quiet danger" }, t("Remove system"));
    remove.addEventListener("click", async () => {
      if (!window.confirm(t("Remove the system {name}?", { name: c.name }))) return;
      try {
        await api("DELETE", "/api/connections/" + q);
        connectionsChanged();
        location.hash = "#connections";
        window.App.route();
      } catch (e) {
        toast(e.message, true);
      }
    });

    box.replaceChildren(...[head,
      note ? el("p", { class: "faint t125" }, note) : null,
      window.App.advice(window.App.shownOn("connection", c.name)),
      el("div", { class: "cols tight" }, el("div", { class: "w-a stack" }, form), el("div", { class: "w-b stack" }, doBox)),
      el("div", { class: "hrow btm foot" },
        el("span", { class: "faint t125 flex1" }, t("Removing it deletes its settings and its encrypted secrets from this computer.")), remove),
      el("p", { class: "faint t125" }, ...tx("Same as {command}", { command: el("span", { class: "mono t12" }, "incentru connection test " + c.name) }))].filter(Boolean));
  }

  window.Screens.connections = { render };
})();
