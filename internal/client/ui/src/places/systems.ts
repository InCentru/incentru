// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What Systems, "Find or do" and the picker show of each system, worked out from the Client's answers.
// Nothing here draws or asks for anything.

import { plain } from "./actions";
import type { Answers } from "../lib/cache";
import { N_, t, tn } from "../lib/i18n";
import { to } from "../lib/router";
import type { Connector, Customer, Fix, HealthItem, IndexSystem } from "../lib/types";
import { names, when } from "../lib/when";

/** SystemRow is a system in short: its dot and a few words. */
export interface SystemRow {
  name: string;
  logo?: string;
  connector: string;
  dot: "ok" | "bad" | "none";
  words: string;
}

/** SystemFix is the one thing to do about a system's problem. */
export interface SystemFix {
  label: string;
  /** Where it goes, when it is a link. */
  href?: string;
  /** What it runs, when it is a button. */
  action?: string;
  /** Set when the button signs in to the system at once. */
  signIn?: boolean;
}

/** SystemCard is a system on Systems: its state in words, a line about it and its fix. */
export interface SystemCard extends SystemRow {
  /** The site a website system looks at. */
  host?: string;
  state: string;
  line: string;
  fix?: SystemFix;
  more?: Fix;
  item?: HealthItem;
}

const said = (a: Answers): Map<string | undefined, HealthItem> =>
  new Map((a.health?.areas || []).find((r) => r.id === "systems")?.items?.map((i) => [i.subject, i]));

/** trouble says in a few words what stopped a system. */
export function trouble(id: string): string {
  switch (id) {
    case "system-signin": return t("Needs you: sign in again");
    case "system-unreachable": return t("Needs you: it can't be reached");
    case "system-certificate": return t("Needs you: this computer doesn't trust it");
    default: return t("Needs you: it didn't answer as expected");
  }
}

/** homeRows are the systems in short. */
export function homeRows(a: Answers): SystemRow[] {
  const items = said(a);
  const lists = new Map((a.index?.systems || []).map((s) => [s.system, s]));
  return (a.connections || []).map((c) => {
    const row = { name: c.name, logo: c.logo, connector: c.connector };
    const item = items.get(c.name);
    if (item?.problem) return { ...row, dot: "bad", words: trouble(item.id) };
    if (!a.health || item?.id === "system-unchecked") return { ...row, dot: "none", words: t("Not checked yet") };
    const { people = 0, things = 0 } = lists.get(c.name) || {};
    const words = people ? tn(people, "Working · {n} person", "Working · {n} people")
      : things ? tn(things, "Working · {n} item", "Working · {n} items")
        : t("Working");
    return { ...row, dot: "ok", words };
  });
}

const SHOWN_KINDS = 3;

/** holds says what a system's list holds, such as "People: 214, groups: 3 and tickets: 12". The
 * count follows the label, which is a plural, so that it also reads right for one. */
export function holds(list?: IndexSystem): string {
  const kinds = (list?.kinds || []).filter((k) => k.count > 0).slice(0, SHOWN_KINDS);
  if (!kinds.length) return "";
  const parts = kinds.map((k, i) => `${i ? k.label.toLocaleLowerCase() : k.label}: ${k.count.toLocaleString()}`);
  return names(parts);
}

/** cards are the systems on Systems. canSignIn tells whether a connector signs in with one button here. */
export function cards(a: Answers, canSignIn: (connector?: Connector) => boolean, now = new Date()): SystemCard[] {
  const connectors = new Map((a.connectors || []).map((c) => [c.key, c]));
  const lists = new Map((a.index?.systems || []).map((s) => [s.system, s]));
  const hosts = new Map((a.connections || []).map((c) => [c.name, c.host]));
  return homeRows(a).map((home): SystemCard => {
    const row = { ...home, host: hosts.get(home.name) };
    const item = said(a).get(row.name);
    const list = lists.get(row.name);
    if (row.dot === "bad" && item) {
      const fix: SystemFix = item.id === "system-signin"
        ? { label: t("Sign in to {name}", { name: row.name }), href: to("connections", row.name), signIn: canSignIn(connectors.get(row.connector)) }
        : { label: item.fix?.label || t("Open"), href: item.fix?.link, action: item.fix?.action };
      return { ...row, state: t("Stopped"), line: item.text, fix, more: item.more, item };
    }
    if (row.dot === "none") return { ...row, state: t("Not checked yet"), line: holds(list) };
    const what = holds(list);
    const listed = when(list?.last, now);
    const line = [what && `${what}.`, listed && t("Listed {when}.", { when: listed })].filter(Boolean).join(" ");
    return { ...row, state: t("Working"), line };
  });
}

