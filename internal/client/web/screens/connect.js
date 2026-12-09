/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Add a connection: pick a system from the gallery, fill in its settings with its setup steps
// beside them, test it, save it, and see what it found.
(function () {
  "use strict";
  const { el, api, errorBox, plural, logoMark, connectionsChanged, toast } = window.App;

  // The categories in the order the gallery offers them; any other category follows.
  const ORDER = ["directory", "identity", "database", "helpdesk", "issues", "chat", "code", "mail", "website", "shop", "http"];
  const CATEGORY = {
    directory: "Directory", identity: "Identity", database: "Database", helpdesk: "Helpdesk", issues: "Issues",
    chat: "Chat", code: "Code", mail: "Mail", http: "HTTP", alerts: "Alerts", monitoring: "Monitoring",
    assets: "Assets", hr: "HR", documents: "Documents", website: "Website", shop: "Shop", ai: "AI", utility: "Utility",
  };
  const NAME = /^[a-z0-9][a-z0-9_-]{0,62}$/;
  const SHOWN = 10;

  const catLabel = (k) => CATEGORY[k] || (k ? k[0].toUpperCase() + k.slice(1) : "Other");
  const rank = (k) => (k === "utility" ? 1000 : ORDER.indexOf(k) < 0 ? 100 : ORDER.indexOf(k));

  async function render(arg, ctx) {
    // The marketplace is optional: what is installed and bundled works without it.
    const [connectors, market] = await Promise.all([
      api("GET", "/api/connectors").then((x) => x || []),
      api("GET", "/api/integrations").catch((e) => ({ problem: e.message, entries: [] })),
    ]);
    const entries = (market && market.entries) || [];
    if (!arg) return gallery(connectors, market, ctx);
    const c = connectors.find((x) => x.key === arg);
    if (!c) {
      ctx.header({ title: "Add a connection" });
      return el("div", { class: "stack" }, errorBox("There is no system called " + arg + " on this machine."),
        el("a", { href: "#connect", class: "ul t13" }, "See all systems"));
    }
    const conns = (await api("GET", "/api/connections")) || [];
    return setupPage(c, conns.map((x) => x.name), entries.find((x) => x.key === c.key), ctx);
  }

  // ---- step 1: the gallery ----

  function gallery(connectors, market, ctx) {
    ctx.header({ title: "Add a connection", sub: "Pick the system your AI tools should reach",
      actions: [el("a", { class: "btn", href: "#connections" }, "Back to connections")] });
    const byName = (a, b) => rank(a.category) - rank(b.category) || (a.name || a.key).localeCompare(b.name || b.key);
    const list = connectors.slice().sort(byName);
    const entries = (market && market.entries) || [];
    const byKey = Object.fromEntries(entries.map((e) => [e.key, e]));
    const have = new Set(connectors.map((c) => c.key));
    const offered = entries.filter((e) => !have.has(e.key) && !e.problem).sort(byName);
    const cats = [...new Set(list.concat(offered).map((c) => c.category || ""))];
    let cat = "";
    const search = el("input", { class: "in", type: "search", placeholder: "Search systems", "aria-label": "Search systems",
      autocomplete: "off", spellcheck: false });
    const chips = el("div", { class: "chips", role: "group", "aria-label": "Category" });
    const grid = el("div", { class: "gallery" });
    const none = el("p", { class: "faint t13", hidden: true }, "No system matches. Try another word or category.");
    const mgrid = el("div", { class: "gallery" });
    const mhead = el("h2", { class: "lab" }, "From the marketplace");

    const renderChips = () => chips.replaceChildren(...[""].concat(cats).map((k) => {
      const b = el("button", { type: "button", class: "chip", "aria-pressed": String(k === cat) }, k ? catLabel(k) : "All");
      b.addEventListener("click", () => { cat = k; renderChips(); renderGrid(); });
      return b;
    }));
    const renderGrid = () => {
      const q = search.value.trim().toLowerCase();
      const match = (c) => (!cat || (c.category || "") === cat) &&
        (!q || [c.name, c.key, c.description, catLabel(c.category)].some((s) => String(s || "").toLowerCase().includes(q)));
      const shown = list.filter(match);
      const mshown = offered.filter(match);
      grid.replaceChildren(...shown.map((c) => card(c, byKey[c.key])));
      mgrid.replaceChildren(...mshown.map(marketCard));
      mhead.hidden = mgrid.hidden = mshown.length === 0;
      none.hidden = shown.length + mshown.length > 0;
    };
    search.addEventListener("input", renderGrid);
    renderChips();
    renderGrid();
    if (list.length === 0 && offered.length === 0) return el("section", { class: "pnl empty" }, el("p", { class: "mute t13" }, "No systems are available to connect."));
    const unreachable = market && market.problem && !market.serial ?
      el("p", { class: "faint t125" }, "The marketplace cannot be reached; installed and bundled integrations still work.") : null;
    return el("div", { class: "stack s14" }, el("div", { class: "stack s10" }, search, chips), grid, none, mhead, mgrid, unreachable);
  }

  function card(c, entry) {
    const tags = [el("span", { class: "tag" }, catLabel(c.category))];
    if (c.verified === false) tags.push(el("span", { class: "tag", title: "Installed from a folder; incentru has not verified it" }, "not verified"));
    if (entry && entry.withdrawn) tags.push(el("span", { class: "tag", title: entry.withdrawn }, "withdrawn"));
    else if (entry && entry.update) tags.push(el("span", { class: "tag", title: "A newer release is on offer" }, "update " + entry.update));
    return el("a", { class: "gcard", href: "#connect/" + encodeURIComponent(c.key) },
      el("span", { class: "hrow" }, logoMark(c.logo, c.name || c.key), el("span", { class: "flex1 w500" }, c.name || c.key)),
      el("span", { class: "desc mute t13" }, c.description || ""),
      el("span", { class: "hrow" }, ...tags));
  }

  // marketCard is an integration of the marketplace that is not on this machine yet.
  function marketCard(e) {
    const btn = el("button", { type: "button", class: "btn" }, "Install");
    btn.disabled = !e.latest;
    btn.addEventListener("click", () => install(btn, e.key, ""));
    return el("div", { class: "gcard" },
      el("span", { class: "hrow" }, logoMark("", e.name || e.key), el("span", { class: "flex1 w500" }, e.name || e.key)),
      el("span", { class: "desc mute t13" }, e.description || ""),
      el("span", { class: "hrow" }, el("span", { class: "tag" }, catLabel(e.category)),
        el("span", { class: "faint t125 flex1" }, e.latest ? "version " + e.latest : (e.latest_note || "")), btn),
      el("a", { class: "ul t125", href: e.page, target: "_blank", rel: "noopener noreferrer" }, "See it in the marketplace"));
  }

  // install installs (or updates to) a marketplace release, then shows the gallery again.
  async function install(btn, key, version) {
    btn.disabled = true;
    try {
      const r = await api("POST", "/api/integrations/install", { key, version });
      toast(r.message || "Installed.");
      window.App.route();
    } catch (e) {
      toast(e.message, true);
      btn.disabled = false;
    }
  }

  // ---- steps 2 and 3: set it up, test it, save it ----

  function setupPage(c, taken, entry, ctx) {
    ctx.header({ title: "Add a connection", sub: c.name || c.key,
      actions: [el("a", { class: "btn", href: "#connect" }, "All systems")] });

    let name = c.key;
    for (let i = 2; taken.includes(name); i++) name = c.key + "-" + i;
    const nameInput = el("input", { class: "in", id: "cn-name", value: name, autocomplete: "off", autocapitalize: "off",
      spellcheck: false, "aria-describedby": "cn-name-err" });
    const nameErr = el("span", { class: "ferr", id: "cn-name-err", hidden: true });
    const form = window.ConnectionForm.build({ connector: c, mode: "new" });
    const result = el("div", { class: "testbox", "aria-live": "polite" });
    const testBtn = el("button", { type: "button", class: "btn" }, "Test");
    const saveBtn = el("button", { type: "button", class: "btn pri" }, "Save connection");
    const canDiscover = (c.capabilities || []).includes("discover");

    const idle = () => result.replaceChildren(el("p", { class: "lab" }, "Test"),
      el("p", { class: "chk faint" }, "Test the settings before you save them. The test checks that incentru can reach the system and sign in. It does not read your records."));
    idle();
    form.onChange(() => { if (result.dataset.state === "done") { result.dataset.state = ""; idle(); } });

    const nameProblem = () => {
      const v = nameInput.value.trim();
      if (!v) return "Required.";
      if (!NAME.test(v)) return "Use lower-case letters, digits, - and _, starting with a letter or digit.";
      if (taken.includes(v)) return "A connection is already called " + v + ".";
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
      result.replaceChildren(el("p", { class: "lab" }, "Test"), el("p", { class: "chk faint" }, "Testing…"));
      try {
        result.replaceChildren(...testRows(await api("POST", "/api/connections/test", draft()), canDiscover));
        result.dataset.state = "done";
      } catch (e) {
        result.replaceChildren(el("p", { class: "lab" }, "Test"), errorBox(e.message));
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
        result.replaceChildren(el("p", { class: "lab" }, "Save"), errorBox(e.message));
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
          el("span", { class: "faint t125" }, [c.publisher, c.version ? "version " + c.version : "", c.verified === false ? "not verified" : ""].filter(Boolean).join(" · ")))),
      c.description ? el("p", { class: "mute t13" }, c.description) : null,
      el("div", { class: "fl" },
        el("span", { class: "flab" }, el("label", { for: "cn-name" }, "Name the AI will use"), el("span", { class: "req" }, "Required")),
        nameInput,
        el("span", { class: "fhelp" }, "AI tools pick this connection by its name. Lower-case letters, digits, - and _."),
        nameErr),
      form.node,
      result,
      el("div", { class: "hrow" }, testBtn, saveBtn,
        el("span", { class: "faint t125" }, "Same as ", el("span", { class: "mono t12" }, "incentru connection add " + c.key))));

    const right = el("aside", { class: "pnl pad-l w-b stack s14", "aria-label": "Setup steps" },
      ...releasePanel(c, entry), window.ConnectionForm.setupPanel(c));
    return el("div", { class: "cols" }, left, right);
  }

  // releasePanel says where the connector comes from, which versions of the system its release
  // was tested with, and offers an update when there is one.
  function releasePanel(c, entry) {
    const out = [];
    if (c.tested && c.tested.length) {
      out.push(el("p", { class: "t13 mute" }, "Tested with " + (c.system ? c.system + " " : "") + c.tested.join(", ") +
        " (release " + c.version + ")"));
    }
    if (entry && entry.withdrawn) {
      out.push(errorBox("Release " + entry.installed + " was withdrawn: " + entry.withdrawn));
    }
    if (entry && entry.update) {
      const btn = el("button", { type: "button", class: "btn" }, "Update to " + entry.update);
      btn.addEventListener("click", () => install(btn, c.key, entry.update));
      out.push(el("div", { class: "hrow" }, btn, el("span", { class: "faint t125" }, "Nothing changes until you update.")));
    }
    return out;
  }

  // saved replaces the form with the saved connection: its first test and where to go next.
  async function saved(box, c, name, canDiscover) {
    const q = encodeURIComponent(name);
    const res = el("div", { class: "testbox", "aria-live": "polite" }, el("p", { class: "lab" }, "Test"),
      el("p", { class: "chk faint" }, "Testing…"));
    box.replaceChildren(
      el("div", { class: "hrow" }, logoMark(c.logo, c.name || c.key, "lg"),
        el("span", { class: "dhead flex1" }, el("h2", { id: "cn-h", class: "mono" }, name),
          el("span", { class: "faint t125" }, "Saved · " + (c.name || c.key)))),
      res,
      el("div", { class: "hrow" },
        el("a", { class: "btn pri", href: "#connections/" + q }, "Open the connection"),
        el("a", { class: "btn", href: "#privacy/" + q }, "See what the AI gets"),
        el("a", { class: "btn quiet", href: "#connect" }, "Add another")));
    try {
      res.replaceChildren(...testRows(await api("POST", "/api/connections/" + q + "/test", {}), canDiscover));
    } catch (e) {
      res.replaceChildren(el("p", { class: "lab" }, "Test"), errorBox(e.message));
    }
  }

  // testRows shows a test: whether it works, and when it does not, what went wrong and how to
  // fix it in plain words, with the system's own message behind "Show details"; once it works,
  // what the system describes of itself: names of kinds of records and their fields, never values.
  function testRows(r, canDiscover) {
    const rows = [el("p", { class: "lab" }, "Test")];
    if (!r.works) {
      rows.push(el("p", { class: "chk" }, el("span", { class: "dot bad", "aria-hidden": "true" }),
        el("span", { class: "flex1 w500" }, r.title || "This does not work yet.")));
      if (r.hint) rows.push(el("p", { class: "fhelp" }, el("span", { class: "w500" }, "How to fix it: "), r.hint));
      if (r.message) {
        rows.push(el("details", { class: "where" }, el("summary", {}, "Show details"),
          el("p", { class: "mono t12" }, r.message)));
      }
      return rows;
    }
    rows.push(el("p", { class: "chk" }, el("span", { class: "dot ok", "aria-hidden": "true" }), el("span", { class: "flex1" }, "Works")));
    const m = r.compatibility;
    if (m && m.all && m.all.length) {
      const sys = (m.system ? m.system + " " : "") + m.version;
      rows.push(el("p", { class: "chk mute t13" }, m.how === "none" ?
        sys + ": not among the versions release " + m.release + " was tested with (" + m.all.join(", ") + ")" :
        sys + ": tested with " + m.tested + " (" + m.result + ")" + (m.how === "exact" ? "" : ", the closest version")));
    } else if (r.system_version) {
      rows.push(el("p", { class: "chk mute t13" }, "System version " + r.system_version));
    }
    const counts = (r.counts || []).filter((x) => x.n > 0).map((x) => x.label.replace(/_/g, " ") + " " + x.n).join(" · ");
    if (counts) rows.push(el("p", { class: "chk mute t13" }, "Can see " + counts));
    const found = r.found || [];
    if (found.length) {
      rows.push(el("details", { class: "adv" },
        el("summary", {}, "What it found", el("span", { class: "faint t125" }, " · " + plural(found.length, "kind") + " of record")),
        el("div", { class: "stack s6" }, found.map((e) => {
          const more = e.fields.length - SHOWN;
          return el("p", { class: "t13" }, el("span", { class: "mono w500" }, e.name), " ",
            el("span", { class: "mute" }, e.fields.slice(0, SHOWN).join(", ") + (more > 0 ? " and " + more + " more" : "")));
        }))));
    } else if (!canDiscover) {
      rows.push(el("p", { class: "faint t125" }, "This system does not describe its data; the AI gets what its actions return."));
    }
    rows.push(el("p", { class: "faint t125" }, "What the AI gets of each field, and what stays hidden, is set in ",
      el("a", { class: "ul", href: "#privacy" }, "Privacy"), "."));
    return rows;
  }

  window.Screens.connect = { render, testRows };
})();
