// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A routine as the editor shows it, in four parts (When, Only if, Do, Ask me first), and back.
// Nothing the editor can't show is lost: a condition written by hand is kept as it is.

import { quote, unquote } from "./cel";
import { t, tn } from "./i18n";
import { to } from "./router";
import type { Do, Routine, RoutineRun } from "./types";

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

/** Show the addresses a routine will use while keeping references to its answers intact. */
export function recipients(to?: string[], inputs?: Routine["inputs"]): string {
  return (to || []).flatMap((a) => a.startsWith("input.") ? inputs?.[a.slice(6)] ?? [] : a).join(", ");
}

export function setRecipients(step: { to?: string[] }, text: string, inputs?: Routine["inputs"]): void {
  const values = text.split(/[,;\s]+/).filter(Boolean);
  const ref = step.to?.length === 1 && step.to[0];
  if (inputs && ref && ref.startsWith("input.")) inputs[ref.slice(6)] = values;
  else step.to = values.length ? values : undefined;
}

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

/** Found is one thing a run found: what it is, the names of a few of them, and where to look at it. */
export interface Found {
  says: string;
  names: string;
  href: string;
}

/**
 * foundIn is what a run found. A name that is only a stand-in, such as "[person 1]", is left out:
 * the place the line leads to shows who it is.
 */
export const foundIn = (run: Pick<RoutineRun, "found">): Found[] =>
  (run.found || []).map((f) => {
    const names = (f.items || []).filter((x) => !/^\[[^\]]+\]$/.test(x));
    const more = f.count - (f.items || []).length;
    if (names.length && more > 0) names.push(tn(more, "and {n} more", "and {n} more"));
    return {
      says: f.says,
      names: names.join(", "),
      href: f.review ? to("review", f.review)
        : f.check_up ? to("checkup", f.check_up)
          : f.topic === "left_with_access" ? to("people", "left") : to("connections", f.system),
    };
  });

const NAME = /^[a-z0-9][a-z0-9_-]{0,63}$/;

/** taskBefore is the task whose result a step saves or emails: the last one before it. */
export const taskBefore = (list: Do[], i: number): Do["task"] => list.slice(0, i).reverse().find((d) => d.task)?.task;

/** resultProblem is what is still to say about the steps that save or email a result. */
export function resultProblem(list: Do[]): string {
  for (const [i, { result }] of list.entries()) {
    if (!result) continue;
    if (!taskBefore(list, i)) return t("Put the task before the step that saves or emails its result.");
    if (!result.save && !result.email) return t("Give the result a name to save it by, or email it.");
    if (result.save && !NAME.test(result.save)) return t("Write the result's name with lower-case letters, digits, - and _.");
  }
  return "";
}