/** Family is a chip of the picker: the kinds of system it holds. */
export interface Family {
  key: string;
  label: string;
  categories: string[];
}

export const FAMILIES: Family[] = [
  { key: "web", label: N_("Websites and shops"), categories: ["website", "shop"] },
  { key: "mail", label: N_("Mail, files and calendars"), categories: ["mail", "documents", "directory"] },
  { key: "help", label: N_("Helpdesk and chat"), categories: ["helpdesk", "chat"] },
  { key: "devices", label: N_("Devices"), categories: ["assets"] },
  { key: "crm", label: N_("Customers and sales"), categories: ["crm"] },
  { key: "pay", label: N_("Payments and accounting"), categories: ["payments", "accounting"] },
  { key: "code", label: N_("Code"), categories: ["code", "issues"] },
  { key: "data", label: N_("Databases and spreadsheets"), categories: ["database"] },
];

// The words people use for each category. A word also fits from its first letters. Each translation lists
// the words of its own language, in any number, and the English ones work in every language.
const directoryWords = N_("directory directories people accounts users");
const categoryWords = new Map([
  ["website", N_("website websites site sites")],
  ["shop", N_("shop shops store stores")],
  ["directory", directoryWords],
  ["identity", directoryWords],
  ["helpdesk", N_("helpdesk ticket tickets support")],
  ["chat", N_("chat messaging messages")],
  ["documents", N_("documents files storage")],
  ["mail", N_("mail email calendars")],
  ["assets", N_("assets devices inventory")],
  ["crm", N_("crm customers sales")],
  ["payments", N_("payments")],
  ["accounting", N_("accounting")],
  ["code", N_("code repository repositories")],
  ["issues", N_("issues projects")],
  ["database", N_("database databases spreadsheets")],
  ["hr", N_("hr employees")],
  ["monitoring", N_("monitoring")],
  ["alerts", N_("alerts")],
]);

/** WEBSITE is the connector that checks a website from its address alone. */
export const WEBSITE = "website";
const UTILITY = "utility";

/** COMMON are the systems most people have, which the picker shows after any website. */
const COMMON = ["wordpress", "woocommerce", "google_workspace", "microsoft_365"];
const rank = (key: string) => (COMMON.includes(key) ? COMMON.indexOf(key) : COMMON.length);

/** ADDRESS is the connector that reaches any web address. */
export const ADDRESS = "http";

/** Offer is a system offered in the marketplace, as the picker needs it. */
export interface Offer {
  key: string;
  name?: string;
  logo?: string;
  description?: string;
  category?: string;
  latest?: string;
  latest_note?: string;
  needs_newer?: boolean;
  update?: string;
  withdrawn?: string;
  /** Its version was chosen by its number, and why says so in a sentence. */
  chosen?: boolean;
  why?: string;
  problem?: string;
}

/** Pick is one row of the picker. */
export interface Pick {
  key: string;
  name: string;
  logo?: string;
  line: string;
  category: string;
  /** On this computer, ready to set up. */
  here: boolean;
  /** How many systems of this kind there are already. */
  count: number;
  /** The words on its sign-in button, when it signs in with one button. */
  signIn?: string;
  /** In the marketplace, not on this computer yet. */
  offer?: Offer;
  /** The version on offer for one on this computer. */
  update?: string;
  /** Why its version stays, when it was chosen by its number. */
  stays?: string;
  /** A plain line about something wrong or waiting. */
  note?: string;
  /** Set when it can't be added. */
  blocked?: boolean;
  /** Set when it can't be added because this incentru is too old for it. */
  needsNewer?: boolean;
}

