/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// What your AI saw: for one AI session, what the AI got of each field of each system, with
// corrections worth a look and a way to change any field for the AI's next sessions. A
// correction is saved as a field's own choice in the privacy settings.
(function () {
  "use strict";
  const { el, api, toast, plural } = window.App;

  const NOW = {
    shared: "Shared",
    hidden: "Hidden",
    "names-hidden": "Shared with names hidden",
    summary: "A short summary",
    never: "Never sent",
  };

  // suggestions the person set aside, until the page reloads
  const notNow = new Set();

  function counts(f) {
    const parts = [];
    if (f.shown) parts.push(f.shown + " shared");
    if (f.names_hidden) parts.push(f.names_hidden + " shared with names hidden");
    if (f.summarised) parts.push(f.summarised + " as a short summary");
    if (f.hidden) parts.push(f.hidden + " hidden");
    if (f.left_out) parts.push(f.left_out + " never sent");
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
      return el("p", { class: "t12 rv-saved", role: "status" }, "Saved. Your AI gets this from its next session. ",
        el("a", { href: "#privacy" + (connection ? "/" + encodeURIComponent(connection) : "") }, "See it in Privacy"));
    }

    function suggestions() {
      const list = v.suggestions.filter((s) => !notNow.has(s.connection + "\u0000" + s.field));
      if (!list.length) return null;
      return el("div", { class: "stack s8 rv-look" },
        el("h3", { class: "w500 t13" }, "Worth a look"),
        list.map((s) => {
          const key = s.connection + "\u0000" + s.field;
          const label = s.do === "hide" ? "Always hide this" : "Fine to share";
          const go = el("button", { type: "button", class: "btn sm" }, label);
          go.addEventListener("click", () => apply({ connection: s.connection, field: s.field, do: s.do }, label));
          const later = el("button", { type: "button", class: "btn sm quiet" }, "Not now");
          later.addEventListener("click", () => { notNow.add(key); draw(); });
          return el("div", { class: "rl" },
            el("div", { class: "stack s4 flex1" },
              el("span", {}, el("span", { class: "mono" }, s.field), el("span", { class: "faint" }, " on " + s.system)),
              el("span", { class: "faint t12" }, s.why)),
            go, later);
        }));
    }

    function changeMenu(sys, f, row) {
      const pick = el("div", { class: "stack s8 rv-menu" });
      const step1 = () => {
        const hide = el("button", { type: "button", class: "btn sm" }, "Always hide this");
        const share = el("button", { type: "button", class: "btn sm" }, "Fine to share");
        hide.addEventListener("click", () => step2("hide"));
        share.addEventListener("click", () => step2("share"));
        const cancel = el("button", { type: "button", class: "btn sm quiet" }, "Cancel");
        cancel.addEventListener("click", () => pick.remove());
        const canShare = f.share.ok || f.share_everywhere.ok;
        share.disabled = !canShare;
        pick.replaceChildren(el("div", { class: "hrow" }, hide, share, cancel));
        if (!canShare) pick.append(el("p", { class: "faint t12" }, f.share.why || f.share_everywhere.why));
      };
      const step2 = (doWhat) => {
        const one = doWhat === "hide" ? f.hide : f.share;
        const all = doWhat === "hide" ? f.hide_everywhere : f.share_everywhere;
        const what = doWhat === "hide" ? "Always hide this" : "Fine to share";
        const only = el("button", { type: "button", class: "btn sm", disabled: !one.ok }, "Only on " + sys.name);
        const every = el("button", { type: "button", class: "btn sm", disabled: !all.ok }, "On every system");
        only.addEventListener("click", () => apply({ connection: sys.connection, field: f.field, do: doWhat }, what));
        every.addEventListener("click", () => apply({ connection: sys.connection, field: f.field, do: doWhat, everywhere: true }, what));
        const back = el("button", { type: "button", class: "btn sm quiet" }, "Back");
        back.addEventListener("click", step1);
        pick.replaceChildren(
          el("p", { class: "t12" }, what + ": where?"),
          el("div", { class: "hrow" }, only, every, back));
        if (!one.ok) pick.append(el("p", { class: "faint t12" }, one.why));
        pick.append(el("p", { class: "faint t12" }, all.ok ? "On every system replaces this field’s choices on each system." : all.why));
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
        el("span", { class: "faint t12" }, plural(sys.fields.length, "field") + " · " + counts(sum))),
        ...sys.fields.map((f) => {
          const change = el("button", { type: "button", class: "btn sm quiet" }, "Change");
          const row = el("div", { class: "rl rv-row" },
            el("div", { class: "stack s4 flex1" },
              el("span", { class: "mono" }, f.field),
              f.description ? el("span", { class: "faint t12" }, f.description) : null),
            el("div", { class: "stack s4 rv-got" },
              el("span", {}, NOW[f.now] || NOW.hidden),
              el("span", { class: "faint t12" }, "This session: " + counts(f))),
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
      const line = "Your AI saw " + plural(total, "detail") + " from " + plural(v.systems.length, "system") + ". " +
        v.hidden + (v.hidden === 1 ? " was" : " were") + " hidden and " + v.left_out + (v.left_out === 1 ? " was" : " were") + " never sent.";
      const look = suggestions();
      box.open = box.open || !!look || !!saved;
      box.replaceChildren(
        el("summary", { class: "stack s4" },
          el("span", { class: "h2" }, "What your AI saw"),
          el("span", { class: "faint t125 rv-sum" }, line)),
        el("div", { class: "stack s14 mt8" },
          look,
          v.systems.map(system),
          el("p", { class: "faint t12" }, "Hidden details reach your AI as stand-ins, such as [name 1], which only this computer can fill in. " +
            "A change applies from your AI’s next session; sessions already running keep what they had.")));
    }
    draw();
    return box;
  }

  window.SessionReview = { panel };
})();
