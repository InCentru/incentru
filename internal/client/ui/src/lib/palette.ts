// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What "Find or do" lists: things to do, people, tasks, systems, what is in them, pages and
// settings. Everything but people and things is found here at once; those two come from the
// computer's own list a moment later.

import { matching, plain, says } from "../places/actions";
import { homeRows, matchingSystems } from "../places/systems";
import { settingsRows, APP } from "../places/settings";
import { once, where } from "../places/tasks";
import type { Answers } from "./cache";
import { t } from "./i18n";
import { NEEDS_ARG, SCREENS } from "./router";
import type { Side } from "./store.svelte";
import { keeps, manages, mayOpen, onServer } from "./target.svelte";
import { number } from "./things";
import { newerWords, updates, updating } from "./updateall.svelte";
import type { AccessRow, FindGroup, FindItem, RoutineSummary } from "./types";

export interface Hit {
  /** Names the row among all, so that the chosen one stays chosen when others come. */
  id: string;
  title: string;
  detail?: string;
  /** How it is now, at the end of the row. */
  state?: string;
  slab: "done" | "run" | "dim" | "wait";
  /** Its page. */
  href?: string;
  /** What the pane shows of it. Without one, choosing it opens its page. */
  side?: Side;
  /** What choosing it does, when it is no page. */
  act?: "pause" | "resume" | "theme" | "all" | "update";
  /** More words that find it. */
  also?: string;
  off?: boolean;
}

export interface HitGroup {
  key: string;
  title: string;
  hits: Hit[];
}

const EACH = 6;
const FIRST = 4; // of tasks and systems, before anything is typed

/** deeds are the things to do that are no task of a system, as far as the person may do them. */
export function deeds(paused: boolean): Hit[] {
  const newer = updating() ? 0 : updates().offers.length;
  const all: (Hit | false)[] = [
    keeps() && !onServer() && { id: "do:script", title: t("Start from a script"), detail: t("PowerShell, Python, Bash and others"), href: "#script", slab: "run" },
    keeps() && { id: "do:copy", title: t("Copy safely"), detail: t("Text for any AI chat, email or forum, without names"), href: "#copy", slab: "done" },
    keeps() && { id: "do:task", title: t("Make a task"), detail: t("From steps you choose"), href: "#own-task/new", slab: "done" },
    { id: "do:routine", title: t("Make a routine"), detail: t("Something that runs by itself"), href: "#routine/new", slab: "done" },
    manages() && { id: "do:system", title: t("Add a system"), detail: t("A website, a shop, a helpdesk and more"), href: "#connect", slab: "done" },
    newer > 0 && { id: "do:update-all", title: t("Update everything"), detail: newerWords(newer), act: "update", slab: "done", also: t("Updates") },
    keeps() && { id: "do:checkup", title: t("Check-up"), detail: t("See what to fix on a website or in a system"), href: "#checkups", slab: "done" },
    keeps() && { id: "do:open", title: t("Open a task from a file"), href: "#open-task", slab: "done" },
    manages() && { id: "do:sites", title: t("Add many websites"), href: "#add-sites", slab: "done" },
    manages() && { id: "do:check", title: t("Check your systems"), detail: t("See that each one still works"), href: "#systems", slab: "done" },
    manages() && (paused
      ? { id: "do:resume", title: t("Resume AI access"), act: "resume", slab: "wait" }
      : { id: "do:pause", title: t("Pause AI access"), detail: t("AI tools can't use your systems until you turn it back on"), act: "pause", slab: "done" }),
    manages() && { id: "do:backup", title: t("Back up or move"), detail: t("Save your setup to a file locked with a passphrase, or bring one in"), href: "#data", slab: "done" },
    manages() && { id: "do:update", title: t("Look for updates"), href: "#settings/update", slab: "done", also: t("Updates") },
    { id: "do:theme", title: t("Change between dark and light"), act: "theme", slab: "done", also: t("Colours") },
  ];
  return all.filter((h): h is Hit => !!h);
}

// What the menu of things to do already has, under a better name.
const DONE = new Set(["#script", "#copy", "#connect", "#checkups", "#open-task", "#add-sites", "#settings/update"]);