/** Fold is a closed part of Systems: a client's systems, or those under none. */
export interface Fold {
  key: string;
  title: string;
  /** How its systems are, in words. */
  words: string;
  rows: SystemCard[];
}

/** FEW is how many systems Systems shows as cards, while there are no clients. */
export const FEW = 12;

/** counted says how systems are, such as "24 work, 1 not checked yet". */
export function counted(list: SystemCard[]): string {
  const n = (dot: SystemCard["dot"]) => list.filter((s) => s.dot === dot).length;
  return [
    n("bad") && tn(n("bad"), "{n} needs you", "{n} need you"),
    n("ok") && tn(n("ok"), "{n} works", "{n} work"),
    n("none") && tn(n("none"), "{n} not checked yet", "{n} not checked yet"),
  ].filter(Boolean).join(", ");
}

/**
 * folds are the systems by client, clients by name and those under none last, with only the
 * systems the words typed fit. of gives the id of the client a system is under.
 */
export function folds(list: SystemCard[], clients: Customer[], of: (name: string) => string | undefined, query = ""): Fold[] {
  const words = query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const out: Fold[] = [...clients.map((c) => ({ key: c.id, title: c.name, words: "", rows: [] })),
    { key: "", title: clients.length ? t("No client") : t("All systems"), words: "", rows: [] }];
  const none = out[out.length - 1];
  for (const s of list) {
    const fold = out.find((f) => f.key && f.key === of(s.name)) || none;
    const text = [s.name, s.host, s.connector, fold.title].join(" ").toLocaleLowerCase();
    if (words.every((w) => text.includes(w))) fold.rows.push(s);
  }
  return out.filter((f) => f.rows.length).map((f) => ({ ...f, words: counted(f.rows) }));
}

const familyOf = (category: string) => FAMILIES.find((f) => f.categories.includes(category));

/**
 * picks merges what is on this computer and what the marketplace offers into the picker's rows,
 * Any website first, then what most people have, then the rest by name. canSignIn tells whether a connector signs in with one button here.
 */
export function picks<C extends Omit<Connector, "name"> & { name?: string }>(connectors: C[], offers: Offer[],
  have: { connector: string }[], canSignIn: (c: C) => boolean): Pick[] {
  const offered = new Map(offers.filter((o) => !o.problem).map((o) => [o.key, o]));
  const count = (key: string) => have.filter((h) => h.connector === key).length;
  const out: Pick[] = [];
  for (const c of connectors) {
    // Utilities only stand in for a system while a flow is tried out.
    if (c.key === ADDRESS || c.key === WEBSITE || c.category === UTILITY) continue;
    const o = offered.get(c.key);
    const note = o?.withdrawn ? t("Its maker withdrew it: {reason}", { reason: o.withdrawn }) : undefined;
    out.push({
      key: c.key, name: c.name || c.key, logo: c.logo || o?.logo, line: c.description || o?.description || "",
      category: c.category || o?.category || "", here: true, count: count(c.key),
      signIn: canSignIn(c) ? c.sign_in : undefined, note, update: o?.update || undefined, stays: o?.chosen ? o.why : undefined,
    });
  }
  const known = new Set(connectors.map((c) => c.key));
  for (const o of offers) {
    if (known.has(o.key) || o.category === UTILITY) continue;
    known.add(o.key);
    const row: Pick = {
      key: o.key, name: o.name || o.key, logo: o.logo, line: o.description || "", category: o.category || "",
      here: false, count: 0, offer: o,
    };
    if (o.problem) Object.assign(row, { note: t("It can't be used: it didn't pass incentru's checks."), blocked: true });
    else if (o.needs_newer) Object.assign(row, { needsNewer: true, blocked: true });
    else if (!o.latest) Object.assign(row, { note: t("It can't be added right now."), blocked: true });
    out.push(row);
  }
  out.sort((a, b) => rank(a.key) - rank(b.key) || a.name.localeCompare(b.name));
  const website = connectors.find((c) => c.key === WEBSITE);
  if (website) {
    out.unshift({
      key: WEBSITE, name: t("Any website"), logo: website.logo,
      line: t("Whether it is up, its certificate, its domain and broken links. No sign-in needed."),
      category: "website", here: true, count: 0,
    });
  }
  return out;
}

