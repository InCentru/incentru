// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The person or thing a task was started for from its page, waiting for the task's form to
// open. In memory only, so the name never reaches an address or a window's title. And how a
// form's picked people and things are sent.

import type { FindItem, TaskInput } from "./types";
import { holds } from "./unsaved";

let held: { task: string; item: FindItem } | undefined;

export function setPicked(task: string, item: FindItem): void {
  held = { task, item };
}

/** takePicked gives the person or thing once, to the task it was meant for. */
export function takePicked(task: string): FindItem | undefined {
  const h = held;
  held = undefined;
  return h?.task === task ? h.item : undefined;
}

/** One of the people a task was started for, and the systems it runs on for them; all when left out. */
export interface Chosen {
  item: FindItem;
  systems?: string[];
}
let group: { task: string; people: Chosen[] } | undefined;

/** setGroup keeps the people a task was started for until its form opens. */
export function setGroup(task: string, people: Chosen[]): void {
  group = { task, people };
}

/** takeGroup gives the people once, to the task they were meant for. */
export function takeGroup(task: string): Chosen[] {
  const g = group;
  group = undefined;
  return g?.task === task ? g.people : [];
}

/** sentEach is what the Client is sent for them. */
export const sentEach = (people: Chosen[]) => people.map((p) => ({ person: one(p.item), systems: p.systems }));

let filledIn: { task: string; values: Record<string, unknown> } | undefined;

/** setFilled keeps values for a task's form until it opens, such as the text of an email. */
export function setFilled(task: string, values: Record<string, unknown>): void {
  filledIn = { task, values };
}

/** takeFilled gives the values once, to the task they were meant for. */
export function takeFilled(task: string): Record<string, unknown> {
  const f = filledIn;
  filledIn = undefined;
  return f?.task === task ? f.values : {};
}

holds(() => !!(held || group || filledIn));

/** kindsOf are the kinds an input picks from; none when it takes no person or thing. */
export const kindsOf = (i: TaskInput): string[] => (i.kinds?.length ? i.kinds : i.pick ? [i.pick] : []);

/**
 * inList says a thing of a kind, from the list with the label, is one the list wanted holds.
 * People and groups have one list each, whatever a system calls it.
 */
export const inList = (kind: string, label: string | undefined, wanted: string | undefined): boolean =>
  !wanted || !label || kind === "person" || kind === "group" || label === wanted;

/** slotFor is the first input that takes the person or thing. */
export const slotFor = (inputs: TaskInput[], item: FindItem): TaskInput | undefined =>
  inputs.find((i) => kindsOf(i).includes(item.kind) && inList(item.kind, item.label, i.list));

/** filled says an input has a value. */
export function filled(v: unknown): boolean {
  if (Array.isArray(v)) return v.length > 0;
  return v !== undefined && v !== null && String(v).trim() !== "";
}

/** itemsOf are the items of a list, given as one or as text with one on each line or between commas. */
export const itemsOf = (v: unknown): string[] =>
  (Array.isArray(v) ? v.map(String) : String(v ?? "").split(/\n|,/)).map((x) => x.trim()).filter(Boolean);

const one = (v: unknown): unknown => {
  if (!v || typeof v !== "object") return v;
  const item = v as FindItem;
  if (item.kind === "person") return { person: item.id, title: item.title, accounts: item.accounts };
  return { id: item.id, system: item.system || "", kind: item.kind, title: item.title };
};

/** sent is what the Client is sent for an input: picked people and things as a task reads them. */
export function sent(i: TaskInput, v: unknown): unknown {
  if (!i.pick) return v;
  return Array.isArray(v) ? v.map(one) : one(v);
}