/** pages are the pages and settings, each once, as far as the person may open them. */
export function pages(): Hit[] {
  const out = new Map<string, Hit>();
  for (const [name, screen] of Object.entries(SCREENS)) {
    if (NEEDS_ARG.has(name) || !mayOpen(name) || (onServer() && (name === "start" || name === "script"))) continue;
    const href = "#" + name;
    if (DONE.has(href)) continue;
    const place = screen.place === "waiting" ? "approvals" : screen.place;
    out.set(href, {
      id: "page:" + name, href, slab: "dim",
      title: name === "sessions" ? t("AI sessions") : t(screen.title),
      detail: place === name ? undefined : t(SCREENS[place].title),
    });
  }
  if (!mayOpen("settings")) return [...out.values()];
  const settings = t(SCREENS.settings.title);
  for (const row of settingsRows({}).flatMap((g) => g.rows)) {
    if ((!manages() && !APP.includes(row.key)) || (row.href && DONE.has(row.href)) || row.key === "pause") continue;
    const page = row.href && out.get(row.href);
    if (page) page.also = [page.also, row.name].filter(Boolean).join(" ");
    else out.set("setting:" + row.key, { id: "setting:" + row.key, title: row.name, detail: settings, href: row.href || "#settings", slab: "dim" });
  }
  return [...out.values()];
}

export interface Sources extends Answers {
  routines?: RoutineSummary[];
}

/** local are the groups found without asking for anything. */
export function local(a: Sources, q: string): HitGroup[] {
  const tasks = once(a.tasks || []);
  const own = new Set(tasks.map((k) => k.id));
  const { found } = matching(tasks, a.actions || [], q);
  const fits = (h: Hit) => !q || says([h.title, h.detail, h.also].join(" "), q);
  const task = (m: { id: string; title: string; systems: string[]; blocked?: boolean }): Hit => ({
    id: "task:" + m.id, title: m.title, detail: where(m.systems), slab: "done", off: m.blocked, state: m.blocked ? t("Turned off") : undefined,
    href: "#task/" + encodeURIComponent(m.id), side: { kind: "task", id: m.id, title: m.title },
  });
  const doing = [
    ...deeds(!!a.overview?.paused).filter(fits),
    ...found.filter((m) => !own.has(m.id)).map(task),
  ].slice(0, q ? 2 * EACH : EACH);
  const routines = (a.routines || []).map((r): Hit => {
    const failed = r.problem || r.last_state === "failed";
    return {
      id: "routine:" + r.id, title: r.name, detail: r.when, slab: r.unseen || failed ? "wait" : r.on ? "done" : "dim",
      state: r.on ? "" : t("Off"), href: "#routine/" + encodeURIComponent(r.id), side: { kind: "routine", id: r.id, title: r.name, line: [r.when, r.last].filter(Boolean).join(" · ") },
    };
  }).filter(fits);
  const run = q ? found.filter((m) => own.has(m.id)).map(task) : tasks.map((k) => task({ ...k, systems: k.systems || [] }));
  const kinds = new Map((a.connectors || []).map((c) => [c.key, c]));
  const rows = homeRows(a).map((s) => {
    const c = kinds.get(s.connector);
    return { ...s, key: s.connector, product: c?.name, category: c?.category || "", line: c?.description || "" };
  });
  const systems = matchingSystems(rows, q).map((s): Hit => ({
    id: "system:" + s.name, title: s.name, detail: s.product, state: a.health && s.words, slab: s.dot === "bad" ? "wait" : "dim",
    href: "#connections/" + encodeURIComponent(s.name), side: { kind: "system", id: s.name, title: s.name, line: s.words },
  }));
  return [
    { key: "do", title: t("Do"), hits: doing },
    { key: "tasks", title: t("Tasks"), hits: [...routines, ...run].slice(0, q ? EACH : FIRST) },
    { key: "systems", title: t("Systems"), hits: systems.slice(0, q ? EACH : FIRST) },
    { key: "pages", title: t("Pages and settings"), hits: pages().filter(fits) },
  ].filter((g) => g.hits.length);
}

