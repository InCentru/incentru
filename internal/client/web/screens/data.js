/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Your data: what incentru keeps on this computer and for how long, a passphrase-protected file
// to move the setup to another computer, and deleting everything.
(function () {
  "use strict";
  const { el, api, apiText, toast, errorBox, plural, shortDate } = window.App;

  const KEEP = [[0, "Not kept"], [1, "1 hour"], [24, "1 day"], [168, "1 week"], [720, "30 days"]];
  const MIN_PASS = 12;

  async function busy(btn, fn) {
    btn.disabled = true;
    try { await fn(); } catch (e) { toast(e.message, true); } finally { btn.disabled = false; }
  }

  function size(n) {
    if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + " GB";
    if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
    if (n >= 1 << 10) return Math.round(n / (1 << 10)) + " KB";
    return n ? n + " bytes" : "nothing";
  }

  function save(text, name, type) {
    const a = el("a", { href: URL.createObjectURL(new Blob([text], { type })), download: name });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }

  async function saveActivity(btn) {
    await busy(btn, async () => {
      const text = await apiText("/api/data/activity");
      save(text, "incentru-activity-" + new Date().toISOString().slice(0, 10) + ".log", "text/plain");
    });
  }

  // part is one thing kept: what it is in plain words, how long it stays, its size, and controls.
  function part(title, what, v, ...controls) {
    return el("div", { class: "row dt-part" },
      el("div", { class: "grow stack s6" },
        el("span", { class: "w500" }, title),
        el("span", { class: "mute t125" }, what),
        controls.length ? el("div", { class: "hrow" }, ...controls) : null),
      el("span", { class: "val" }, size(v.size)));
  }

  // ---- what's kept

  function keptPanel(v, redraw) {
    const s = v.sessions;
    const keep = el("select", { class: "in dt-keep", "aria-label": "Keep AI sessions for" },
      ...KEEP.filter(([h]) => h <= s.max_keep_hours).map(([h, label]) => el("option", { value: String(h), selected: h === s.keep_hours }, label)));
    if (!KEEP.some(([h]) => h === s.keep_hours)) keep.prepend(el("option", { value: String(s.keep_hours), selected: true }, plural(s.keep_hours, "hour")));
    keep.addEventListener("change", () => busy(keep, async () => {
      await api("PUT", "/api/reveal", { keep_hours: Number(keep.value) });
      toast(Number(keep.value) ? "AI sessions are kept " + keep.selectedOptions[0].textContent.toLowerCase() : "AI sessions are no longer kept");
      redraw();
    }));
    const clear = el("button", { type: "button", class: "btn sm", disabled: !s.count }, "Delete them now");
    clear.addEventListener("click", () => busy(clear, async () => {
      await api("DELETE", "/api/sessions");
      toast("AI sessions deleted");
      redraw();
    }));
    const copy = el("button", { type: "button", class: "btn sm", disabled: !v.activity.count }, "Save a copy");
    copy.addEventListener("click", () => saveActivity(copy));

    const rows = [
      part("Your systems and settings",
        plural(v.systems.count, "system") + ", with their passwords locked with a key that never leaves this computer. Kept until you remove them.", v.systems),
      part("AI sessions",
        "What your AI tool saw, so you can read its answers with the names and values filled in. " +
        (s.count ? plural(s.count, "session") + " kept now." : "None kept now."),
        s, el("label", { class: "hrow" }, el("span", { class: "faint t125" }, "Keep for"), keep), clear),
      part("Changes to approve",
        "Changes your AI tool asked for. Each one waits " + plural(v.approvals.expiry_minutes, "minute") +
        " for you; decided ones are kept a day." + (v.approvals.pending ? " " + plural(v.approvals.pending, "change") + " waiting now." : ""), v.approvals),
      part("Activity record",
        "Each request your AI tool made, never the values. " +
        (v.activity.count ? plural(v.activity.count, "entry", "entries") + (v.activity.since ? " since " + shortDate(v.activity.since) : "") + ". " : "") +
        "It keeps the latest " + size(v.activity.max_size) + " and can't be shortened or edited, so you can always check what happened.",
        v.activity, copy),
      part("Refused by your locks", "What your locks stopped, kept the same way as the activity record.", v.refusals),
    ];
    if (v.history.shown) {
      const days = el("input", { class: "in dt-num", type: "number", min: 0, value: String(v.history.keep_days), "aria-label": "Days of run history" });
      const mb = el("input", { class: "in dt-num", type: "number", min: 1, value: String(v.history.max_mb), "aria-label": "Most megabytes of run history" });
      const saveBtn = el("button", { type: "button", class: "btn sm" }, "Save");
      saveBtn.addEventListener("click", () => busy(saveBtn, async () => {
        await api("PUT", "/api/settings/history", { keep_days: Number(days.value), max_mb: Number(mb.value) });
        toast("Run history settings saved");
        redraw();
      }));
      rows.push(part("Run history", "What each task from your organisation did, locked with its key. 0 days keeps none.", v.history,
        el("label", { class: "hrow" }, el("span", { class: "faint t125" }, "Days"), days),
        el("label", { class: "hrow" }, el("span", { class: "faint t125" }, "At most, in MB"), mb), saveBtn));
    }
    rows.push(part("Downloads", "Updates and the list of integrations, kept so they aren't downloaded again.", v.downloads));
    if (v.other.size) rows.push(part("Everything else", "Small files incentru needs to run.", v.other));

    return el("section", { class: "pnl pad stack s10", id: "dkept", "aria-labelledby": "dkept-h" },
      el("div", { class: "hrow base" }, el("h2", { id: "dkept-h", class: "h2 grow" }, "What’s kept here"),
        el("span", { class: "faint t125" }, size(v.total) + " in all")),
      el("p", { class: "mute t13 max640" }, "Everything stays on this computer, in ", el("code", {}, v.state_dir), "."),
      ...rows);
  }

  // ---- move to another computer

  function passFields(twice) {
    const one = el("input", { class: "in", type: "password", autocomplete: "new-password", "aria-label": "Passphrase", placeholder: "Passphrase" });
    const two = twice ? el("input", { class: "in", type: "password", autocomplete: "new-password", "aria-label": "The same passphrase again", placeholder: "The same passphrase again" }) : null;
    return { one, two, nodes: el("div", { class: "stack s6" }, one, two) };
  }

  function exportBlock() {
    const p = passFields(true);
    const out = el("div", { "aria-live": "polite" });
    const go = el("button", { type: "button", class: "btn" }, "Save your setup");
    go.addEventListener("click", () => busy(go, async () => {
      out.replaceChildren();
      if (p.one.value.length < MIN_PASS) { out.append(errorBox("Use a passphrase of at least " + MIN_PASS + " characters.")); return; }
      if (p.one.value !== p.two.value) { out.append(errorBox("The two passphrases are not the same.")); return; }
      const f = await api("POST", "/api/data/export", { passphrase: p.one.value });
      save(f.text, f.name, "application/json");
      p.one.value = p.two.value = "";
      out.append(el("p", { class: "t13" }, "Saved as " + f.name + ". Copy it to the other computer, open incentru there and bring it in."));
    }));
    return el("div", { class: "stack s10", id: "dsave" },
      el("h3", { class: "w500 t13" }, "Save your setup to a file"),
      el("p", { class: "mute t13 max640" }, "The file holds your systems with their passwords, your privacy choices, your locks and the integrations you use. It doesn’t hold AI sessions, the activity record or approvals. Choose a passphrase to lock it."),
      p.nodes,
      el("p", { class: "faint t125" }, "Keep this passphrase: without it no one can open the file, not even you."),
      el("div", { class: "hrow" }, go), out);
  }

  function preview(r, done) {
    const list = (title, items) => items && items.length ? el("div", { class: "stack s6" }, el("span", { class: "w500 t13" }, title),
      el("ul", { class: "t13" }, ...items.map((n) => el("li", {}, n)))) : null;
    return [
      el("p", { class: "mute t13" }, "Saved " + shortDate(r.created) + "."),
      list(done ? "Added" : "To add", r.systems_added),
      list("Already here, left as they are", r.systems_kept),
      r.settings ? el("p", { class: "t13" }, done ? "Your privacy choices, locks and other settings were brought in too." : "Your privacy choices, locks and other settings come too, as this computer has no systems yet.") : null,
      list(done ? "Installed from the marketplace" : "To install from the marketplace", r.integrations_added),
      r.integrations_missing && r.integrations_missing.length ? el("p", { class: "t13" },
        "Add " + r.integrations_missing.join(", ") + " again from ", el("a", { class: "ul", href: "#connect" }, "Systems"), ".") : null,
    ].filter(Boolean);
  }

  function importBlock() {
    const file = el("input", { type: "file", accept: ".incentru,application/json", "aria-label": "Setup file" });
    const p = passFields(false);
    const out = el("div", { class: "stack s10", "aria-live": "polite" });
    const check = el("button", { type: "button", class: "btn" }, "Open the file");
    let text = "";
    check.addEventListener("click", () => busy(check, async () => {
      out.replaceChildren();
      const f = file.files && file.files[0];
      if (!f) { out.append(errorBox("Choose the setup file first.")); return; }
      if (f.size > 4000000) { out.append(errorBox("That file is too large to be a setup file.")); return; }
      text = await f.text();
      let r;
      try {
        r = await api("POST", "/api/data/import", { file: text, passphrase: p.one.value, preview: true });
      } catch (e) { out.append(errorBox(e.message)); return; }
      const bring = el("button", { type: "button", class: "btn pri" }, "Bring it in");
      bring.addEventListener("click", () => busy(bring, async () => {
        const done = await api("POST", "/api/data/import", { file: text, passphrase: p.one.value, preview: false });
        p.one.value = "";
        text = "";
        out.replaceChildren(...preview(done, true),
          el("p", { class: "t13" }, "Done. Next: ", el("a", { class: "ul", href: "#ai-tools" }, "connect your AI tool"), "."));
        window.App.refreshOverview();
      }));
      out.replaceChildren(...preview(r, false), el("div", { class: "hrow" }, bring));
    }));
    return el("div", { class: "stack s10", id: "dimport" },
      el("h3", { class: "w500 t13" }, "Bring a setup in"),
      el("p", { class: "mute t13 max640" }, "Choose a setup file saved on another computer and type its passphrase. You see what changes before anything does."),
      file, p.nodes, el("div", { class: "hrow" }, check), out);
  }

  function movePanel() {
    return el("section", { class: "pnl pad stack s14", id: "dmove", "aria-labelledby": "dmove-h" },
      el("h2", { id: "dmove-h", class: "h2" }, "Move to another computer"),
      exportBlock(), el("div", { class: "dt-div" }), importBlock());
  }

  // ---- delete everything

  function deletePanel(v) {
    const parts = [
      el("h2", { id: "ddel-h", class: "h2 bad-text" }, "Delete everything"),
      el("p", { class: "mute t13 max640" }, "This deletes your systems and their passwords, your settings and locks, AI sessions, approvals, the activity record and everything else incentru keeps here. Your AI tools stay set up to use incentru, and this page stays open."),
    ];
    if (v.enrolled) {
      parts.push(el("p", { class: "t13 max640" }, "This computer is in an InCentru Cloud organisation, which keeps track of the activity record. ",
        el("a", { class: "ul", href: "#cloud" }, "Leave the organisation first"), ", then come back here."));
    } else if (v.system_service) {
      parts.push(el("p", { class: "t13 max640" }, "An administrator runs incentru on this computer for everyone, so only they can delete its data."));
    } else {
      const ok = el("input", { type: "checkbox", id: "ddel-ok" });
      const go = el("button", { type: "button", class: "btn danger", disabled: true }, "Delete everything");
      ok.addEventListener("change", () => { go.disabled = !ok.checked; });
      const out = el("div", { "aria-live": "polite" });
      go.addEventListener("click", async () => {
        go.disabled = true;
        out.replaceChildren();
        try {
          await api("POST", "/api/data/delete", { confirm: true });
          toast("Everything incentru kept here is deleted");
          await window.App.refreshOverview();
          location.hash = "#start";
        } catch (e) {
          out.append(errorBox(e.message));
          go.disabled = !ok.checked;
        }
      });
      const copy = el("a", { class: "ul", href: "#data", on: { click: (e) => { e.preventDefault(); saveActivity(e.currentTarget); } } }, "save a copy of the activity record");
      parts.push(
        el("p", { class: "t13" }, "Before you do, ", el("a", { class: "ul", href: "#data/save" }, "save your setup"), " if you may want it again, and ", copy, "."),
        el("label", { class: "hrow", for: "ddel-ok" }, ok, el("span", { class: "t13" }, "I understand this can’t be undone")),
        el("div", { class: "hrow" }, go), out);
    }
    return el("section", { class: "pnl pad stack s10", id: "ddel", "aria-labelledby": "ddel-h" }, ...parts);
  }

  async function render(arg, ctx) {
    const v = await api("GET", "/api/data");
    ctx.header({ title: "Your data", sub: "What incentru keeps on this computer" });
    const at = { import: "dimport", save: "dsave", delete: "ddel" }[arg];
    if (at) setTimeout(() => { const h = document.getElementById(at); if (h && ctx.current()) h.scrollIntoView({ block: "start" }); }, 0);
    const redraw = () => { if (ctx.current()) window.App.route(); };
    return el("div", { class: "cols" },
      el("div", { class: "w-wide stack" }, keptPanel(v, redraw)),
      el("aside", { class: "w-side stack" }, movePanel(), deletePanel(v)));
  }

  window.Screens.data = { render };
})();
