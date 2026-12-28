// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the table of who has access says in words, and the way from someone who left to the task
// that takes their access away.

import { post } from "../lib/api";
import { t } from "../lib/i18n";
import { setGroup, setPicked } from "../lib/picked";
import { to } from "../lib/router";
import type { AccessCell, AccessRow, AccessView, FindItem, ReviewPerson, TaskSummary } from "../lib/types";
import { when } from "../lib/when";
import { type Fit, fitting } from "./fits";

export const LEAVING = "recipe:someone_leaving";

/** filterName is what a filter's chip says. main is the main list of people. */
export function filterName(key: string, main = ""): string {
  switch (key) {
    case "left": return t("Left, still has access");
    case "admins": return t("Administrators");
    case "no_two_step": return t("No second step");
    case "unused": return t("Not signed in for 90 days");
    case "off_elsewhere": return t("Off in one, not in another");
    case "not_in_main": return main ? t("Not in {system}", { system: main }) : t("Not in the main list");
  }
  return t("Everyone");
}

/** askedOf is what a filter asks of each account, for saying where it is not known. */
export function askedOf(filter: string): string {
  switch (filter) {
    case "admins": return t("Administrator");
    case "no_two_step": return t("Second step");
    case "unused": return t("Last sign-in");
  }
  return t("On or off");
}

/** saidOf is what a filter asks of each account, as a system's unsaid names it. */
export function saidOf(filter: string): string {
  switch (filter) {
    case "admins": return "admin";
    case "no_two_step": return "two_step";
    case "unused": return "last_sign_in";
  }
  return "on";
}

/** unsays says a system tells of no account what is asked (see saidOf), apart from administrators by a group or a role. */
export const unsays = (unsaid: string[] = [], what: string): boolean =>
  unsaid.includes(what) || (what === "admin" && unsaid.includes("other_admins"));

/** unsaidWords name what a system says of none of its accounts. */
export function unsaidWords(unsaid: string[]): string {
  const words: Record<string, string> = {
    on: t("whether an account is on"), admin: t("administrator"), other_admins: t("who else is an administrator"), two_step: t("second step"), last_sign_in: t("last sign-in"),
  };
  return unsaid.map((u) => words[u]).filter(Boolean).join(", ");
}

/** stateWords say whether an account is on, and never guess. */
export const stateWords = (c: AccessCell, unsaid: string[] = []): string =>
  c.on ? t("On") : c.on === false ? t("Turned off") : unsaid.includes("on") ? t("Has an account") : t("On or off: not known");

/**
 * cellFacts are what is known of an account; the last one names what is not. What the system says of
 * no account is left out: the page says that once.
 */
export function cellFacts(c: AccessCell, unsaid: string[] = []): string[] {
  const out: string[] = [];
  const unknown: string[] = [];
  if (c.outside) out.push(t("Customer or contact"));
  if (c.admin) out.push(c.admin_by ? t("Administrator, through {group}", { group: c.admin_by }) : t("Administrator"));
  else if (c.admin === null && !unsays(unsaid, "admin")) unknown.push(t("administrator"));
  if (c.two_step === null) {
    if (!unsaid.includes("two_step")) unknown.push(t("second step"));
  } else out.push(c.two_step ? t("Second step on") : t("No second step"));
  if (c.last_sign_in) out.push(t("Last sign-in {when}", { when: when(c.last_sign_in) }));
  else if (!unsaid.includes("last_sign_in")) unknown.push(t("last sign-in"));
  if (unknown.length) out.push(t("Not known: {things}", { things: unknown.join(", ") }));
  return out;
}

/** leaving says the task that takes someone's access away can do so on one of the systems. */
export const leaving = (tasks: TaskSummary[], row: AccessRow): boolean => {
  const still = row.cells.filter((c) => c.left && !c.fine).map((c) => c.system);
  return tasks.some((k) => k.id === LEAVING && (k.systems || []).some((s) => still.includes(s)));
};

/** personOf is the person of a row, with the accounts that are still theirs when they left. */
function personOf(row: AccessRow): FindItem {
  const still = row.cells.filter((c) => c.left && !c.fine).map((c) => c.account);
  return { kind: "person", id: row.id, title: row.name, detail: row.email, accounts: still.length ? still : undefined };
}

/** pickLeaver fills the task in for the person and gives its address. The name stays in memory. */
export function pickLeaver(row: AccessRow): string {
  setPicked(LEAVING, personOf(row));
  return to("task", LEAVING);
}

/** foundIn are the systems with an account the filter found, where the task can take it away. */
export function foundIn(tasks: TaskSummary[], row: AccessRow): string[] {
  const can = new Set(tasks.filter((k) => k.id === LEAVING).flatMap((k) => k.systems || []));
  return [...new Set(row.cells.filter((c) => c.found && can.has(c.system)).map((c) => c.system))];
}

/** takeFound fills the task in for the accounts the filter found, and leaves the person's others alone. */
export function takeFound(tasks: TaskSummary[], row: AccessRow): string {
  const systems = foundIn(tasks, row);
  const accounts = row.cells.filter((c) => c.found && systems.includes(c.system)).map((c) => c.account);
  setGroup(LEAVING, [{ item: { kind: "person", id: row.id, title: row.name, detail: row.email, accounts }, systems }]);
  return to("task", LEAVING);
}

/** MAX_PEOPLE is the most people one task takes. */
export const MAX_PEOPLE = 100;

const inSystems = (row: AccessRow): string[] => [...new Set(row.cells.map((c) => c.system))];

/** forMany are the tasks that take several people and run on a system one of them is in. */
export const forMany = (tasks: TaskSummary[], rows: AccessRow[]): Fit[] =>
  fitting(tasks.filter((k) => k.many), "person", rows.flatMap(inSystems));

/** startFor fills a task in for the people and gives its address. */
export function startFor(task: string, rows: AccessRow[]): string {
  setGroup(task, rows.map((r) => ({ item: personOf(r) })));
  return to("task", task);
}

/** takeAway fills the task that takes access away in for what a review removes, and gives its address. */
export function takeAway(people: ReviewPerson[]): string {
  setGroup(LEAVING, people.map((p) => ({ item: { kind: "person", id: p.id, title: p.name, detail: p.email, accounts: p.accounts }, systems: p.systems })));
  return to("task", LEAVING);
}

/** leavingFor is the address of the task, filled in, when just one person left and the task can help; else "". */
export async function leavingFor(tasks: TaskSummary[]): Promise<string> {
  const v = await post<AccessView>("/api/access", { filter: "left", limit: 2 });
  return v.total === 1 && leaving(tasks, v.rows[0]) ? pickLeaver(v.rows[0]) : "";
}