/** Target is where a system is that a link asks to set up. */
export interface Target {
  at: "here" | "offered" | "blocked" | "unknown";
  pick?: Pick;
}

/** target finds the system with the key on this computer, else in the marketplace. */
export function target(key: string, connectors: (Omit<Connector, "name"> & { name?: string })[], offers: Offer[]): Target {
  if (connectors.some((c) => c.key === key)) return { at: "here" };
  const pick = picks([], offers.filter((o) => o.key === key), [], () => false)[0];
  if (!pick) return { at: "unknown" };
  return { at: pick.blocked ? "blocked" : "offered", pick };
}

/** families are the chips that have something to show. */
export const families = (all: Pick[]): Family[] => FAMILIES.filter((f) => all.some((p) => f.categories.includes(p.category)));

interface SearchSystem {
  key: string;
  name: string;
  product?: string;
  category: string;
  line: string;
}

/**
 * matchingSystems are the systems that every word typed fits, best first: by name, by category, by
 * description, then by family alone. A system counts as its weakest word does. Those that fit only by
 * family are left out when at least five fit better.
 */
export function matchingSystems<S extends SearchSystem>(all: S[], query: string): S[] {
  const q = plain(query.trim());
  if (!q) return all;
  const words = q.split(/\s+/);
  const familyOnly = 4;
  const matches = all.flatMap((system) => {
    const { name, product, key, category, line } = system;
    const names = [plain(name), plain(product || "")];
    const aliases = categoryWords.get(category) || "";
    const terms = plain([category, aliases, t(aliases)].join(" ")).split(/\s+/);
    const description = plain(line);
    const family = familyOf(category);
    const label = family ? plain(t(family.label)) : "";
    let score = names.some((n) => n.startsWith(q)) ? 0 : 1;
    for (const word of words) {
      if (names.some((n) => n.includes(word)) || plain(key).includes(word)) continue;
      if (terms.some((term) => term.startsWith(word))) score = Math.max(score, 2);
      else if (description.includes(word)) score = Math.max(score, 3);
      else if (label.includes(word)) score = familyOnly;
      else return [];
    }
    return [{ system, score }];
  });
  const hideFamily = matches.filter((m) => m.score < familyOnly).length >= 5;
  return matches.filter((m) => !hideFamily || m.score < familyOnly)
    .sort((a, b) => a.score - b.score || rank(a.system.key) - rank(b.system.key) || a.system.name.localeCompare(b.system.name))
    .map((m) => m.system);
}

/** pickable is what the picker shows for the words typed and the chip chosen ("" for all). */
export function pickable(all: Pick[], query: string, family: string): Pick[] {
  const f = FAMILIES.find((x) => x.key === family);
  return matchingSystems(f ? all.filter((p) => f.categories.includes(p.category)) : all, query);
}

/** NAME is what a system's name may be. */
export const NAME = /^[a-z0-9][a-z0-9_-]{0,62}$/;

/** siteName is the name suggested for a website: its host without www., or "website" when the host is an
 * IP address or localhost, which say nothing a person would read. */
export function siteName(host: string): string {
  const h = host.replace(/^www\./, "");
  if (!h || h === "localhost" || /^\d{1,3}(\.\d{1,3}){3}$/.test(h) || h.includes(":")) return "website";
  return h;
}

/** freeName is key, or key-2, key-3… when a system already has that name. */
export function freeName(key: string, taken: string[]): string {
  const base = key.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").replace(/^[^a-z0-9]+/, "").slice(0, 60) || "system";
  let name = base;
  for (let i = 2; taken.includes(name); i++) name = `${base}-${i}`;
  return name;
}
