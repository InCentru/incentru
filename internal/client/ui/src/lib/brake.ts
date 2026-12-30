// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// When a task stops because it would change too much: the rules of a routine's task, and what they leave open.

import { N_, t } from "./i18n";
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

/** brakeProblem is what is still to say before a routine with this task can be saved. */
export function brakeProblem(brake: Pick<TaskBrake, "takes_away" | "rules">, rules: StopRule[] | undefined, through: boolean, scheduled: boolean): string {
  if (rules?.some((r) => isWrong(r, through))) return t("Write a whole number for when the task stops. A part of the list is from 1 to 100.");
  if (!scheduled) return "";
  const [kind] = uncovered(brake.takes_away, rules, brake.rules, through);
  if (kind === "turned_off") return t("Say how many the task may turn off before it stops.");
  return kind ? t("Say how many the task may remove before it stops.") : "";
}
