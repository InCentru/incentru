/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// InCentru Cloud: join an organisation, choose which connections to bring, restore the key.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, initials } = window.App;

  let lastJoin = null; // the answer to the most recent join, shown once

  const step = (num, ...children) => el("div", { class: "cstep" }, num, el("div", { class: "flex1 stack s6" }, ...children));
  const doneMark = () => el("span", { class: "num sm done", "aria-label": "Done" }, icon("check", 12, 2.4));
  const nowMark = (n) => el("span", { class: "num sm now", "aria-label": "Current step" }, String(n));
  const todoMark = (n) => el("span", { class: "num sm", "aria-label": "Later step" }, String(n));
  const facts = (pairs) => el("div", {}, pairs.filter((p) => p[1]).map(([k, v]) =>
    el("p", { class: "row" }, el("span", { class: "mute grow" }, k), el("span", { class: "mono val" }, v))));

  const OPEN = ["undecided", "declined", "refused"];

  // choices lists the local connections that have not been brought, each as Bring it or Keep here.
  async function choices(o) {
    const list = (await api("GET", "/api/connections")) || [];
    const open = list.filter((c) => OPEN.includes(c.import));
    if (open.length === 0) return null;
    const picks = open.map((c) => ({ c, bring: c.import === "undecided" ? !!o.import_default : false, personal: true }));
    const box = el("div", { class: "stack s6" });
    const saveBtn = el("button", { type: "button", class: "btn pri" }, "Save choices");
    const draw = () => box.replaceChildren(el("div", { class: "mt6" }, picks.map((p) => {
      const seg = el("span", { class: "seg", role: "group", "aria-label": p.c.name },
        [["Bring it", true], ["Keep here", false]].map(([label, val]) => {
          const b = el("button", { type: "button", "aria-pressed": String(p.bring === val) }, label);
          b.addEventListener("click", () => { p.bring = val; draw(); });
          return b;
        }));
      const own = el("input", { type: "checkbox", checked: p.personal, id: "own-" + p.c.name });
      own.addEventListener("change", () => { p.personal = own.checked; });
      return el("div", { class: "cr" },
        el("span", { class: "mk" }, initials(p.c.connector)),
        el("span", { class: "flex1" }, el("span", { class: "mono t13" }, p.c.name), el("br"),
          p.c.import === "refused"
            ? el("span", { class: "bad-text t12" }, "Refused: " + p.c.import_problem)
            : el("span", { class: "faint t12" }, p.c.connector)),
        p.bring ? el("label", { class: "check", for: "own-" + p.c.name }, own, "Signs in with my own credentials") : null,
        seg);
    })), el("p", { class: "faint t12" }, "Administrators can replace personal credentials with a service account."),
    el("div", { class: "hrow mt6" }, saveBtn));
    draw();
    saveBtn.addEventListener("click", async () => {
      saveBtn.disabled = true;
      try {
        await api("POST", "/api/imports", { choices: picks.map((p) => ({ name: p.c.name, import: p.bring, personal: p.personal })) });
        box.replaceChildren(el("p", { class: "faint t13" },
          "Chosen. The node sends them when ", el("span", { class: "mono" }, "incentru up"), " runs and holds the organisation's key; the Connections screen shows how each stands."));
        await window.App.refreshOverview();
      } catch (e) {
        box.append(errorBox(e.message));
        saveBtn.disabled = false;
      }
    });
    return box;
  }

  function choiceStep(num, o, body) {
    return step(num, el("p", { class: "w500" }, "Choose which connections to bring"),
      el("p", { class: "mute t13" }, "Brought connections can be used by your organisation’s workflows. Their passwords travel sealed and InCentru never sees them. The rest stay on this machine only."),
      body);
  }

  async function joinPanel(o) {
    const head = el("div", { class: "pad-xl" },
      el("h2", { id: "join", class: "h2 lg" }, "Join your organisation"),
      el("p", { class: "mute t13 mt4" }, "This machine becomes one of your organisation’s nodes. Everything here keeps working."));
    const key = el("input", { class: "in", id: "key", type: "password", autocomplete: "off", spellcheck: false, autocapitalize: "off", placeholder: "Paste the setup key" });
    const name = el("input", { class: "in", id: "nm", autocomplete: "off", placeholder: "my-machine" });
    const out = el("div", { class: "stack" });
    const joinBtn = el("button", { type: "button", class: "btn pri" }, "Join");
    const pane = el("section", { class: "pnl w-wide", "aria-labelledby": "join" });

    const first = step(nowMark(1),
      el("div", { class: "fgrid" },
        el("div", { class: "fl" }, el("label", { for: "key" }, "Setup key"), key),
        el("div", { class: "fl" }, el("label", { for: "nm" }, "Name for this machine"), name),
        el("p", { class: "faint t13 full" }, "The key works once and comes from an administrator you trust.")));
    const second = choiceStep(todoMark(2), o, el("p", { class: "faint t125" }, "Your connections appear here once you have joined."));
    const foot = el("div", { class: "foot" },
      el("span", { class: "faint t125 flex1" }, "AI masking then follows the organisation’s settings, never looser than this machine’s minimum."), joinBtn);
    pane.append(head, first, second, out, foot);

    joinBtn.addEventListener("click", async () => {
      const setupKey = key.value.trim();
      joinBtn.disabled = true;
      joinBtn.textContent = "Joining…";
      out.replaceChildren();
      try {
        lastJoin = await api("POST", "/api/join", { setup_key: setupKey, name: name.value.trim() });
        key.value = "";
        toast("Joined.");
        window.App.route();
        return;
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
      key.value = "";
      joinBtn.disabled = false;
      joinBtn.textContent = "Join";
    });
    return pane;
  }

  async function nodePanel(o) {
    const pane = el("section", { class: "pnl w-wide", "aria-labelledby": "join" },
      el("div", { class: "pad-xl" },
        el("h2", { id: "join", class: "h2 lg" }, "Your organisation"),
        el("p", { class: "mute t13 mt4" }, "This machine is one of your organisation’s nodes. Everything here keeps working.")));
    const j = lastJoin;
    lastJoin = null;
    const info = [step(doneMark(), facts([
      ["Organisation id", o.org_id], ["Node id", o.agent_id], ["Name", o.agent_name], ["Control plane", o.control_plane],
    ]))];
    if (j && j.admins_code) {
      info[0].lastChild.append(el("p", { class: "faint t125" }, "Administrators’ code " + j.admins_code + ": check it matches the one your administrator gave you."));
    }
    if (j && j.next) info[0].lastChild.append(el("p", { class: "mute t13" }, j.next));
    pane.append(...info);
    if (o.import_blocked) {
      pane.append(step(nowMark(2), el("p", { class: "mute t13" }, o.import_blocked)));
    } else if (o.imports_undecided > 0) {
      const body = await choices(o);
      if (body) pane.append(choiceStep(nowMark(2), o, body));
    }
    return pane;
  }

  // recover restores the organisation key from the recovery kit. The kit goes to the node once and
  // is never kept: not in storage, and the field is cleared after each try.
  function recover() {
    const kit = el("input", {
      type: "text", class: "in", id: "kit", name: "recovery-kit", autocomplete: "off", spellcheck: false,
      autocapitalize: "off", autocorrect: "off", "data-lpignore": "true", "data-1p-ignore": "true",
      placeholder: "Type the recovery kit",
    });
    const restore = el("button", { type: "button", class: "btn" }, "Restore");
    const out = el("div", { class: "stack" });
    restore.addEventListener("click", async () => {
      const text = kit.value.trim();
      kit.value = "";
      out.replaceChildren();
      if (!text) { out.replaceChildren(errorBox("type the recovery kit")); return; }
      if (!/^[\x20-\x7e]+$/.test(text)) {
        out.replaceChildren(errorBox("a recovery kit is one line of letters, digits and dashes"));
        return;
      }
      restore.disabled = true;
      restore.textContent = "Restoring…";
      try {
        const r = await api("POST", "/api/recover", { kit: btoa(text) });
        out.replaceChildren(el("p", { class: "t13" }, "Restored the org key: this node holds it and the control plane has its copy. Key id " + r.key_id + "."));
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
      restore.disabled = false;
      restore.textContent = "Restore";
    });
    return el("details", { class: "pnl pad" },
      el("summary", {}, icon("chevron", 13, 2), "Restore the organisation key"),
      el("div", { class: "stack s10 mt8" },
        el("p", { class: "mute t13" }, "Only when every node that held the key is gone. Type the recovery kit here; it never goes to disk or to InCentru."),
        el("div", { class: "fl" }, el("label", { for: "kit" }, "Recovery kit"), kit,
          el("span", { class: "faint t12" }, "The node must be running (incentru up).")),
        el("div", {}, restore), out));
  }

  async function render(arg, ctx) {
    const o = await window.App.refreshOverview();
    ctx.header({ title: "InCentru Cloud", sub: "Optional. incentru keeps working on its own." });
    const main = o.enrolled ? await nodePanel(o) : await joinPanel(o);
    const why = el("section", { class: "pnl pad stack", "aria-labelledby": "why" },
      el("h2", { id: "why", class: "h2" }, "What the cloud adds"),
      el("p", { class: "li" }, icon("flow", 15, 1.7), el("span", {}, "Workflows that run on a schedule or a form, without spending AI tokens")),
      el("p", { class: "li" }, icon("page", 15, 1.7), el("span", {}, "Pages your colleagues can use, with approvals")),
      el("p", { class: "li" }, icon("stack", 15, 1.7), el("span", {}, "Many machines, one team, one audit log")),
      el("p", { class: "faint t125" }, "Your data and passwords stay on your machines, as they do now."),
      el("p", { class: "t13" }, "No organisation yet? Join the waitlist at ", el("span", { class: "mono ul" }, "incentru.com"), "."));
    return el("div", { class: "cols" }, main, el("aside", { class: "w-side stack" }, why, recover()));
  }

  window.Screens.cloud = { render };
})();
