// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Adding many websites from a list: what to say about its rows.

import { t, tn } from "../lib/i18n";
import type { SiteRow } from "../lib/types";
import { looksLikeAddress } from "./recognise";

/** looksLikeAddresses says a text holds several website addresses, and nothing else. */
export function looksLikeAddresses(text: string): boolean {
  const words = text.split(/[\s,;]+/).filter(Boolean);
  return words.length > 1 && words.every((w) => looksLikeAddress(w) && !w.includes("@"));
}

/** ready are the rows that will be added. */
export const ready = (rows: SiteRow[]): SiteRow[] => rows.filter((r) => r.state === "ready");

const ORDER = ["wrong", "twice", "exists", "ready"];

/** wrongFirst puts the rows to correct before the others, each in the order of the list. */
export const wrongFirst = (rows: SiteRow[]): SiteRow[] =>
  [...rows].sort((a, b) => ORDER.indexOf(a.state) - ORDER.indexOf(b.state) || a.n - b.n);

/** aside says how many rows stay out and why, or "". */
export function aside(rows: SiteRow[]): string {
  const n = (state: string) => rows.filter((r) => r.state === state).length;
  return [
    n("wrong") && tn(n("wrong"), "{n} needs correcting", "{n} need correcting"),
    n("exists") && tn(n("exists"), "{n} is in incentru already", "{n} are in incentru already"),
    n("twice") && tn(n("twice"), "{n} is in the list twice", "{n} are in the list twice"),
  ].filter(Boolean).join(" · ");
}

/** under are the clients the websites go under, with how many each gets, by name. */
export function under(rows: SiteRow[], all: string): { name: string; count: number }[] {
  const out = new Map<string, { name: string; count: number }>();
  for (const r of ready(rows)) {
    const name = r.client || all.trim() || t("No client");
    const key = name.toLocaleLowerCase();
    const have = out.get(key) || { name, count: 0 };
    have.count++;
    out.set(key, have);
  }
  return [...out.values()].sort((a, b) => a.name.localeCompare(b.name));
}
