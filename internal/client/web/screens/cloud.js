/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// InCentru Cloud: check the way there, join an organisation, choose which connections to bring,
// keep the node connected, let the AI tool run the organisation's workflows, pin the
// administrators' keys, restore the key and leave.
(function () {
  "use strict";
  const { el, icon, api, toast, errorBox, logoMark, connectionsChanged, codeRow } = window.App;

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
        logoMark(p.c.logo, p.c.connector),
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
        connectionsChanged();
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
      el("p", { class: "mute t13" }, "Brought connections can be used by your organisation’s workflows. Their passwords travel encrypted and InCentru never sees them. The rest stay on this computer only."),
      body);
  }

  async function joinPanel(o) {
    const head = el("div", { class: "pad-xl" },
      el("h2", { id: "join", class: "h2 lg" }, "Join your organisation"),
      el("p", { class: "mute t13 mt4" }, "This computer becomes one of your organisation’s nodes. Everything here keeps working."));
    const key = el("input", { class: "in", id: "key", type: "password", autocomplete: "off", spellcheck: false, autocapitalize: "off", placeholder: "Paste the setup key" });
    const name = el("input", { class: "in", id: "nm", autocomplete: "off", placeholder: "my-machine" });
    const out = el("div", { class: "stack" });
    const joinBtn = el("button", { type: "button", class: "btn pri" }, "Join");
    const checkBtn = el("button", { type: "button", class: "btn" }, "Check this computer can reach it");
    checkBtn.addEventListener("click", async () => {
      checkBtn.disabled = true;
      out.replaceChildren(el("p", { class: "faint t13" }, "Checking…"));
      try {
        const r = await api("POST", "/api/preflight", { setup_key: key.value.trim() });
        out.replaceChildren(el("p", { class: "t13" }, r.ok ? "This computer can reach " + r.target + "." : "This computer cannot reach " + r.target + " as it should:"),
          el("pre", { class: "term" }, r.text));
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
      checkBtn.disabled = false;
    });
    const pane = el("section", { class: "pnl w-wide", "aria-labelledby": "join" });

    const first = step(nowMark(1),
      el("div", { class: "fgrid" },
        el("div", { class: "fl" }, el("label", { for: "key" }, "Setup key"), key),
        el("div", { class: "fl" }, el("label", { for: "nm" }, "Name for this computer"), name),
        el("p", { class: "faint t13 full" }, "The key works once and comes from an administrator you trust.")));
    const second = choiceStep(todoMark(2), o, el("p", { class: "faint t125" }, "Your connections appear here once you have joined."));
    const foot = el("div", { class: "foot" },
      el("span", { class: "faint t125 flex1" }, "AI masking then follows the organisation’s settings, never looser than this computer’s minimum."), checkBtn, joinBtn);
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
        el("p", { class: "mute t13 mt4" }, "This computer is one of your organisation’s nodes. Everything here keeps working.")));
    const j = lastJoin;
    lastJoin = null;
    const info = [step(doneMark(), facts([
      ["Organisation id", o.org_id], ["Node id", o.agent_id], ["Name", o.agent_name], ["InCentru Cloud", o.control_plane],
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
    pane.append(await stayConnected());
    return pane;
  }

  // stayConnected runs `incentru up` in the background for this user, so the node stays
  // connected; where an administrator runs it, it says how.
  async function stayConnected() {
    const box = el("div", { class: "pad-xl stack s10" });
    const draw = (n) => {
      const seg = el("span", { class: "seg", role: "group", "aria-label": "Stay connected" },
        [["On", true], ["Off", false]].map(([label, val]) => el("button", {
          type: "button", "aria-pressed": String(n.on === val), disabled: !!n.problem,
          on: { click: async (e) => {
            e.currentTarget.disabled = true;
            try { draw(await api("PUT", "/api/node", { on: val })); toast(val ? "The node stays connected" : "The node no longer runs in the background"); } catch (err) { toast(err.message, true); draw(n); }
          } },
        }, label)));
      box.replaceChildren(
        el("div", { class: "hrow" }, el("span", { class: "grow" }, el("span", { class: "w500" }, "Stay connected"), el("br"),
          el("span", { class: "mute t13" }, "Runs incentru up in the background for you, at every sign-in, so the organisation reaches this computer.")), seg),
        el("p", { class: "faint t125" }, n.status),
        n.problem ? el("p", { class: "faint t125" }, n.problem) : null,
        n.command ? codeRow(n.command) : null);
    };
    try { draw(await api("GET", "/api/node")); } catch (e) { box.replaceChildren(errorBox(e.message)); }
    return box;
  }

  // trust pins the node to the administrators' keys by the fingerprint the console shows.
  function trust() {
    const fp = el("input", { class: "in", id: "fp", autocomplete: "off", spellcheck: false, placeholder: "32 hex characters" });
    const pin = el("button", { type: "button", class: "btn" }, "Pin");
    const out = el("div", { class: "stack" });
    pin.addEventListener("click", async () => {
      pin.disabled = true;
      try {
        const r = await api("POST", "/api/trust", { fingerprint: fp.value });
        out.replaceChildren(el("p", { class: "t13" }, "Pinned, code " + r.code + ". Compare it with the code an administrator sees in the console."));
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
      pin.disabled = false;
    });
    return el("details", { class: "pnl pad" },
      el("summary", {}, icon("chevron", 13, 2), "Pin the administrators’ keys"),
      el("div", { class: "stack s10 mt8" },
        el("p", { class: "mute t13" }, "Until it is pinned, this node encrypts for no member device. The fingerprint is in the console under Organisation → Security → Member approvals. A pin only moves forward."),
        el("div", { class: "fl" }, el("label", { for: "fp" }, "Fingerprint"), fp,
          el("span", { class: "faint t12" }, "The node must be running (incentru up).")),
        el("div", {}, pin), out));
  }

  // leave takes the machine out of the organisation, once its name is typed.
  function leave(o) {
    const name = o.agent_name || o.agent_id;
    const typed = el("input", { class: "in", id: "lv", autocomplete: "off", spellcheck: false, placeholder: name });
    const go = el("button", { type: "button", class: "btn danger", disabled: true }, "Leave the organisation");
    typed.addEventListener("input", () => { go.disabled = typed.value.trim() !== name; });
    const out = el("div", { class: "stack" });
    go.addEventListener("click", async () => {
      go.disabled = true;
      try {
        await api("POST", "/api/leave", { confirm: typed.value.trim() });
        toast("This computer has left the organisation.");
        window.App.route();
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
        go.disabled = false;
      }
    });
    return el("details", { class: "pnl pad" },
      el("summary", {}, icon("chevron", 13, 2), "Leave the organisation"),
      el("div", { class: "stack s10 mt8" },
        el("p", { class: "mute t13" }, "Stops the node and deletes what joining wrote on this computer: its identity, the administrators’ keys, the organisation’s locks and masking, and the encrypted run history. Your connections and settings stay, on this computer only."),
        el("p", { class: "mute t13" }, "The organisation still lists this computer until an administrator removes it. If no other machine holds the organisation’s key, keep its recovery kit: without it the key is lost."),
        el("div", { class: "fl" }, el("label", { for: "lv" }, "Type " + name + " to confirm"), typed),
        el("div", {}, go), out));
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
        out.replaceChildren(el("p", { class: "t13" }, "Restored the org key: this node holds it and InCentru Cloud has its copy. Key id " + r.key_id + "."));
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

  // workflows sets InCentru Cloud's address and API token the AI tool runs the organisation's workflows
  // with, through incentru. The token is never shown again: the field is cleared after each try.
  // The panel shows at once and fills in when InCentru Cloud has answered.
  function workflows() {
    const box = el("div", { class: "stack s10 mt8" });
    const draw = (w, problem) => {
      const url = el("input", { class: "in mono", id: "wfu", autocomplete: "off", spellcheck: false,
        value: w.url || w.default_url || "", placeholder: "InCentru Cloud’s API address" });
      const token = el("input", { type: "password", class: "in mono", id: "wft", autocomplete: "off", spellcheck: false,
        "data-lpignore": "true", "data-1p-ignore": "true",
        placeholder: w.set ? "Leave empty to keep the stored token" : "inc_pat_…" });
      const out = el("div", { class: "stack" });
      const save = el("button", { type: "button", class: "btn" }, "Save");
      const remove = w.set ? el("button", { type: "button", class: "btn quiet" }, "Remove") : null;
      save.addEventListener("click", async () => {
        const t = token.value.trim();
        token.value = "";
        save.disabled = true;
        out.replaceChildren();
        try {
          draw(await api("PUT", "/api/workflows", { url: url.value.trim(), token: t }));
          toast("The AI tool can run the organisation’s workflows");
        } catch (e) {
          save.disabled = false;
          out.replaceChildren(errorBox(e.message));
        }
      });
      if (remove) remove.addEventListener("click", async () => {
        remove.disabled = true;
        try {
          await api("DELETE", "/api/workflows");
          draw({ set: false, default_url: w.default_url });
        } catch (e) {
          remove.disabled = false;
          out.replaceChildren(errorBox(e.message));
        }
      });
      const state = w.set
        ? (w.username ? el("p", { class: "t13" }, "Runs start as " + w.username + ".") : null)
        : el("p", { class: "mute t13" }, "Not set: the AI tool sees this computer’s connections only.");
      box.replaceChildren(
        el("p", { class: "mute t13" }, "Lets the AI tool list and run the organisation’s workflows as you. Where the organisation encrypts run inputs, they are encrypted to its intake node before they leave this computer, and results are opened here, by the running node, and masked like any other answer."),
        state,
        w.problem || problem ? el("p", { class: "bad-text t12" }, w.problem || problem) : null,
        el("div", { class: "fl" }, el("label", { for: "wfu" }, "InCentru Cloud"), url),
        el("div", { class: "fl" }, el("label", { for: "wft" }, "API token"), token,
          el("span", { class: "faint t12" }, "Create one on the console’s Tokens page.")),
        el("div", { class: "hrow" }, save, remove), out);
    };
    box.replaceChildren(el("p", { class: "faint t12" }, "Checking with InCentru Cloud…"));
    api("GET", "/api/workflows").then((w) => draw(w), (e) => draw({ set: false }, e.message));
    return el("details", { class: "pnl pad" },
      el("summary", {}, icon("chevron", 13, 2), "Workflows from your AI tool"), box);
  }

  // soon is the screen of a machine that has not joined an organisation: what InCentru Cloud
  // adds, with links to its page and its waitlist.
  function soon(o) {
    const out = { target: "_blank", rel: "noopener noreferrer" };
    return el("section", { class: "pnl pad-xl stack soon", "aria-labelledby": "soon" },
      el("span", { class: "tag" }, "Not open yet"),
      el("h2", { id: "soon", class: "h2 lg" }, "InCentru Cloud is on its way"),
      el("p", { class: "mute" }, "incentru already works on its own, on this computer. InCentru Cloud will add what a team needs on top of it:"),
      el("p", { class: "li" }, icon("flow", 15, 1.7), el("span", {}, "Workflows that run on a schedule or a form, without spending AI tokens")),
      el("p", { class: "li" }, icon("page", 15, 1.7), el("span", {}, "Pages your colleagues can use, with approvals")),
      el("p", { class: "li" }, icon("stack", 15, 1.7), el("span", {}, "Many machines, one team, one audit log")),
      el("p", { class: "faint t125" }, "Your data and passwords will stay on your machines, as they do now."),
      el("div", { class: "hrow" },
        el("a", Object.assign({ class: "btn pri", href: o.waitlist }, out), "Join the waitlist"),
        el("a", Object.assign({ class: "btn", href: o.cloud_page }, out), "Read about InCentru Cloud")));
  }

  async function render(arg, ctx) {
    const o = await window.App.refreshOverview();
    ctx.header({ title: "InCentru Cloud", sub: "Optional. incentru keeps working on its own." });
    if (!o.enrolled) return soon(o);
    const main = o.enrolled ? await nodePanel(o) : await joinPanel(o);
    const why = el("section", { class: "pnl pad stack", "aria-labelledby": "why" },
      el("h2", { id: "why", class: "h2" }, "What the cloud adds"),
      el("p", { class: "li" }, icon("flow", 15, 1.7), el("span", {}, "Workflows that run on a schedule or a form, without spending AI tokens")),
      el("p", { class: "li" }, icon("page", 15, 1.7), el("span", {}, "Pages your colleagues can use, with approvals")),
      el("p", { class: "li" }, icon("stack", 15, 1.7), el("span", {}, "Many machines, one team, one audit log")),
      el("p", { class: "faint t125" }, "Your data and passwords stay on your machines, as they do now."),
      el("p", { class: "t13" }, "No organisation yet? Join the waitlist at ", el("span", { class: "mono ul" }, "incentru.com"), "."));
    const wf = workflows();
    const side = o.enrolled ? [why, wf, trust(), recover(), leave(o)] : [why, wf, recover()];
    return el("div", { class: "cols" }, main, el("aside", { class: "w-side stack" }, side));
  }

  window.Screens.cloud = { render };
})();
