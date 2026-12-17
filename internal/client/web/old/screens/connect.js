/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Add a connection: pick a system from the gallery, fill in its settings with its setup steps
// beside them, test it, save it, and see what it found.
(function () {
  "use strict";
  const { el, api, errorBox, logoMark, connectionsChanged, toast, t, tn, tx, N_ } = window.App;

  const NAME = /^[a-z0-9][a-z0-9_-]{0,62}$/;
  const SHOWN = 10;

  // opt is where the gallery and the setup page link: the Add a connection screen by default, or
  // the first-run setup, which passes its own base and the page that follows a saved connection.
  const DEFAULT = { base: "#connect/", next: null };
  let opt = DEFAULT;


  async function render(arg, ctx, opts) {
    opt = Object.assign({}, DEFAULT, opts || {});
    // The marketplace is optional: what is installed and bundled works without it.
    const [connectors, market] = await Promise.all([
      api("GET", "/api/connectors").then((x) => x || []),
      api("GET", "/api/integrations").catch((e) => ({ problem: e.message, entries: [] })),
    ]);
    const entries = ((market && market.entries) || []).filter((x) => !x.problem);
    if (!arg) return gallery(connectors, market, (await api("GET", "/api/connections").catch(() => [])) || [], ctx);
    const c = connectors.find((x) => x.key === arg);
    if (!c) {
      ctx.header({ title: t("Add a system") });
      return el("div", { class: "stack" }, errorBox(t("There is no system called {name} on this computer.", { name: arg })),
        el("a", { href: opt.base.slice(0, -1), class: "ul t13" }, t("See all systems")));
    }
    const conns = (await api("GET", "/api/connections")) || [];
    return setupPage(c, conns.map((x) => x.name), entries.find((x) => x.key === c.key), ctx);
  }

  // ---- step 1: the gallery ----

  // The gallery's groups, in order, and the categories each holds. Any other category goes under
  // "More".
  const GROUPS = [
    { label: N_("Directories"), cats: ["directory", "identity", "hr"] },
    { label: N_("Helpdesks"), cats: ["helpdesk", "issues", "assets"] },
    { label: N_("Websites and shops"), cats: ["website", "shop"] },
    { label: N_("Chat"), cats: ["chat"] },
    { label: N_("Code"), cats: ["code"] },
    { label: N_("Databases"), cats: ["database"] },
  ];
  const MORE = { label: N_("More"), cats: ["mail", "alerts", "monitoring", "documents", "ai", "http"] };
  const groupOf = (cat) => GROUPS.find((g) => g.cats.includes(cat)) || MORE;
  const rank = (cat) => {
    const i = groupOf(cat).cats.indexOf(cat);
    return cat === "utility" ? 1000 : i < 0 ? 100 : i;
  };

  // systems merges what is on this computer, what the marketplace offers and what the
  // connections use into one list of systems.
  function systems(connectors, entries, conns) {
    const offered = new Map(entries.filter((e) => !e.problem).map((e) => [e.key, e]));
    const broken = new Map(entries.filter((e) => e.problem).map((e) => [e.key, e.problem]));
    const count = {};
    for (const c of conns) count[c.connector] = (count[c.connector] || 0) + 1;
    const out = connectors.map((c) => {
      const e = offered.get(c.key);
      return { key: c.key, name: c.name || c.key, category: c.category || "", description: c.description || "",
        logo: c.logo || (e && e.logo) || "", here: c, entry: e, count: count[c.key] || 0, problem: broken.get(c.key) };
    });
    const have = new Set(connectors.map((c) => c.key));
    for (const [key, e] of offered) {
      if (have.has(key)) continue;
      out.push({ key, name: e.name || key, category: e.category || "", description: e.description || "",
        logo: e.logo || "", entry: e, count: 0, problem: broken.get(key) });
      have.add(key);
    }
    for (const [key, problem] of broken) {
      if (!have.has(key)) out.push({ key, name: key, category: "", description: "", logo: "", count: 0, problem });
    }
    return out.sort((a, b) => rank(a.category) - rank(b.category) || a.name.localeCompare(b.name));
  }

  function gallery(connectors, market, conns, ctx) {
    ctx.header({ title: t("Add a system"), sub: t("Pick a system your AI should work with"),
      actions: [el("a", { class: "btn", href: "#connections" }, t("Back to systems"))] });
    const list = systems(connectors, (market && market.entries) || [], conns);
    const more = list.some((s) => groupOf(s.category) === MORE);
    const groups = GROUPS.concat(more ? [MORE] : []);
    let group = null;
    const search = el("input", { class: "in", type: "search", placeholder: t("Search systems"), "aria-label": t("Search systems"),
      autocomplete: "off", spellcheck: false });
    const chips = el("div", { class: "chips", role: "group", "aria-label": t("Kind of system") });
    const body = el("div", { class: "stack s14" });

    const renderChips = () => chips.replaceChildren(...[null].concat(groups).map((g) => {
      const b = el("button", { type: "button", class: "chip", "aria-pressed": String(g === group) }, g ? t(g.label) : t("All"));
      b.addEventListener("click", () => { group = g; renderChips(); renderList(); });
      return b;
    }));
    const renderList = () => {
      const q = search.value.trim().toLowerCase();
      const match = (s) => !q || [s.name, s.key, s.description, t(groupOf(s.category).label)]
        .some((x) => String(x || "").toLowerCase().includes(q));
      const shown = list.filter(match);
      const section = (g, heading) => {
        const items = shown.filter((s) => groupOf(s.category) === g);
        if (q && items.length === 0) return null;
        return el("section", { class: "stack s10" }, heading ? el("h2", { class: "lab" }, t(g.label)) : null,
          items.length ? el("div", { class: "gallery" }, ...items.map(card)) :
            el("p", { class: "faint t13" }, t("No systems of this kind yet.")));
      };
      const parts = group ? [section(group, false)] : groups.map((g) => section(g, true));
      if (q && parts.every((p) => !p)) parts.push(el("p", { class: "faint t13" }, t("No system matches. Try another word.")));
      body.replaceChildren(...parts);
    };
    search.addEventListener("input", renderList);
    renderChips();
    renderList();
    return el("div", { class: "stack s14" }, ...marketNotes(market), window.App.guideLinks(),
      el("div", { class: "stack s10" }, search, chips), body);
  }

  // marketNotes says when the marketplace could not be reached, or is shown as last seen.
  function marketNotes(market) {
    if (market && market.problem && !market.serial) {
      return [el("p", { class: "faint t125" }, t("Can't reach the marketplace right now, so only the systems on this computer are shown."))];
    }
    if (!market || !market.cached || !market.generated) return [];
    const again = el("button", { type: "button", class: "linkbtn ul t125" }, t("Check again"));
    again.addEventListener("click", async () => {
      again.disabled = true;
      try {
        await api("GET", "/api/integrations?refresh=1");
      } catch (e) {
        toast(e.message, true);
      }
      window.App.route();
    });
    const when = new Date(market.generated);
    const day = isNaN(when) ? market.generated : when.toLocaleDateString(undefined, { dateStyle: "medium" });
    return [el("p", { class: "faint t125" }, ...tx("Showing the marketplace as it was on {day}. {again}", { day, again }))];
  }

  // card is one system, with where it stands on this computer and what can be done next.
  function card(s) {
    const e = s.entry || {};
    const slot = el("div", { class: "stack s6" });
    const lines = [];
    const state = [];
    const setup = opt.base + encodeURIComponent(s.key);
    const button = (label, onClick) => {
      const b = el("button", { type: "button", class: "btn sm" }, label);
      b.addEventListener("click", () => onClick(b));
      return b;
    };
    if (s.problem) {
      lines.push(el("p", { class: "t125" }, t("Can't be used: it did not pass incentru's checks.")),
        details(s.problem));
      state.push(button(t("Remove"), (b) => remove(b, s, slot)));
      if (e.latest) state.push(button(t("Install again"), (b) => install(b, s.key, e.latest, slot, () => installed(s))));
    } else if (s.here) {
      state.push(el("span", { class: "t125 w500 flex1" }, s.count ? t("Connected · {n}", { n: s.count }) : t("Installed")),
        el("a", { class: "ul t125", href: setup }, s.count ? t("Add another") : t("Set up")));
      if (s.here.verified === false) {
        lines.push(el("span", { class: "hrow" }, el("span", { class: "tag" }, t("Not checked"))),
          el("p", { class: "faint t125" }, t("Added from a folder on this computer. incentru has not checked who made it.")));
      }
      if (e.withdrawn) lines.push(el("p", { class: "t125" }, t("Withdrawn by its publisher: {reason}", { reason: e.withdrawn })));
      if (e.update) {
        lines.push(el("div", { class: "hrow" }, el("span", { class: "t125 flex1" }, t("Update available: {version}", { version: e.update })),
          button(t("Update"), (b) => install(b, s.key, e.update, slot, updated))));
      }
    } else if (e.latest) {
      state.push(el("span", { class: "t125 w500 flex1" }, t("Available")),
        button(t("Install"), (b) => install(b, s.key, "", slot, () => installed(s))));
    } else {
      state.push(el("span", { class: "faint t125" }, /newer incentru/.test(e.latest_note || "") ?
        t("Needs a newer incentru") : t("Can't be installed right now")));
    }
    const name = s.here && !s.problem ? el("a", { class: "flex1 w500 plain", href: setup }, s.name) :
      el("span", { class: "flex1 w500" }, s.name);
    const guide = el("span", { hidden: true });
    window.App.guides().then((all) => {
      const g = all.find((x) => (x.systems || []).includes(s.key));
      if (!g) return;
      const a = el("a", { class: "ul t125", href: g.url, target: "_blank", rel: "noopener noreferrer" }, t("Guide"));
      a.addEventListener("click", (ev) => ev.stopPropagation());
      guide.append(a);
      guide.hidden = false;
    });
    return el("div", { class: "gcard" },
      el("span", { class: "hrow" }, logoMark(s.logo, s.name), name),
      el("span", { class: "desc mute t13" }, s.description),
      guide, ...lines, el("div", { class: "gstate" }, ...state), slot);
  }

  // details is the technical cause of a problem, folded away.
  const details = (text) => el("details", { class: "t125" }, el("summary", {}, t("Show details")), el("pre", { class: "detail" }, text));

  // problemBox shows a failed request in plain words, with its cause under "Show details".
  const problemBox = (err) => el("div", { class: "stack s6" }, errorBox(err.message), err.detail ? details(err.detail) : null);

  function installed(s) {
    toast(t("{name} is installed and checked. Fill in its settings below.", { name: s.name }));
    location.hash = opt.base + encodeURIComponent(s.key);
  }

  function updated(r) {
    toast(r.message || t("Updated."));
    window.App.route();
  }

  // install installs (or updates to) a marketplace release. A failure is shown in slot.
  async function install(btn, key, version, slot, done) {
    const label = btn.textContent;
    btn.disabled = true;
    btn.textContent = done === updated ? t("Updating…") : t("Installing…");
    slot.replaceChildren();
    try {
      done(await api("POST", "/api/integrations/install", { key, version }));
    } catch (e) {
      btn.disabled = false;
      btn.textContent = label;
      slot.replaceChildren(problemBox(e));
    }
  }

  async function remove(btn, s, slot) {
    btn.disabled = true;
    slot.replaceChildren();
    try {
      const r = await api("DELETE", "/api/integrations/" + encodeURIComponent(s.key));
      toast(r.message || t("Removed."));
      window.App.route();
    } catch (e) {
      btn.disabled = false;
      slot.replaceChildren(problemBox(e));
    }
  }

  // ---- steps 2 and 3: set it up, test it, save it ----

  function setupPage(c, taken, entry, ctx) {
    ctx.header({ title: t("Add a system"), sub: c.name || c.key,
      actions: [el("a", { class: "btn", href: opt.base.slice(0, -1) }, t("All systems"))] });

    let name = c.key;
    for (let i = 2; taken.includes(name); i++) name = c.key + "-" + i;
    const nameInput = el("input", { class: "in", id: "cn-name", value: name, autocomplete: "off", autocapitalize: "off",
      spellcheck: false, "aria-describedby": "cn-name-err" });
    const nameErr = el("span", { class: "ferr", id: "cn-name-err", hidden: true });
    const form = window.ConnectionForm.build({ connector: c, mode: "new" });
    const result = el("div", { class: "testbox", role: "status" });
    const testBtn = el("button", { type: "button", class: "btn" }, t("Test"));
    const saveBtn = el("button", { type: "button", class: "btn pri" }, t("Save system"));
    const canDiscover = (c.capabilities || []).includes("discover");

    const idle = () => result.replaceChildren(el("p", { class: "lab" }, t("Test")),
      el("p", { class: "chk faint" }, t("Test the settings before you save them. The test checks that incentru can reach the system and sign in. It does not read your records.")));
    idle();
    form.onChange(() => { if (result.dataset.state === "done") { result.dataset.state = ""; idle(); } });

    const nameProblem = () => {
      const v = nameInput.value.trim();
      if (!v) return t("Required.");
      if (!NAME.test(v)) return t("Use lower-case letters, digits, - and _, starting with a letter or digit.");
      if (taken.includes(v)) return t("A system is already called {name}.", { name: v });
      return "";
    };
    const check = () => {
      const p = nameProblem();
      nameErr.textContent = p;
      nameErr.hidden = !p;
      if (p) nameInput.setAttribute("aria-invalid", "true"); else nameInput.removeAttribute("aria-invalid");
      const bad = form.validate();
      const first = p ? nameInput : bad;
      if (first) first.focus();
      return !first;
    };
    const draft = () => {
      const d = form.draft();
      return { name: nameInput.value.trim(), connector: c.key, set: d.set, secrets: d.secrets, sign_in: d.sign_in };
    };

    testBtn.addEventListener("click", async () => {
      if (!check()) return;
      testBtn.disabled = true;
      result.replaceChildren(el("p", { class: "lab" }, t("Test")), el("p", { class: "chk faint" }, t("Testing…")));
      try {
        result.replaceChildren(...testRows(await api("POST", "/api/connections/test", draft()), canDiscover));
        result.dataset.state = "done";
      } catch (e) {
        result.replaceChildren(el("p", { class: "lab" }, t("Test")), errorBox(e.message));
      }
      testBtn.disabled = false;
    });

    const left = el("section", { class: "pnl pad-xl stack s18 w-a", "aria-labelledby": "cn-h" });
    saveBtn.addEventListener("click", async () => {
      if (!check()) return;
      saveBtn.disabled = true;
      let conn;
      try {
        conn = await api("POST", "/api/connections", draft());
      } catch (e) {
        result.replaceChildren(el("p", { class: "lab" }, t("Save")), errorBox(e.message));
        saveBtn.disabled = false;
        return;
      }
      connectionsChanged();
      window.App.refreshOverview().catch(() => {});
      saved(left, c, conn.name || draft().name, canDiscover);
    });

    left.append(
      el("div", { class: "hrow" }, logoMark(c.logo, c.name || c.key, "lg"),
        el("span", { class: "dhead flex1" }, el("h2", { id: "cn-h" }, c.name || c.key),
          el("span", { class: "faint t125" }, [c.publisher, c.version ? t("version {version}", { version: c.version }) : "", c.verified === false ? t("not verified") : ""].filter(Boolean).join(" · ")))),
      c.description ? el("p", { class: "mute t13" }, c.description) : null,
      el("div", { class: "fl" },
        el("span", { class: "flab" }, el("label", { for: "cn-name" }, t("Name the AI will use")), el("span", { class: "req" }, t("Required"))),
        nameInput,
        el("span", { class: "fhelp" }, t("AI tools pick this system by its name. Lower-case letters, digits, - and _.")),
        nameErr),
      form.node,
      result,
      el("div", { class: "hrow" }, testBtn, saveBtn,
        el("span", { class: "faint t125" }, ...tx("Same as {command}", { command: el("span", { class: "mono t12" }, "incentru connection add " + c.key) }))));

    const right = el("aside", { class: "pnl pad-l w-b stack s14", "aria-label": t("Setup steps") },
      ...releasePanel(c, entry), window.ConnectionForm.setupPanel(c));
    return el("div", { class: "cols" }, left, right);
  }

  // releasePanel says where the connector comes from, which versions of the system its release
  // was tested with, and offers an update when there is one.
  function releasePanel(c, entry) {
    const out = [];
    if (c.tested && c.tested.length) {
      out.push(el("p", { class: "t13 mute" }, t("Tested with {what} (release {version})", { what: (c.system ? c.system + " " : "") + c.tested.join(", "), version: c.version })));
    }
    if (entry && entry.withdrawn) {
      out.push(errorBox(t("Release {version} was withdrawn: {reason}", { version: entry.installed, reason: entry.withdrawn })));
    }
    if (entry && entry.update) {
      const btn = el("button", { type: "button", class: "btn" }, t("Update to {version}", { version: entry.update }));
      const slot = el("div", { class: "stack s6" });
      btn.addEventListener("click", () => install(btn, c.key, entry.update, slot, updated));
      out.push(el("div", { class: "hrow" }, btn, el("span", { class: "faint t125" }, t("Nothing changes until you update."))), slot);
    }
    return out;
  }

  // saved replaces the form with the saved connection: its first test and where to go next.
  async function saved(box, c, name, canDiscover) {
    const q = encodeURIComponent(name);
    const res = el("div", { class: "testbox", role: "status" }, el("p", { class: "lab" }, t("Test")),
      el("p", { class: "chk faint" }, t("Testing…")));
    box.replaceChildren(
      el("div", { class: "hrow" }, logoMark(c.logo, c.name || c.key, "lg"),
        el("span", { class: "dhead flex1" }, el("h2", { id: "cn-h", class: "mono" }, name),
          el("span", { class: "faint t125" }, t("Saved · {name}", { name: c.name || c.key })))),
      res,
      opt.next ? el("div", { class: "hrow" }, el("a", { class: "btn pri", href: opt.next(name) }, t("Continue"))) :
        el("div", { class: "hrow" },
          el("a", { class: "btn pri", href: "#connections/" + q }, t("Open the system")),
          el("a", { class: "btn", href: "#privacy/" + q }, t("See what the AI gets")),
          el("a", { class: "btn quiet", href: "#connect" }, t("Add another"))));
    try {
      res.replaceChildren(...testRows(await api("POST", "/api/connections/" + q + "/test", {}), canDiscover));
    } catch (e) {
      res.replaceChildren(el("p", { class: "lab" }, t("Test")), errorBox(e.message));
    }
  }

  // testRows shows a test: whether it works, and when it does not, what went wrong and how to
  // fix it in plain words, with the system's own message behind "Show details"; once it works,
  // what the system describes of itself: names of kinds of records and their fields, never values.
  function testRows(r, canDiscover) {
    const rows = [el("p", { class: "lab" }, t("Test"))];
    if (!r.works) {
      rows.push(el("p", { class: "chk" }, el("span", { class: "dot bad", "aria-hidden": "true" }),
        el("span", { class: "flex1 w500" }, r.title || t("This does not work yet."))));
      if (r.hint) rows.push(el("p", { class: "fhelp" }, el("span", { class: "w500" }, t("How to fix it:")), " ", r.hint));
      if (r.message) {
        rows.push(el("details", { class: "where" }, el("summary", {}, t("Show details")),
          el("p", { class: "mono t12" }, r.message)));
      }
      return rows;
    }
    rows.push(el("p", { class: "chk" }, el("span", { class: "dot ok", "aria-hidden": "true" }), el("span", { class: "flex1" }, t("Works"))));
    const m = r.compatibility;
    if (m && m.all && m.all.length) {
      const sys = (m.system ? m.system + " " : "") + m.version;
      rows.push(el("p", { class: "chk mute t13" }, m.how === "none" ?
        t("{system}: not among the versions release {release} was tested with ({versions})", { system: sys, release: m.release, versions: m.all.join(", ") }) :
        m.how === "exact" ? t("{system}: tested with {tested} ({result})", { system: sys, tested: m.tested, result: m.result }) :
          t("{system}: tested with {tested} ({result}), the closest version", { system: sys, tested: m.tested, result: m.result })));
    } else if (r.system_version) {
      rows.push(el("p", { class: "chk mute t13" }, t("System version {version}", { version: r.system_version })));
    }
    const counts = (r.counts || []).filter((x) => x.n > 0).map((x) => x.label.replace(/_/g, " ") + " " + x.n).join(" · ");
    if (counts) rows.push(el("p", { class: "chk mute t13" }, t("Can see {counts}", { counts })));
    const found = r.found || [];
    if (found.length) {
      rows.push(el("details", { class: "adv" },
        el("summary", {}, t("What it found"), el("span", { class: "faint t125" }, " · " + tn(found.length, "{n} kind of record", "{n} kinds of record"))),
        el("div", { class: "stack s6" }, found.map((e) => {
          const more = e.fields.length - SHOWN;
          return el("p", { class: "t13" }, el("span", { class: "mono w500" }, e.name), " ",
            el("span", { class: "mute" }, more > 0 ? t("{fields} and {n} more", { fields: e.fields.slice(0, SHOWN).join(", "), n: more }) : e.fields.join(", ")));
        }))));
    } else if (!canDiscover) {
      rows.push(el("p", { class: "faint t125" }, t("This system does not describe its data; the AI gets what its actions return.")));
    }
    rows.push(el("p", { class: "faint t125" }, ...tx("What the AI gets of each field, and what stays hidden, is set in {link}.",
      { link: el("a", { class: "ul", href: "#privacy" }, t("Privacy")) })));
    return rows;
  }

  window.Screens.connect = { render, testRows };
})();
