/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// This machine: the version and how incentru runs here, updates, the background Client, run
// history, and the locks with who set each one.
(function () {
  "use strict";
  const { el, api, toast, codeRow, errorBox, plural } = window.App;

  const row = (k, v) => el("p", { class: "row" }, el("span", { class: "mute grow" }, k), el("span", { class: "val" }, v));

  // busy disables a button while fn runs, and shows a failure as a toast.
  async function busy(btn, fn) {
    btn.disabled = true;
    try { await fn(); } catch (e) { toast(e.message, true); } finally { btn.disabled = false; }
  }

  function statusPanel(m) {
    const rows = [
      row("Version", m.version + " · " + m.platform),
      row("How it runs", m.chip),
      row("incentru up", m.node),
      row("Kept in", el("span", { class: "mono" }, m.state_dir)),
    ];
    if (m.enrolled) {
      rows.push(row("Name", m.agent_name || m.agent_id));
      rows.push(row("Control plane", el("span", { class: "mono" }, m.control_plane)));
      if (m.certificate_until) rows.push(row("Certificate", "valid until " + new Date(m.certificate_until).toLocaleDateString()));
      rows.push(row("Administrators", m.admins));
    }
    const result = el("div", { class: "stack s6" });
    const check = el("button", { type: "button", class: "btn" }, "Check for updates");
    check.addEventListener("click", () => busy(check, async () => {
      result.replaceChildren(el("p", { class: "faint t13" }, "Checking…"));
      try {
        const u = await api("POST", "/api/machine/check-update");
        result.replaceChildren(
          el("p", { class: "t13" }, u.newer ? "incentru " + u.latest + " is out (this is " + u.current + ")." : "incentru " + u.current + " is the latest release."),
          u.newer ? el("p", { class: "mute t13" }, u.how) : null,
          u.command ? codeRow(u.command) : null);
      } catch (e) {
        result.replaceChildren(errorBox(e.message));
      }
    }));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mst" },
      el("h2", { id: "mst", class: "h2" }, "incentru on this machine"),
      el("div", {}, rows),
      el("p", { class: "faint t125" }, "Updates: ", m.update),
      el("div", { class: "hrow" }, check, el("span", { class: "faint t125" }, "Only when you click: incentru reads the latest release’s signed list.")),
      result);
  }

  function runningPanel(m) {
    const seg = el("span", { class: "seg", role: "group", "aria-label": "Run the Client at sign-in" });
    const msg = el("div", { class: "stack s6" });
    const set = (on) => async (e) => busy(e.currentTarget, async () => {
      const r = await api("PUT", "/api/machine/background", { on });
      msg.replaceChildren(el("p", { class: "mute t13" }, r.message));
      draw(r.background);
      if (r.closing && on) setTimeout(() => location.reload(), 5000);
    });
    const draw = (onNow) => {
      seg.replaceChildren(
        el("button", { type: "button", "aria-pressed": String(onNow), disabled: !!m.background_problem, on: { click: set(true) } }, "On"),
        el("button", { type: "button", "aria-pressed": String(!onNow), disabled: !!m.background_problem, on: { click: set(false) } }, "Off"));
    };
    draw(m.background);
    const service = m.system_service
      ? (m.system_service_active ? "Installed and running" : "Installed, not running")
      : "Not installed";
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mrun" },
      el("h2", { id: "mrun", class: "h2" }, "Running in the background"),
      el("div", { class: "hrow" }, el("span", { class: "grow t13" }, "Run the Client at sign-in, so links from AI sessions open"), seg),
      m.background_problem ? el("p", { class: "faint t125" }, m.background_problem) : null,
      msg,
      el("p", { class: "row" }, el("span", { class: "mute grow" }, "System service for a node"), el("span", { class: "val" }, service)),
      el("p", { class: "faint t125" }, "The system service runs incentru up for the whole machine, connected to InCentru Cloud. Installing or removing it needs an administrator, in a terminal:"),
      codeRow(m.service_command));
  }

  function historyPanel(m) {
    const days = el("input", { class: "in", type: "number", min: 0, value: String(m.history_keep_days), "aria-label": "Days of run history" });
    const mb = el("input", { class: "in", type: "number", min: 1, value: String(m.history_max_mb), "aria-label": "Most megabytes of run history" });
    const save = el("button", { type: "button", class: "btn" }, "Save");
    save.addEventListener("click", () => busy(save, async () => {
      await api("PUT", "/api/settings/history", { keep_days: Number(days.value), max_mb: Number(mb.value) });
      toast("Run history settings saved");
    }));
    return el("section", { class: "pnl pad stack s10", "aria-labelledby": "mhist" },
      el("h2", { id: "mhist", class: "h2" }, "Kept on this machine"),
      el("p", { class: "mute t13" }, "Run history: what each task did, sealed in the state directory. 0 days keeps none."),
      el("div", { class: "fgrid" },
        el("label", { class: "stack s6" }, el("span", { class: "faint t125" }, "Days"), days),
        el("label", { class: "stack s6" }, el("span", { class: "faint t125" }, "At most, in MB"), mb)),
      el("div", { class: "hrow" }, save),
      el("p", { class: "row" }, el("span", { class: "mute grow" }, "AI sessions with the real values"),
        el("a", { href: "#sessions", class: "ul t13" }, m.reveal_keep_hours > 0 ? "kept " + plural(m.reveal_keep_hours, "hour") : "not kept")));
  }

  function locksPanel(v) {
    const rows = el("div", {});
    const drawRows = (v) => rows.replaceChildren(...v.locks.map((l) => el("div", { class: "rl" },
      el("span", { class: "who stack s6" },
        el("span", { class: "w500 t13" }, l.title, " ", el("span", { class: "faint mono t12" }, l.name)),
        el("span", { class: "mute t125" }, l.effect),
        l.fixed ? el("span", { class: "faint t125" }, l.fixed) : null),
      el("span", { class: "hrow" },
        (l.sources || []).map((s) => el("span", { class: "tag" }, s)),
        el("span", { class: "val t13" }, l.value || "off")))));
    drawRows(v);

    const mine = v.mine;
    const box = (label, key) => {
      const c = el("input", { type: "checkbox", checked: !!mine[key] });
      return { key, c, node: el("label", { class: "chk" }, c, el("span", {}, label)) };
    };
    const flags = [box("Reads only", "read_only"), box("Secrets never shown", "no_secret_exposure"),
      box("No automatic updates", "approve_updates"), box("Public addresses only", "public_egress_only")];
    const orgKey = el("select", { class: "in", "aria-label": "Organisation key" },
      [["", "May pass it to other machines"], ["hold", "hold: keep it, never pass it on"], ["never", "never: never hold it"]]
        .map(([val, label]) => el("option", { value: val, selected: (mine.org_key || "") === val }, label)));
    const limitConn = el("input", { type: "checkbox", checked: !!mine.connectors });
    const conns = (v.connectors || []).map((k) => ({ k, c: el("input", { type: "checkbox", checked: !mine.connectors || mine.connectors.includes(k) }) }));
    const limitHosts = el("input", { type: "checkbox", checked: !!mine.egress_allow });
    const hosts = el("input", { class: "in", type: "text", value: (mine.egress_allow || []).join(", "), placeholder: "api.example.org, *.example.org, 10.20.0.0/16", "aria-label": "Places actions may reach", spellcheck: false });
    const save = el("button", { type: "button", class: "btn pri" }, "Save my locks");
    const out = el("div", {});
    save.addEventListener("click", () => busy(save, async () => {
      const body = { org_key: orgKey.value, connectors: null, egress_allow: null };
      for (const f of flags) body[f.key] = f.c.checked;
      if (limitConn.checked) body.connectors = conns.filter((x) => x.c.checked).map((x) => x.k);
      if (limitHosts.checked) body.egress_allow = hosts.value.split(",").map((s) => s.trim()).filter(Boolean);
      try {
        const nv = await api("PUT", "/api/locks", body);
        drawRows(nv);
        out.replaceChildren();
        toast("Your locks are saved");
      } catch (e) {
        out.replaceChildren(errorBox(e.message));
      }
    }));

    return el("section", { class: "pnl pad stack s14", "aria-labelledby": "mlocks" },
      el("h2", { id: "mlocks", class: "h2" }, "Locks"),
      el("p", { class: "mute t13" }, "Locks fix what incentru may do here, whatever an AI tool or the organisation asks. When a lock is set in more than one place, the strictest wins."),
      rows,
      el("div", { class: "sec" },
        el("h3", {}, "Your own locks"),
        el("p", { class: "mute t13" }, "These only add to the locks above: a lock set on this machine or by the setup key stays whatever you choose here. They are kept in ",
          el("span", { class: "mono t12" }, v.user_file), "."),
        el("div", {}, flags.map((f) => f.node)),
        el("label", { class: "stack s6" }, el("span", { class: "faint t125" }, "Organisation key"), orgKey),
        el("label", { class: "chk" }, limitConn, el("span", {}, "Run only these connectors")),
        el("div", { class: "hrow" }, conns.map((x) => el("label", { class: "check" }, x.c, el("span", { class: "mono" }, x.k)))),
        el("label", { class: "chk" }, limitHosts, el("span", {}, "Let actions reach only these places")),
        hosts,
        el("div", { class: "hrow" }, save),
        out));
  }

  async function render(arg, ctx) {
    const [m, locks] = await Promise.all([api("GET", "/api/machine"), api("GET", "/api/locks")]);
    ctx.header({ title: "This machine", sub: "incentru " + m.version });
    return el("div", { class: "cols" },
      el("div", { class: "w-wide stack" }, statusPanel(m), locksPanel(locks)),
      el("aside", { class: "w-side stack" }, runningPanel(m), historyPanel(m)));
  }

  window.Screens.machine = { render };
})();
