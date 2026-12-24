// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A routine as the editor shows it, in four parts (When, Only if, Do, Ask me first), and back.
// Nothing the editor can't show is lost: a condition written by hand is kept as it is.

import { quote, unquote } from "./cel";
import type { Do, Routine } from "./types";

export type WhenKind = "schedule" | "change" | "found";
export type Every = "day" | "weekdays" | "week" | "month" | "quarter" | "hours";
export type OnlyOp = "over" | "under" | "is" | "contains";

export type Only =
  | { kind: "none" }
  | { kind: "rule"; fact: string; op: OnlyOp; value: string }
  /** A condition the editor can't show in parts, kept as written. */
  | { kind: "raw"; text: string };

export interface Model {
  /** The routine as it was, for the fields the editor doesn't show. */
  base: Routine;
  name: string;
  when: WhenKind;
  schedule: { every: Every; at: string; days: string[]; day: number; hours: number };
  /** A change: a watch's ref, or what changes in which systems. */
  change: { watch: string; systems: string[]; kinds: string[]; changes: string[] };
  found: { watches: string[]; every: string; back: boolean };
  only: Only;
  do: Do[];
  ask: boolean;
}

const STR = String.raw`('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")`;
const FACT = String.raw`fact\(\s*item\s*,\s*${STR}\s*\)`;
const NUM = String.raw`(-?\d+(?:\.\d+)?)`;
const RULES: [OnlyOp, RegExp][] = [
  ["over", new RegExp(String.raw`^amount\(\s*${FACT}\s*\)\s*>=\s*double\(\s*${NUM}\s*\)$`)],
  ["under", new RegExp(String.raw`^amount\(\s*${FACT}\s*\)\s*<=\s*double\(\s*${NUM}\s*\)$`)],
  ["is", new RegExp(String.raw`^${FACT}\s*==\s*${STR}$`)],
  ["contains", new RegExp(String.raw`^${FACT}\.contains\(\s*${STR}\s*\)$`)],
];

/** readIf reads a condition into its parts, when it is one the editor writes. */
export function readIf(text?: string): Only {
  const s = (text || "").trim();
  if (!s) return { kind: "none" };
  for (const [op, re] of RULES) {
    const m = re.exec(s);
    if (!m) continue;
    const fact = unquote(m[1]);
    const value = op === "over" || op === "under" ? m[2] : unquote(m[2]);
    if (fact !== undefined && value !== undefined) return { kind: "rule", fact, op, value };
  }
  return { kind: "raw", text: s };
}

/** writeIf is the condition for its parts. */
export function writeIf(o: Only): string {
  if (o.kind === "raw") return o.text;
  if (o.kind === "none" || !o.fact.trim()) return "";
  const fact = `fact(item, ${quote(o.fact.trim())})`;
  switch (o.op) {
    case "over":
      return `amount(${fact}) >= double(${Number(o.value) || 0})`;
    case "under":
      return `amount(${fact}) <= double(${Number(o.value) || 0})`;
    case "is":
      return `${fact} == ${quote(o.value)}`;
    case "contains":
      return `${fact}.contains(${quote(o.value)})`;
  }
}

/** blank is a new routine: every day at 08:00, telling the person here, asking first. */
export const blank = (): Routine => ({ name: "", when: { schedule: { every: "day", at: "08:00" } }, do: [{ tell: { here: true } }], ask_first: true });

export function toModel(r: Routine): Model {
  const s = r.when.schedule;
  const c = r.when.change;
  const f = r.when.found;
  return {
    base: r,
    name: r.name,
    when: c ? "change" : f ? "found" : "schedule",
    schedule: {
      every: (s?.every as Every) || "day",
      at: s?.at || "08:00",
      days: s?.days || ["mon"],
      day: s?.day || 1,
      hours: s?.hours || 4,
    },
    change: { watch: c?.watch || "", systems: c?.systems || [], kinds: c?.kinds || [], changes: c?.changes || [] },
    found: { watches: f?.watches || [], every: f?.every || "1h", back: !!f?.back },
    only: readIf(r.if),
    do: structuredClone(r.do || []),
    ask: r.ask_first !== false,
  };
}

const some = <T>(list: T[]): T[] | undefined => (list.length ? list : undefined);

export function toRoutine(m: Model): Routine {
  const when: Routine["when"] = {};
  if (m.when === "schedule") {
    const s = m.schedule;
    switch (s.every) {
      case "hours":
        when.schedule = { every: "hours", hours: s.hours };
        break;
      case "week":
        when.schedule = { every: "week", days: s.days, at: s.at };
        break;
      case "month":
      case "quarter":
        when.schedule = { every: s.every, day: s.day, at: s.at };
        break;
      default:
        when.schedule = { every: s.every, at: s.at };
    }
  } else if (m.when === "change") {
    when.change = m.change.watch
      ? { watch: m.change.watch }
      : { systems: some(m.change.systems), kinds: some(m.change.kinds), changes: some(m.change.changes) };
  } else {
    when.found = { watches: m.found.watches, every: m.found.every || undefined, back: m.found.back || undefined };
  }
  // A schedule has no item for a rule to look at; a condition written by hand stays.
  const cond = m.when === "schedule" && m.only.kind === "rule" ? "" : writeIf(m.only);
  const out: Routine = { ...m.base, name: m.name.trim(), when, do: m.do, ask_first: m.ask };
  if (cond) out.if = cond;
  else delete out.if;
  return out;
}

