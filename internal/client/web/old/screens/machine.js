/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Settings: the version and how incentru runs here, updates, the background Client, approving
// changes from a phone, the address it may also be opened at, notifications, and the locks with
// who set each one. What is kept here and for how long is on the "Your data" page.
(function () {
  "use strict";
  const { el, api, toast, codeRow, errorBox, shortDate, trialPanel } = window.App;

  const row = (k, v) => el("p", { class: "row" }, el("span", { class: "mute grow" }, k), el("span", { class: "val" }, v));

  // busy disables a button while fn runs, and shows a failure as a toast.
  async function busy(btn, fn) {
    btn.disabled = true;
    try { await fn(); } catch (e) { toast(e.message, true); } finally { btn.disabled = false; }
  }

  function statusPanel(m) {
    const rows = [
      row(t("Version"), m.version + " · " + m.platform),
      row(t("Running here"), m.node),
      row(t("Kept in"), el("span", { class: "mono" }, m.state_dir)),
    ];
    if (m.enrolled) {
      rows.push(row(t("Name"), m.agent_name || m.agent_id));
      rows.push(row(t("InCentru Cloud"), el("span", { class: "mono" }, m.control_plane)));
      if (m.certificate_until) rows.push(row(t("Connection valid until"), new Date(m.certificate_until).toLocaleDateString()));
      rows.push(row(t("Administrators"), m.admins));
    }
    const result = el("div", { class: "stack s6", role: "status" });
    const check = el("button", { type: "button", class: "btn", id: "mcheck" }, t("Check for updates"));
    check.addEventListener("click", () => busy(check, async () => {
      result.replaceChildren(el("p", { class: "faint t13" }, t("Checking…")));
      try {
        const u = await api("POST", "/api/machine/check-update");
        result.replaceChildren(
          el("p", { class: "t13" }, u.newer ? t("InCentru {latest} is available (you have {current}).", { latest: u.latest, current: u.current }) : t("You have the latest version, {current}.", { current: u.current })),
          u.newer ? el("p", { class: "mute t13" }, u.how) : null,
          u.can_apply ? applyButton(u.latest, result) : null,
          u.command ? codeRow(u.command) : null);
      } catch (e) {
        result.replaceChildren(errorBox(e.message));
      }
    }));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mst" },
      el("h2", { id: "mst", class: "h2" }, t("incentru on this computer")),
      el("div", {}, rows),
      el("p", { class: "faint t125" }, t("Updates: {how}", { how: m.update })),
      el("div", { class: "hrow" }, check, el("span", { class: "faint t125" }, t("Only when you click: InCentru asks which version is the latest."))),
      result);
  }

  // applyButton installs the latest release in the state directory; the Client then restarts
  // into it and the page reloads once it answers with the new version.
  function applyButton(latest, result) {
    const btn = el("button", { type: "button", class: "btn" }, t("Update to {version}", { version: latest }));
    btn.addEventListener("click", () => busy(btn, () => installUpdate(latest, result)));
    return el("div", { class: "hrow" }, btn);
  }

  // installUpdate downloads and installs latest, showing how it goes in result.
  async function installUpdate(latest, result) {
    result.replaceChildren(el("p", { class: "faint t13" }, t("Downloading and checking {version}…", { version: latest })));
    let r;
    try {
      r = await api("POST", "/api/machine/update");
    } catch (e) {
      result.replaceChildren(errorBox(e.message));
      return;
    }
    const note = r.note ? el("p", { class: "mute t13" }, r.note) : null;
    if (!r.restarting) {
      result.replaceChildren(el("p", { class: "t13" }, t("InCentru {version} is installed.", { version: r.version })), note);
      return;
    }
    result.replaceChildren(el("p", { class: "t13" }, t("Restarting InCentru…")), note);
    for (let i = 0; i < 60; i++) {
      await new Promise((done) => setTimeout(done, 1000));
      try {
        const m = await api("GET", "/api/machine");
        if (m.version === r.version) { location.reload(); return; }
      } catch (e) { /* the Client is restarting */ }
    }
    result.replaceChildren(errorBox(t("InCentru did not restart. Open it again from your apps.")));
  }

  // pausePanel turns AI access off and on again: while it is paused, AI tools can call nothing.
  function pausePanel() {
    const paused = !!(window.App.overview() || {}).paused;
    const seg = el("span", { class: "seg", role: "group", "aria-label": t("Pause AI access") },
      el("button", { type: "button", "aria-pressed": String(!paused), on: { click: (e) => busy(e.currentTarget, () => window.App.setPaused(false)) } }, t("On")),
      el("button", { type: "button", "aria-pressed": String(paused), on: { click: (e) => busy(e.currentTarget, () => window.App.setPaused(true)) } }, t("Paused")));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mpause" },
      el("h2", { id: "mpause", class: "h2" }, t("Pause AI access")),
      el("div", { class: "hrow" }, el("span", { class: "grow t13" }, t("AI access")), seg),
      el("p", { class: "faint t125" }, t("While AI access is paused, your AI tool can't use any of your systems. Nothing else changes, and you can resume at any time.")));
  }

  function runningPanel(m) {
    const seg = el("span", { class: "seg", role: "group", "aria-label": t("Run the Client at sign-in") });
    const msg = el("div", { class: "stack s6", role: "status" });
    const set = (on) => async (e) => busy(e.currentTarget, async () => {
      const r = await api("PUT", "/api/machine/background", { on });
      msg.replaceChildren(el("p", { class: "mute t13" }, r.message));
      draw(r.background);
      if (r.closing && on) setTimeout(() => location.reload(), 5000);
    });
    const draw = (onNow) => {
      seg.replaceChildren(
        el("button", { type: "button", "aria-pressed": String(onNow), disabled: !!m.background_problem, on: { click: set(true) } }, t("On")),
        el("button", { type: "button", "aria-pressed": String(!onNow), disabled: !!m.background_problem, on: { click: set(false) } }, t("Off")));
    };
    draw(m.background);
    const service = m.system_service
      ? (m.system_service_active ? t("Installed and running") : t("Installed, not running"))
      : t("Not installed");
    // Run by the incentru app, the switch is whether the app starts when the owner signs in.
    const title = m.desktop ? t("Start incentru when you sign in") : t("Running in the background");
    const line = m.desktop ? t("incentru opens in the background when you sign in, so it can tell you when something needs you.")
      : t("Run the Client at sign-in, so links from AI sessions open");
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mrun" },
      el("h2", { id: "mrun", class: "h2" }, title),
      el("div", { class: "hrow" }, el("span", { class: "grow t13" }, line), seg),
      m.background_problem ? el("p", { class: "faint t125" }, m.background_problem) : null,
      msg,
      // The system service connects this computer to InCentru Cloud, so it shows once this
      // computer joined an organisation or has the service.
      m.enrolled || m.system_service ? [
        el("p", { class: "row" }, el("span", { class: "mute grow" }, t("System service for InCentru Cloud")), el("span", { class: "val" }, service)),
        el("p", { class: "faint t125" }, t("The system service runs incentru up for the whole machine, connected to InCentru Cloud. Installing or removing it needs an administrator, in a terminal:")),
        codeRow(m.service_command)] : null);
  }

  // saveAddress sets the other address and redraws Settings, whose panels both show it.
  async function saveAddress(host) {
    const r = await api("PUT", "/api/machine/address", { host });
    toast(r.client_host ? t("The Client also listens on {address}", { address: r.client_host }) : t("The Client listens on this computer only"));
    window.App.route();
  }

  // phonePanel lets a phone on the same network approve or reject changes: it signs in with a
  // code shown here and can then see only the changes waiting for approval. addrs is the
  // answer of GET /api/machine/addresses, still on its way.
  function phonePanel(m, addrs) {
    const pick = el("select", { class: "in", "aria-label": t("Address of this computer on your network") });
    const save = el("button", { type: "button", class: "btn" }, t("Save"));
    const show = el("button", { type: "button", class: "btn pri" }, t("Show a code for your phone"));
    const code = el("div", { class: "stack s6", role: "status" });
    const count = el("span", { class: "val" }, "…");
    const signOut = el("button", { type: "button", class: "btn sm danger", disabled: true }, t("Sign them all out"));
    const drawCount = (n) => {
      count.textContent = String(n);
      signOut.disabled = !n;
    };
    const none = el("p", { class: "faint t125", hidden: true },
      t("This computer has no address on a home or office network right now. If it has one this list misses, type it under Open from another device."));
    const choose = el("div", { class: "hrow" }, pick, save);
    addrs.then((a) => {
      const list = (a && a.addresses) || [];
      const options = m.client_host && !list.includes(m.client_host) ? [m.client_host, ...list] : list;
      pick.replaceChildren(...options.map((ip) => el("option", { value: ip, selected: ip === m.client_host }, ip)));
      choose.hidden = !options.length;
      none.hidden = !!options.length;
      drawCount((a && a.approval_devices) || 0);
    });
    save.addEventListener("click", () => busy(save, () => saveAddress(pick.value)));
    show.hidden = !m.client_host;
    show.addEventListener("click", () => busy(show, async () => {
      const r = await api("POST", "/api/machine/address/link", { scope: "approvals" });
      code.replaceChildren(
        el("img", { class: "qr", src: r.qr, alt: t("A code to scan with your phone's camera"), width: 240, height: 240 }),
        el("p", { class: "t13" }, t("Scan it with your phone's camera. It works once, for 10 minutes.")),
        el("p", { class: "faint t125" }, t("Or open this link on the phone:")),
        codeRow(r.url));
    }));
    signOut.addEventListener("click", () => busy(signOut, async () => {
      const r = await api("DELETE", "/api/machine/address/sessions?scope=approvals");
      toast(r.signed_out ? tn(r.signed_out, "{n} phone signed out", "{n} phones signed out") : t("No phone was signed in"));
      drawCount(0);
    }));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mphone" },
      el("h2", { id: "mphone", class: "h2" }, t("Approve from your phone")),
      el("p", { class: "mute t13" }, t("Approve or reject changes from your phone, on the same network as this computer. The phone sees only the changes waiting for you, nothing else.")),
      choose, none,
      m.client_host ? null : el("p", { class: "faint t125" }, t("Choose the address this computer has on your network, then save.")),
      show, code,
      el("p", { class: "row" }, el("span", { class: "mute grow" }, t("Phones that can approve")), count),
      el("div", { class: "hrow" }, signOut),
      el("p", { class: "faint t125" }, t("Anyone on this network who can see its traffic could see what you approve. Use it on your home or office network, not on public Wi-Fi.")));
  }

  // addressPanel lets the Client listen on one more address of this computer, so a browser on
  // another device on that network can open it with a one-time link. The addresses this
  // computer has are offered as suggestions; any other can be typed.
  function addressPanel(m, addrs) {
    const options = el("datalist", { id: "maddr-list" });
    const input = el("input", { class: "in", type: "text", value: m.client_host || "", placeholder: "192.168.1.20",
      "aria-label": t("Address of this computer"), spellcheck: false, autocomplete: "off", list: "maddr-list" });
    addrs.then((a) => options.replaceChildren(...((a && a.addresses) || []).map((ip) => el("option", { value: ip }))));
    const save = el("button", { type: "button", class: "btn" }, t("Save"));
    const out = el("div", { class: "stack s6", role: "status" });
    const linkBtn = el("button", { type: "button", class: "btn" }, t("Make a link for another device"));
    const drawLink = (host) => { linkBtn.hidden = !host; };
    save.addEventListener("click", () => busy(save, () => saveAddress(input.value.trim())));
    linkBtn.addEventListener("click", () => busy(linkBtn, async () => {
      const r = await api("POST", "/api/machine/address/link");
      out.replaceChildren(
        el("p", { class: "faint t125" }, t("Open it on the other device within 10 minutes. It works once.")),
        codeRow(r.url));
    }));
    drawLink(m.client_host);
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "maddr" },
      el("h2", { id: "maddr", class: "h2" }, t("Open from another device")),
      el("p", { class: "mute t13" }, t("The Client listens on this computer only. To open it from another device, give an address this computer has on a network you trust. Leave it empty to keep it here.")),
      el("div", { class: "hrow" }, input, options, save),
      el("p", { class: "faint t125" }, t("Anyone on that network with a link can see your data in full, and the connection is not encrypted. Each link works once."), " ",
        t("A link made here opens everything; a code from Approve from your phone opens only the changes waiting for you.")),
      linkBtn, out);
  }

  // notifyPanel switches the desktop notification for a change that waits for approval.
  function notifyPanel(m) {
    const box = el("input", { type: "checkbox", id: "mnotify", checked: !!m.notify, disabled: !m.notify_available });
    box.addEventListener("change", () => busy(box, async () => {
      await api("PUT", "/api/machine/notify", { on: box.checked });
      toast(box.checked ? t("You will be told when a change waits") : t("You will not be told when a change waits"));
    }));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mnote" },
      el("h2", { id: "mnote", class: "h2" }, t("Notifications")),
      el("label", { class: "hrow", for: "mnotify" }, box, el("span", { class: "grow t13" }, t("Tell me when a change waits"))),
      m.notify_available ? null : el("p", { class: "faint t125" }, t("This computer can\u2019t show notifications.")));
  }

  // summaryPanel sets the email summary of what the routines found and did: on or off, at what
  // time, through which email connection and to whom. People's details in it are replaced.
  function summaryPanel(sm) {
    const conns = (sm && sm.connections) || [];
    const box = el("input", { type: "checkbox", id: "msum", checked: !!(sm && sm.on), disabled: !conns.length });
    const at = el("input", { class: "in", type: "time", value: (sm && sm.at) || "08:30", "aria-label": t("Time") });
    const via = el("select", { class: "in", "aria-label": t("Send it through") },
      conns.map((c) => el("option", { value: c.id, selected: sm && sm.connection === c.id }, c.name)));
    const to = el("input", { class: "in", type: "text", value: ((sm && sm.to) || []).join(", "), placeholder: "you@example.org",
      "aria-label": t("Send it to"), spellcheck: false, autocomplete: "off" });
    const save = el("button", { type: "button", class: "btn" }, t("Save"));
    save.addEventListener("click", () => busy(save, async () => {
      const r = await api("PUT", "/api/settings/summary", { on: box.checked, at: at.value, connection: via.value,
        to: to.value.split(/[,;\s]+/).filter(Boolean) });
      toast(r.on ? t("The morning summary goes by email at {time}", { time: r.at }) : t("The morning summary is off"));
    }));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "msumh" },
      el("h2", { id: "msumh", class: "h2" }, t("Morning summary")),
      el("label", { class: "hrow", for: "msum" }, box, el("span", { class: "grow t13" }, t("By email, with names replaced"))),
      conns.length
        ? el("div", { class: "stack s6" },
          el("label", { class: "stack s4" }, el("span", { class: "faint t125" }, t("At")), at),
          el("label", { class: "stack s4" }, el("span", { class: "faint t125" }, t("Send it through")), via),
          el("label", { class: "stack s4" }, el("span", { class: "faint t125" }, t("Send it to")), to),
          el("div", { class: "hrow" }, save))
        : el("p", { class: "faint t125" }, t("Add an email connection first: the summary is sent through it.")),
      el("p", { class: "faint t125" }, t("What your routines found and did since the last one. People's names and addresses are replaced with stand-ins.")));
  }

  // trialBlock is the running trial: what it tries, since when, and what it would have refused.
  function trialBlock(trial, mine, drawRows, redraw) {
    if (!trial.running) return null;
    const same = (k, val) => JSON.stringify(val) === JSON.stringify((mine || {})[k]);
    const titles = Object.entries(trial.trying || {}).filter(([k, val]) => val !== false && val !== null && val !== "" && !same(k, val))
      .map(([k]) => (trial.titles && trial.titles[k]) || k);
    const detail = el("div", {});
    const show = el("button", { type: "button", class: "btn sm", "aria-expanded": "false" }, t("Show"));
    show.addEventListener("click", () => {
      detail.replaceChildren(detail.childElementCount ? "" : trialPanel(trial));
      show.setAttribute("aria-expanded", String(detail.childElementCount > 0));
    });
    const turnOn = el("button", { type: "button", class: "btn sm pri" }, t("Turn on"));
    turnOn.addEventListener("click", () => busy(turnOn, async () => {
      drawRows(await api("POST", "/api/locks/trial/turn-on"));
      toast(t("The safety rules you tried are on"));
      redraw();
    }));
    const stop = el("button", { type: "button", class: "btn sm quiet" }, t("Stop trying"));
    stop.addEventListener("click", () => busy(stop, async () => {
      await api("DELETE", "/api/locks/trial");
      toast(t("Stopped trying the safety rules"));
      redraw();
    }));
    return el("div", { class: "stack s6" },
      el("p", { class: "t13" },
        titles.length ? t("Trying since {date}: {rules}.", { date: shortDate(trial.since), rules: titles.join(", ") }) : t("Trying since {date}.", { date: shortDate(trial.since) }),
        " ",
        trial.refused_n === 0 ? t("No requests since then would have been refused.")
          : tn(trial.refused_n, "{n} request since then would have been refused.", "{n} requests since then would have been refused.")),
      el("div", { class: "hrow" }, show, turnOn, stop),
      detail);
  }

  function locksPanel(v, trial) {
    const rows = el("div", {});
    const drawRows = (v) => rows.replaceChildren(...v.locks.map((l) => el("div", { class: "rl" },
      el("span", { class: "who stack s6" },
        el("span", { class: "w500 t13" }, l.title, " ", el("span", { class: "faint mono t12" }, l.name)),
        el("span", { class: "mute t125" }, l.effect),
        l.fixed ? el("span", { class: "faint t125" }, l.fixed) : null),
      el("span", { class: "hrow" },
        (l.sources || []).map((s) => el("span", { class: "tag" }, s)),
        el("span", { class: "val t13" }, l.value || t("off"))))));
    drawRows(v);

    const mine = v.mine;
    const box = (label, key) => {
      const c = el("input", { type: "checkbox", checked: !!mine[key] });
      return { key, c, node: el("label", { class: "chk" }, c, el("span", {}, label)) };
    };
    const flags = [box(t("Reads only"), "read_only"), box(t("Approve every change"), "approve_changes"),
      box(t("Secrets never shown"), "no_secret_exposure"),
      box(t("No automatic updates"), "approve_updates"), box(t("Public addresses only"), "public_egress_only")];
    const sealedOnly = el("input", { type: "checkbox", checked: mine.run_data === "sealed_only" });
    const orgKey = el("select", { class: "in", "aria-label": t("Organisation key") },
      [["", t("May pass it to other computers")], ["hold", t("Keep it here and never pass it on")], ["never", t("Never keep it here")]]
        .map(([val, label]) => el("option", { value: val, selected: (mine.org_key || "") === val }, label)));
    const limitConn = el("input", { type: "checkbox", checked: !!mine.connectors });
    const conns = (v.connectors || []).map((k) => ({ k, c: el("input", { type: "checkbox", checked: !mine.connectors || mine.connectors.includes(k) }) }));
    const limitHosts = el("input", { type: "checkbox", checked: !!mine.egress_allow });
    const hosts = el("input", { class: "in", type: "text", value: (mine.egress_allow || []).join(", "), placeholder: "api.example.org, *.example.org, 10.20.0.0/16", "aria-label": t("Places actions may reach"), spellcheck: false });
    const save = el("button", { type: "button", class: "btn pri" }, t("Save my safety rules"));
    const tryBtn = el("button", { type: "button", class: "btn" }, t("Try first"));
    const out = el("div", { role: "status" });
    const formBody = () => {
      const body = { org_key: orgKey.value, connectors: null, egress_allow: null };
      for (const f of flags) body[f.key] = f.c.checked;
      body.run_data = sealedOnly.checked ? "sealed_only" : "";
      if (limitConn.checked) body.connectors = conns.filter((x) => x.c.checked).map((x) => x.k);
      if (limitHosts.checked) body.egress_allow = hosts.value.split(",").map((s) => s.trim()).filter(Boolean);
      return body;
    };
    const trialBox = el("div", {});
    const drawTrial = async () => {
      const now = await api("GET", "/api/locks/trial");
      trialBox.replaceChildren(trialBlock(now, mine, drawRows, drawTrial) || "");
    };
    trialBox.replaceChildren(trialBlock(trial, mine, drawRows, drawTrial) || "");
    tryBtn.addEventListener("click", () => busy(tryBtn, async () => {
      const body = formBody();
      try {
        const r = await api("POST", "/api/locks/try", { locks: body });
        const keep = el("button", { type: "button", class: "btn sm" }, t("Keep trying from now on"));
        keep.addEventListener("click", () => busy(keep, async () => {
          try {
            await api("PUT", "/api/locks/trial", body);
            out.replaceChildren();
            toast(t("Trying these safety rules from now on; nothing is refused because of them"));
            await drawTrial();
          } catch (e) {
            out.replaceChildren(errorBox(e.message));
          }
        }));
        out.replaceChildren(el("div", { class: "stack s10" }, trialPanel(r), el("div", { class: "hrow" }, keep)));
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
    }));
    save.addEventListener("click", () => busy(save, async () => {
      const body = formBody();
      try {
        const nv = await api("PUT", "/api/locks", body);
        drawRows(nv);
        out.replaceChildren();
        toast(t("Your safety rules are saved"));
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
    }));

    return el("section", { class: "pnl pad stack s14", "aria-labelledby": "mlocks" },
      el("h2", { id: "mlocks", class: "h2" }, t("Safety rules")),
      el("p", { class: "mute t13" }, t("Safety rules fix what incentru may do here, whatever an AI tool or your organisation asks. When a rule is set in more than one place, the strictest wins.")),
      rows,
      el("div", { class: "sec" },
        el("h3", {}, t("Your own safety rules")),
        el("p", { class: "mute t13" }, ...tx("These only add to the safety rules above: a rule set on this computer or by the setup key stays whatever you choose here. They are kept in {file}.",
          { file: el("span", { class: "mono t12" }, v.user_file) })),
        trialBox,
        el("div", {}, flags.map((f) => f.node)),
        el("label", { class: "stack s6" }, el("span", { class: "faint t125" }, t("Organisation key")), orgKey),
        el("label", { class: "chk" }, sealedOnly, el("span", {}, t("Run workflow steps only with their data encrypted"))),
        el("label", { class: "chk" }, limitConn, el("span", {}, t("Run only these connectors"))),
        el("div", { class: "hrow" }, conns.map((x) => el("label", { class: "check" }, x.c, el("span", { class: "mono" }, x.k)))),
        el("label", { class: "chk" }, limitHosts, el("span", {}, t("Let actions reach only these places"))),
        hosts,
        el("div", { class: "hrow" }, save, tryBtn),
        el("p", { class: "faint t125" }, t("Try first shows which recorded AI requests these safety rules would have refused, without saving them.")),
        out));
  }

  // checklistPanel lists every recommendation: the open ones, then the dismissed ones, which
  // can be shown again. It is left out when there is nothing to recommend.
  function checklistPanel(items) {
    const box = el("section", { class: "pnl pad stack s10", "aria-labelledby": "mchecklist" });
    const draw = (items) => {
      const open = items.filter((r) => !r.dismissed);
      const dismissed = items.filter((r) => r.dismissed);
      box.hidden = !items.length;
      const again = (r) => {
        const b = el("button", { type: "button", class: "btn quiet sm" }, t("Show again"));
        b.addEventListener("click", async () => {
          b.disabled = true;
          try { draw(await window.App.dismissAdvice(r.id, false)); } catch (e) { b.disabled = false; toast(e.message, true); }
        });
        return el("div", { class: "rl" }, el("span", { class: "flex1 faint t13" }, r.message), b);
      };
      box.replaceChildren(...[
        el("h2", { id: "mchecklist", class: "h2" }, t("Checklist")),
        open.length ? el("div", { class: "advice" }, open.map((r) => window.App.adviceRow(r, async () => {
          draw(await window.App.recommendations());
        })))
          : el("p", { class: "mute t13" }, t("Nothing else to set up.")),
        dismissed.length ? el("details", {},
          el("summary", { class: "faint t125" }, t("Dismissed ({n})", { n: dismissed.length })),
          el("div", {}, dismissed.map(again))) : null].filter(Boolean));
    };
    draw(items);
    return box;
  }

  // demoPanel stops or removes Example Org's sample systems, while they run or their connections
  // are kept. The first-run setup starts them.
  function demoPanel(d) {
    if (!d || (!d.running && !d.connections)) return null;
    const act = (method, path, ok) => async (e) => {
      const b = e.currentTarget;
      b.disabled = true;
      try {
        await api(method, path);
        toast(ok);
        window.App.connectionsChanged();
        window.App.route();
      } catch (err) {
        toast(err.message, true);
        b.disabled = false;
      }
    };
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mdemo" },
      el("h2", { id: "mdemo", class: "h2" }, t("Example Org demo")),
      el("p", { class: "mute t13" }, d.running
        ? t("Example Org's sample directory and helpdesk run on this computer while the Client is open.")
        : t("The demo is stopped. Its systems are still listed.")),
      el("div", { class: "hrow" },
        d.running ? el("button", { type: "button", class: "btn", on: { click: act("POST", "/api/demo/stop", t("The demo is stopped")) } }, t("Stop")) : null,
        el("button", { type: "button", class: "btn", on: { click: act("DELETE", "/api/demo", t("The demo is removed")) } }, d.running ? t("Stop and remove") : t("Remove"))));
  }

  // setupPanel opens the first-run setup again.
  function setupPanel() {
    const b = el("button", { type: "button", class: "btn" }, t("Open the setup again"));
    b.addEventListener("click", async () => {
      b.disabled = true;
      try {
        await api("PUT", "/api/first-run", { closed: false });
        location.hash = "#start";
      } catch (e) {
        toast(e.message, true);
        b.disabled = false;
      }
    });
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mfirst" },
      el("h2", { id: "mfirst", class: "h2" }, t("First-run setup")),
      el("p", { class: "mute t13" }, t("The four steps from your AI tool to a first request.")),
      el("div", { class: "hrow" }, b));
  }

  // morePanel links to the settings that have a page of their own.
  function morePanel() {
    return el("nav", { class: "pnl pad hrow", "aria-label": t("More settings") },
      el("a", { class: "btn", href: "#health" }, t("Health and help")));
  }

  // languagePanel is the choice of the Client's language; "" follows the computer.
  function languagePanel(me) {
    return el("section", { class: "pnl pad stack s10" }, window.App.languageSetting((me && me.language) || ""));
  }

  async function render(arg, ctx) {
    const [m, locks, trial, advice, demo, me, sm] = await Promise.all([api("GET", "/api/machine"), api("GET", "/api/locks"), api("GET", "/api/locks/trial"),
      window.App.recommendations(), api("GET", "/api/demo").catch(() => null), api("GET", "/api/me").catch(() => ({})),
      api("GET", "/api/settings/summary").catch(() => null)]);
    ctx.header({ title: t("Settings"), sub: "incentru " + m.version });
    // A recommendation opens Settings at the panel it is about.
    const at = { locks: "mlocks", update: "mst", phone: "mphone" }[arg];
    if (at) setTimeout(() => { const h = document.getElementById(at); if (h && ctx.current()) h.scrollIntoView({ block: "start" }); }, 0);
    // "Check for updates" in the desktop menus opens this page and checks at once.
    if (arg === "update") setTimeout(() => { const c = document.getElementById("mcheck"); if (c && ctx.current()) c.click(); }, 0);
    const addrs = api("GET", "/api/machine/addresses").catch(() => null);
    return el("div", { class: "cols" },
      el("div", { class: "w-wide stack" }, morePanel(), languagePanel(me), checklistPanel(advice), statusPanel(m), locksPanel(locks, trial)),
      el("aside", { class: "w-side stack" }, pausePanel(), runningPanel(m), phonePanel(m, addrs), addressPanel(m, addrs), notifyPanel(m), summaryPanel(sm), demoPanel(demo), setupPanel()));
  }

  window.Screens.settings = { render };
  window.Settings = { installUpdate };
})();