/** hitOf is a person or a thing as a row. */
export function hitOf(i: FindItem): Hit {
  if (i.kind === "person") {
    return {
      id: "person:" + i.id, title: i.title, detail: [i.detail, i.systems?.join(", ")].filter(Boolean).join(" · "), slab: "dim",
      href: "#person/" + encodeURIComponent(i.id), side: { kind: "person", id: i.id, title: i.title },
    };
  }
  return {
    id: "thing:" + i.ref, title: [number(i), i.title].filter(Boolean).join(" "), detail: [i.detail, i.system].filter(Boolean).join(" · "), state: i.state, slab: "dim",
    href: "#thing/" + encodeURIComponent(i.ref || ""), side: { kind: "thing", id: i.ref || "", title: i.title },
  };
}

/** together puts what the computer's list has among the rest: people after what can be done, things before the pages. */
export function together(here: HitGroup[], found: FindGroup[], q: string): HitGroup[] {
  const groups = found.map((g): HitGroup => ({ key: "found:" + g.key, title: g.label, hits: g.items.map(hitOf) }));
  const people = groups.filter((_, i) => found[i].kind === "person");
  const things = groups.filter((_, i) => found[i].kind !== "person");
  const take = (key: string) => here.filter((g) => g.key === key);
  const all = [...take("do"), ...people, ...take("tasks"), ...take("systems"), ...things, ...take("pages")];
  if (q && found.length) all.push({ key: "all", title: "", hits: [{ id: "all", title: t("Show everything found for “{text}”", { text: q }), act: "all", slab: "dim" }] });
  return all;
}

/** choose is the row chosen among hits: the one that was, as long as it is there and can be, or the first. */
export function choose(hits: Hit[], was: string): string {
  const can = hits.filter((h) => !h.off);
  return can.some((h) => h.id === was) ? was : can[0]?.id || "";
}

/** step is the row a key leads to. Up from the first goes to the last, and down from the last to the first. */
export function step(hits: Hit[], was: string, key: string): string {
  const can = hits.filter((h) => !h.off);
  if (!can.length) return "";
  const at = can.findIndex((h) => h.id === was);
  const to = key === "Home" ? 0 : key === "End" ? can.length - 1 : key === "ArrowDown" ? (at + 1) % can.length : (at <= 0 ? can.length : at) - 1;
  return can[to].id;
}

/** MOST is how many names are looked for at once, as many as one task takes. */
export const MOST = 100;

/**
 * several are the names in a text with more than one: a line, a cell or a part up to a semicolon is
 * one each. A comma parts them only when each part has two words or is an address, so "Nair, Priya"
 * stays one name.
 */
export function several(text: string): string[] {
  const parts = text.split(/[\r\n\t;]+/).flatMap((line) => {
    const bits = line.split(",").map((b) => b.trim()).filter(Boolean);
    return bits.length > 1 && bits.every((b) => /\S\s+\S/.test(b) || b.includes("@")) ? bits : [line.trim()];
  }).filter(Boolean);
  const seen = new Set<string>();
  const names = parts.filter((p) => !seen.has(plain(p)) && seen.add(plain(p)));
  return names.length > 1 ? names : [];
}

/** Named is one of several names, and who it may be. */
export interface Named {
  text: string;
  state: "looking" | "one" | "many" | "none" | "failed";
  people: FindItem[];
  /** The id of the person meant. */
  chosen?: string;
}

/** who tells a name's person from what was found: the only one, or the only one with just that name or address. */
export function who(text: string, people: FindItem[]): Named {
  if (!people.length) return { text, state: "none", people };
  const same = people.filter((p) => plain(p.title) === plain(text) || plain(p.detail || "") === plain(text));
  const one = people.length === 1 ? people[0] : same.length === 1 ? same[0] : undefined;
  return one ? { text, state: "one", people, chosen: one.id } : { text, state: "many", people };
}

/** meant are the people chosen, each once, as the list of who has access takes them. */
export function meant(names: Named[]): AccessRow[] {
  const out = new Map<string, AccessRow>();
  for (const n of names) {
    const p = n.people.find((x) => x.id === n.chosen);
    if (!p) continue;
    out.set(p.id, {
      id: p.id, name: p.title, email: p.detail,
      cells: (p.systems || []).map((system) => ({ system, account: "", on: null, admin: null, two_step: null })),
    });
  }
  return [...out.values()];
}
