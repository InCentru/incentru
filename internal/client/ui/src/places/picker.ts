// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the picker shows of the systems that can be added. Only the pages that add a system load it.

import { t } from "../lib/i18n";
import type { Connector } from "../lib/types";
import { FAMILIES, matchingSystems, rank, WEBSITE, type Family } from "./systems";

const UTILITY = "utility";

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

/** pickable is what the picker shows for the words typed and the chip chosen ("" for all). */
export function pickable(all: Pick[], query: string, family: string): Pick[] {
  const f = FAMILIES.find((x) => x.key === family);
  return matchingSystems(f ? all.filter((p) => f.categories.includes(p.category)) : all, query);
}
