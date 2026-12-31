// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// When a task stops because it would change too much: the rules of a routine's task, and what they leave open.

import { N_, locale, t, tn } from "./i18n";
import type { BrakeOver, BrakeRun } from "./approvals";
import type { StopRule, TaskBrake } from "./types";

export type Kind = NonNullable<StopRule["of"]>;

/** OF are the changes a rule can count, "" for all of them. */
export const OF: ["" | Kind, string][] = [
  ["", N_("would be made, changed or taken away")],
  ["made", N_("would be made")],
  ["changed", N_("would be changed")],
  ["turned_off", N_("would be turned off")],
  ["removed", N_("would be removed")],
];

/** MOST is how many rules a task can have. */
export const MOST = 8;

export const isShare = (r: StopRule): boolean => "more_than_percent" in r;
export const amount = (r: StopRule): number | undefined => (isShare(r) ? r.more_than_percent : r.more_than) ?? undefined;

/** rule is a rule with only what it needs. Without a number it is not ready to be saved. */
export function rule(n: number | undefined, share: boolean, of: "" | Kind = ""): StopRule {
  return { ...(share ? { more_than_percent: n } : { more_than: n }), ...(of ? { of } : {}) };
}

/** isWrong says a rule has no number, or one it can't have. A share is of a list, so it needs one. */
export function isWrong(r: StopRule, through: boolean): boolean {
  const n = amount(r);
  if (n === undefined || !Number.isInteger(n)) return true;
  return isShare(r) ? !through || n < 1 || n > 100 : n < 0;
}

/**
 * uncovered are the changes that take something away and that no rule counts. The rules of the routine
 * stand in for the task's own. A share covers nothing when the task goes through no list.
 */
export function uncovered(takesAway: Kind[], rules: StopRule[] | undefined, own: StopRule[], through: boolean): Kind[] {
  const all = rules?.length ? rules : own;
  return takesAway.filter((kind) => !all.some((r) => (!r.of || r.of === kind) && amount(r) !== undefined && (!isShare(r) || through)));
}

/** bounded says a rule stops the task at a number of changes of any kind. */
export const bounded = (rules: StopRule[] | undefined, own: StopRule[]): boolean =>
  (rules?.length ? rules : own).some((r) => !r.of && !isShare(r) && amount(r) !== undefined);

/** brakeProblem is what is still to say before a routine with this task can be saved. */
export function brakeProblem(brake: Pick<TaskBrake, "takes_away" | "rules">, rules: StopRule[] | undefined, through: boolean, scheduled: boolean): string {
  if (rules?.some((r) => isWrong(r, through))) return t("Write a whole number for when the task stops. A part of the list is from 1 to 100.");
  if (!scheduled) return "";
  const [kind] = uncovered(brake.takes_away, rules, brake.rules, through);
  if (kind === "turned_off") return t("Say how many the task may turn off before it stops.");
  return kind ? t("Say how many the task may remove before it stops.") : "";
}

/** ruleWords say when a rule stops a task. */
export function ruleWords(r: StopRule): string {
  const n = isShare(r) ? `${amount(r)}%` : (amount(r) ?? 0).toLocaleString(locale());
  switch (r.of) {
    case "made": return t("Stops above {n} made", { n });
    case "changed": return t("Stops above {n} changed", { n });
    case "turned_off": return t("Stops above {n} turned off", { n });
    case "removed": return t("Stops above {n} removed", { n });
  }
  return t("Stops above {n} changes", { n });
}

/** would says how much a stopped run was to change, of the kind its rule counts. */
export function would(of: StopRule["of"], n: number): string {
  switch (of) {
    case "made": return tn(n, "{n} would be made.", "{n} would be made.", { n: n.toLocaleString(locale()) });
    case "changed": return tn(n, "{n} would be changed.", "{n} would be changed.", { n: n.toLocaleString(locale()) });
    case "turned_off": return tn(n, "{n} would be turned off.", "{n} would be turned off.", { n: n.toLocaleString(locale()) });
    case "removed": return tn(n, "{n} would be removed.", "{n} would be removed.", { n: n.toLocaleString(locale()) });
  }
  return tn(n, "It would make {n} change.", "It would make {n} changes.", { n: n.toLocaleString(locale()) });
}

/** never compares that with the runs before it, or is "" for the first run. */
export const never = (most: number, runs: number): string =>
  !runs ? "" : tn(runs, "In the run before it was {most}.", "In the last {n} runs it was never more than {most}.", { most: most.toLocaleString(locale()) });

/** counted is how much a run was to change, of the kind a rule counts. */
export const counted = (r: BrakeRun, of: StopRule["of"]): number => (of ? r[of] : r.made + r.changed + r.turned_off + r.removed);

/** COMPARED is how many earlier runs a stopped one is compared with. */
export const COMPARED = 30;

/** stoppedWords say what a stopped run was to change beside the runs before it, which are the newest first. */
export function stoppedWords(over: BrakeOver, earlier: BrakeRun[]): string {
  const usual = earlier.filter((r) => !r.stopped && !r.released && !r.picked).slice(0, COMPARED);
  return [would(over.of, over.n), never(Math.max(0, ...usual.map((r) => counted(r, over.of))), usual.length)].filter(Boolean).join(" ");
}

/** allWords name the button that makes all the changes of a stopped run. */
export function allWords(over: BrakeOver): string {
  const n = over.n.toLocaleString(locale());
  switch (over.of) {
    case "made": return t("Make all {n}", { n });
    case "changed": return t("Change all {n}", { n });
    case "turned_off": return t("Turn off all {n}", { n });
    case "removed": return t("Remove all {n}", { n });
  }
  return t("Make all {n} changes", { n });
}
