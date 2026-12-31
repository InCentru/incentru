// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What Find lists besides people and things: what can be done, and the systems, routines, pages and
// settings to go to. They are found here at once, while the computer's own list is searched.

import { matching, plain, says } from "../places/actions";
import { homeRows, matchingSystems } from "../places/systems";
import { settingsRows, APP } from "../places/settings";
import { once, where } from "../places/tasks";
import type { Answers } from "./cache";
import { t } from "./i18n";
import { NEEDS_ARG, SCREENS, to } from "./router";
import type { Side } from "./store.svelte";
import { keeps, manages, mayOpen, onServer } from "./target.svelte";
import { newerWords, updates, updating } from "./updateall.svelte";
import type { AccessRow, FindItem, RoutineSummary } from "./types";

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
  /** What the pane beside the list shows of it. */
  side?: Side;
  /** What choosing it does, when it is no page. */
  act?: "pause" | "resume" | "theme" | "update";
  /** More words that find it. */
  also?: string;
  off?: boolean;
}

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

/** local are what can be done and the places to go to for a search, the best first, each title once. */
export function local(a: Sources, q: string): { does: Hit[]; goes: Hit[] } {
  if (!q) return { does: [], goes: [] };
  const fits = (h: Hit) => says([h.title, h.detail, h.also].join(" "), q);
  const does = [
    ...matching(once(a.tasks || []), a.actions || [], q).found.map((m): Hit => ({
      id: "task:" + m.id, title: m.title, detail: where(m.systems), slab: "done", off: m.blocked, state: m.blocked ? t("Turned off") : undefined,
      href: to("task", m.id), side: { kind: "task", id: m.id, title: m.title },
    })),
    ...deeds(!!a.overview?.paused).filter(fits),
  ];
  const routines = (a.routines || []).map((r): Hit => ({
    id: "routine:" + r.id, title: r.name, detail: [t("Routine"), r.when].filter(Boolean).join(" · "), slab: r.unseen || r.problem || r.last_state === "failed" ? "wait" : r.on ? "done" : "dim",
    state: r.on ? "" : t("Off"), href: to("routine", r.id), side: { kind: "routine", id: r.id, title: r.name, line: [r.when, r.last].filter(Boolean).join(" · ") },
  })).filter(fits);
  const kinds = new Map((a.connectors || []).map((c) => [c.key, c]));
  const rows = homeRows(a).map((s) => {
    const c = kinds.get(s.connector);
    return { ...s, key: s.connector, product: c?.name, category: c?.category || "", line: c?.description || "" };
  });
  const systems = matchingSystems(rows, q).map((s): Hit => ({
    id: "system:" + s.name, title: s.name, detail: [t("System"), s.product].filter(Boolean).join(" · "), state: a.health && s.words, slab: s.dot === "bad" ? "wait" : "dim",
    href: to("connections", s.name), side: { kind: "system", id: s.name, title: s.name, line: s.words },
  }));
  const seen = new Set<string>();
  const first = (h: Hit) => !seen.has(plain(h.title)) && !!seen.add(plain(h.title));
  // Two systems' tasks may have one title; their systems tell them apart.
  does.forEach(first);
  return { does, goes: [...systems, ...routines, ...pages().filter(fits)].filter(first) };
}

/** step is the row a key leads to. Up from the first goes to the last, and down from the last to the first. */
export function step(ids: string[], was: string, key: string): string {
  if (!ids.length) return "";
  const at = ids.indexOf(was);
  const next = key === "Home" ? 0 : key === "End" ? ids.length - 1 : key === "ArrowDown" ? (at + 1) % ids.length : (at <= 0 ? ids.length : at) - 1;
  return ids[next];
}

/** idOf names a person or a thing among the rows. */
export const idOf = (i: FindItem): string => (i.kind === "person" ? "person:" + i.id : "thing:" + i.ref);

/** pageOfItem is the address of a person's or a thing's page. */
export const pageOfItem = (i: FindItem): string => (i.kind === "person" ? to("person", i.id) : to("thing", i.ref));

/** Piece is a part of a name, marked when it is what was typed. */
export interface Piece {
  text: string;
  hit: boolean;
}

/** marked parts a name where its words start with a word that was typed. */
export function marked(name: string, typed: string): Piece[] {
  const asked = plain(typed).split(/\s+/).filter(Boolean);
  const out: Piece[] = [];
  for (const word of name.split(/(?<=[\s.@-])/)) {
    const hit = Math.max(0, ...asked.filter((w) => plain(word).startsWith(w)).map((w) => w.length));
    if (hit) out.push({ text: word.slice(0, hit), hit: true });
    if (word.length > hit) out.push({ text: word.slice(hit), hit: false });
  }
  return out;
}

/** belongs are the two lines that say where a person belongs: by what their systems say, or only the systems. */
export function belongs(i: FindItem): [string, string] {
  const facts = (i.about || []).map((f) => f.value);
  const systems = (i.systems || []).join(", ");
  return facts.length ? [facts.slice(0, 2).join(", "), facts.slice(2).join(", ") || systems] : [systems, ""];
}

/** offWords say where a person's account is off, or "" when none is. */
export function offWords(i: FindItem): string {
  if (!i.off?.length) return "";
  return i.off.length >= (i.systems?.length || 0) ? t("Turned off") : t("Turned off in {system}", { system: i.off.join(", ") });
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

/** rowOf is a person as the list of who has access takes them. */
export const rowOf = (p: FindItem): AccessRow => ({
  id: p.id, name: p.title, email: p.detail,
  cells: (p.systems || []).map((system) => ({ system, account: "", on: null, admin: null, two_step: null })),
});

/** meant are the people chosen, each once. */
export function meant(names: Named[]): FindItem[] {
  const out = new Map<string, FindItem>();
  for (const n of names) {
    const p = n.people.find((x) => x.id === n.chosen);
    if (p) out.set(p.id, p);
  }
  return [...out.values()];
}
