// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A task run for every row of a spreadsheet: which column fills in what, and what to say about the rows.

import { t, tn } from "../lib/i18n";
import { filled } from "../lib/picked";
import type { ListChange, ListCounts, ListDraft, ListRow, ListView, TaskInput } from "../lib/types";

/** Fill is where an input's value comes from: "=" and a column's name, SAME, or "" for nowhere. */
export type Fill = string;
export const SAME = "same";
export const column = (name: string): Fill => "=" + name;
/** columnOf is the column that fills in an input, if one does. */
export const columnOf = (f: Fill | undefined): string | undefined => (f?.startsWith("=") ? f.slice(1) : undefined);

/** The whole name of a person, which fills in the first and the last name. */
export const FULL = "@name";
/** The same with the last name first. */
export const TURNS = "@name_turns";
const NAME_PARTS = ["first_name", "last_name"];

/**
 * fillsFrom is where each input's value comes from, as the match has it. An input no column fits
 * stays the same for every row when it needs a value or has one already.
 */
export function fillsFrom(match: Record<string, string>, inputs: TaskInput[], values: Record<string, unknown>): Record<string, Fill> {
  const out: Record<string, Fill> = {};
  for (const [name, to] of Object.entries(match)) if (to) out[to === TURNS ? FULL : to] = column(name);
  for (const i of inputs) out[i.key] ??= filled(values[i.key]) || (i.required && !(out[FULL] && NAME_PARTS.includes(i.key))) ? SAME : "";
  return out;
}

/** give sets where an input's value comes from. A column fills in one input, so it leaves the other. */
export function give(fills: Record<string, Fill>, key: string, to: Fill): Record<string, Fill> {
  const out = { ...fills };
  if (columnOf(to) !== undefined) for (const k of Object.keys(out)) if (out[k] === to) out[k] = "";
  out[key] = to;
  return out;
}

/** matchOf is what each column fills in, as the check takes it. */
export function matchOf(columns: string[], fills: Record<string, Fill>, turns = false): Record<string, string> {
  const out: Record<string, string> = {};
  for (const c of columns) {
    const key = Object.keys(fills).find((k) => fills[k] === column(c) && !(fills[FULL] && NAME_PARTS.includes(k))) || "";
    out[c] = key === FULL && turns ? TURNS : key;
  }
  return out;
}

/** asked are the inputs to match: with a whole name, its two parts are not asked for. */
export const asked = (inputs: TaskInput[], fills: Record<string, Fill>): TaskInput[] =>
  fills[FULL] ? inputs.filter((i) => !NAME_PARTS.includes(i.key)) : inputs;

/**
 * matched says every input that needs a value gets one, and at least one from a column. A picked
 * thing brings what it is inside, so that can stay empty when a column says which thing it is.
 */
export const matched = (inputs: TaskInput[], fills: Record<string, Fill>, values: Record<string, unknown>): boolean =>
  Object.values(fills).some((f) => columnOf(f) !== undefined) &&
  asked(inputs, fills).every((i) => !i.required || columnOf(fills[i.key]) !== undefined || (fills[i.key] === SAME && filled(values[i.key])) || inputs.some((x) => x.within === i.key && columnOf(fills[x.key]) !== undefined));

/** samples are the first values of the column an input is filled in from. */
export function samples(draft: Pick<ListDraft, "columns" | "first">, fill: Fill | undefined): string[] {
  const at = draft.columns.indexOf(columnOf(fill) ?? "");
  return at < 0 ? [] : draft.first.map((r) => r[at] || "").filter(Boolean).slice(0, 3);
}

/** changeLines say what one change of a row does, one line for each value it sets. */
export function changeLines(c: ListChange): { what: string; now: string; after: string }[] {
  if (c.values?.length) return c.values.map((v) => ({ what: v.field, now: (v.has_before && v.before) || "", after: v.after || "" }));
  return [{ what: c.title, now: "", after: (c.names || []).join(", ") }];
}

/** rowWords says a row's state in words. */
export function rowWords(state: string): string {
  switch (state) {
    case "waiting": return t("Not checked yet");
    case "ready": return t("Ready");
    case "wrong": return t("Left out");
    case "nothing": return t("Nothing to change");
    case "out": return t("You left it out");
    case "running": return t("Running");
    case "done": return t("Done");
    case "failed": return t("Failed");
    case "stopped": return t("Stopped");
    case "not_run": return t("Not run");
    case "undone": return t("Undone");
  }
  return "";
}

export function rowDot(state: string): "ok" | "warn" | "bad" | "none" {
  if (state === "done") return "ok";
  if (state === "failed" || state === "stopped" || state === "wrong") return "bad";
  return state === "running" ? "warn" : "none";
}

const ORDER = ["wrong", "failed", "stopped"];
/** inOrder puts the rows someone has to look at first, and keeps the spreadsheet's order otherwise. */
export const inOrder = (rows: ListRow[]): ListRow[] => [...rows.filter((r) => ORDER.includes(r.state)), ...rows.filter((r) => !ORDER.includes(r.state))];

/** working says the list is being checked, run or undone, so it is read again. */
export const working = (l: Pick<ListView, "state">): boolean => ["checking", "running", "undoing"].includes(l.state);

/** ran says the rows have run: what there is now is a result. */
export const ran = (l: Pick<ListView, "state">): boolean => ["done", "stopped", "undone"].includes(l.state);

/** asideLine says which rows do not run, next to the button that runs the others. */
export function asideLine(l: ListCounts, without: number): string {
  const out = l.wrong + without;
  return [out ? tn(out, "{n} row is left out", "{n} rows are left out") : "", l.nothing ? tn(l.nothing, "{n} row has nothing to change", "{n} rows have nothing to change") : ""].filter(Boolean).join(" · ");
}

/** permanentRows is how many of the rows that will run change something that cannot be undone. */
export const permanentRows = (rows: ListRow[], without: Set<number>): number =>
  rows.filter((r) => r.state === "ready" && !without.has(r.n) && r.changes?.some((c) => c.undo === "no")).length;

/** headline says how a list went. */
export function headline(l: ListView): string {
  if (l.state === "undone") return t("Undone.");
  const line = t("{done} of {n} done", { done: l.done + l.undone, n: l.total });
  if (l.state === "stopped") return t("Stopped: {line}", { line });
  return l.failed ? t("Some rows didn't work: {line}", { line }) : line;
}
