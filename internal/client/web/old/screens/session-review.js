/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// What your AI saw: for one AI session, what the AI got of each field of each system, with
// corrections worth a look and a way to change any field for the AI's next sessions. A
// correction is saved as a field's own choice in the privacy settings.
(function () {
  "use strict";
  const { el, api, toast, t, tn, tx, N_ } = window.App;

  const NOW = {
    shared: N_("Shared"),
    hidden: N_("Hidden"),
    hints: N_("Hidden, with hints"),
    "names-hidden": N_("Shared with names hidden"),
    summary: N_("A short summary"),
    never: N_("Never sent"),
  };

  // suggestions the person set aside, until the page reloads
  const notNow = new Set();

  function counts(f) {
    const parts = [];
    if (f.shown) parts.push(t("{n} shared", { n: f.shown }));
    if (f.names_hidden) parts.push(t("{n} shared with names hidden", { n: f.names_hidden }));
    if (f.summarised) parts.push(t("{n} as a short summary", { n: f.summarised }));
    if (f.hidden) parts.push(t("{n} hidden", { n: f.hidden }));
    if (f.left_out) parts.push(t("{n} never sent", { n: f.left_out }));
    return parts.join(", ");
  }

  async function correct(body) {
    await api("POST", "/api/masking/field", body);
  }

  // panel is the review of session id, or null when the session kept no field counts.
  async function panel(id) {
    let v;
    try {
      v = await api("GET", "/api/sessions/" + encodeURIComponent(id) + "/fields");
    } catch (e) {
      return null;
    }
    if (!v.systems.length) return null;
    const box = el("details", { class: "pnl pad-l rv" });
    let saved = null; // the field just corrected, to say so in its place

    async function reload() {
      try {
        v = await api("GET", "/api/sessions/" + encodeURIComponent(id) + "/fields");
      } catch (e) { toast(e.message, true); return; }
      draw();
    }

    async function apply(body, what) {
      try {
        await correct(body);
      } catch (e) { toast(e.message, true); return; }
      saved = { connection: body.everywhere ? "" : body.connection, field: body.field, what };
      await reload();
    }

    function savedNote(connection) {
      return el("p", { class: "t12 rv-saved", role: "status" }, t("Saved. Your AI gets this from its next session."), " ",
        el("a", { href: "#privacy" + (connection ? "/" + encodeURIComponent(connection) : "") }, t("See it in Privacy")));
    }

    function suggestions() {
      const list = v.suggestions.filter((s) => !notNow.has(s.connection + "\u0000" + s.field));
      if (!list.length) return null;
      return el("div", { class: "stack s8 rv-look" },
        el("h3", { class: "w500 t13" }, t("Worth a look")),
        list.map((s) => {
          const key = s.connection + "\u0000" + s.field;
          const label = s.do === "hide" ? t("Always hide this") : t("Fine to share");
          const go = el("button", { type: "button", class: "btn sm" }, label);
          go.addEventListener("click", () => apply({ connection: s.connection, field: s.field, do: s.do }, label));
          const later = el("button", { type: "button", class: "btn sm quiet" }, t("Not now"));
          later.addEventListener("click", () => { notNow.add(key); draw(); });
          return el("div", { class: "rl" },
            el("div", { class: "stack s4 flex1" },
              el("span", {}, el("span", { class: "mono" }, s.field), el("span", { class: "faint" }, " ", ...tx("on {system}", { system: s.system }))),
              el("span", { class: "faint t12" }, s.why)),
            go, later);
        }));
    }

    function changeMenu(sys, f, row) {
      const pick = el("div", { class: "stack s8 rv-menu" });
      const step1 = () => {
        const hide = el("button", { type: "button", class: "btn sm" }, t("Always hide this"));
        const share = el("button", { type: "button", class: "btn sm" }, t("Fine to share"));
        hide.addEventListener("click", () => step2("hide"));
        share.addEventListener("click", () => step2("share"));
        const cancel = el("button", { type: "button", class: "btn sm quiet" }, t("Cancel"));
        cancel.addEventListener("click", () => pick.remove());
        const canShare = f.share.ok || f.share_everywhere.ok;
        share.disabled = !canShare;
        pick.replaceChildren(el("div", { class: "hrow" }, hide, share, cancel));
        if (!canShare) pick.append(el("p", { class: "faint t12" }, f.share.why || f.share_everywhere.why));
      };
      const step2 = (doWhat) => {
        const one = doWhat === "hide" ? f.hide : f.share;
        const all = doWhat === "hide" ? f.hide_everywhere : f.share_everywhere;
        const what = doWhat === "hide" ? t("Always hide this") : t("Fine to share");
        const only = el("button", { type: "button", class: "btn sm", disabled: !one.ok }, t("Only on {system}", { system: sys.name }));
        const every = el("button", { type: "button", class: "btn sm", disabled: !all.ok }, t("On every system"));
        only.addEventListener("click", () => apply({ connection: sys.connection, field: f.field, do: doWhat }, what));
        every.addEventListener("click", () => apply({ connection: sys.connection, field: f.field, do: doWhat, everywhere: true }, what));
        const back = el("button", { type: "button", class: "btn sm quiet" }, t("Back"));
        back.addEventListener("click", step1);
        pick.replaceChildren(
          el("p", { class: "t12" }, t("{choice}: where?", { choice: what })),
          el("div", { class: "hrow" }, only, every, back));
        if (!one.ok) pick.append(el("p", { class: "faint t12" }, one.why));
        pick.append(el("p", { class: "faint t12" }, all.ok ? t("On every system replaces this field’s choices on each system.") : all.why));
      };
      step1();
      row.after(pick);
    }

    const openSystems = new Set(); // the systems the person opened, kept across redraws

    function system(sys) {
      const sum = { shown: 0, names_hidden: 0, summarised: 0, hidden: 0, left_out: 0 };
      for (const f of sys.fields) for (const k of Object.keys(sum)) sum[k] += f[k];
      const isSaved = (f) => saved && saved.field === f.field && (!saved.connection || saved.connection === sys.connection);
      if (sys.fields.some(isSaved)) openSystems.add(sys.connection);
      const d = el("details", { class: "rv-sys", open: openSystems.has(sys.connection) });
      d.addEventListener("toggle", () => { if (d.open) openSystems.add(sys.connection); else openSystems.delete(sys.connection); });
      d.append(el("summary", {},
        el("span", { class: "w500" }, sys.name),
        el("span", { class: "faint t12" }, tn(sys.fields.length, "{n} field", "{n} fields") + " · " + counts(sum))),
        ...sys.fields.map((f) => {
          const change = el("button", { type: "button", class: "btn sm quiet" }, t("Change it"));
          const row = el("div", { class: "rl rv-row" },
            el("div", { class: "stack s4 flex1" },
              el("span", { class: "mono" }, f.field),
              f.description ? el("span", { class: "faint t12" }, f.description) : null),
            el("div", { class: "stack s4 rv-got" },
              el("span", {}, t(NOW[f.now] || NOW.hidden)),
              el("span", { class: "faint t12" }, t("This session: {counts}", { counts: counts(f) }))),
            change);
          const wrap = el("div", {}, row);
          change.addEventListener("click", () => {
            const open = wrap.querySelector(".rv-menu");
            if (open) open.remove(); else changeMenu(sys, f, row);
          });
          if (isSaved(f)) {
            wrap.append(savedNote(saved.connection));
          }
          return wrap;
        }));
      return d;
    }

    function draw() {
      const total = v.shown + v.hidden + v.left_out;
      const line = t("Your AI saw {details} from {systems}.", {
        details: tn(total, "{n} detail", "{n} details"), systems: tn(v.systems.length, "{n} system", "{n} systems") }) + " " +
        t("{hidden} hidden and {never} never sent.", { hidden: v.hidden, never: v.left_out });
      const look = suggestions();
      box.open = box.open || !!look || !!saved;
      box.replaceChildren(
        el("summary", { class: "stack s4" },
          el("span", { class: "h2" }, t("What your AI saw")),
          el("span", { class: "faint t125 rv-sum" }, line)),
        el("div", { class: "stack s14 mt8" },
          look,
          v.systems.map(system),
          el("p", { class: "faint t12" }, t("Hidden details reach your AI as stand-ins, such as [name 1], which only this computer can fill in. A change applies from your AI’s next session; sessions already running keep what they had."))));
    }
    draw();
    return box;
  }

  window.SessionReview = { panel };
})();
