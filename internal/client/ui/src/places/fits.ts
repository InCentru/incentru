// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The tasks that fit a person or a thing, and what was done to them, for their pages.

import { inList } from "../lib/picked";
import type { Account, ActionSummary, PersonView, TaskAbout, TaskRun, TaskSummary } from "../lib/types";
import { withoutTasks } from "./actions";
import { single } from "./tasks";

export interface Fit {
  id: string;
  /** The task's title, with the system's name when another task has the same title. */
  label: string;
  /** The account states the task is for. */
  fits: string[];
}

const RECIPE = "recipe:";
const JOB = "job:";
const on = (task: TaskSummary, systems: Set<string>) => (task.systems || []).some((s) => systems.has(s));

/**
 * fitting are the tasks with an input of the kind that run on one of the systems. A system's
 * task that is part of a ready-made task listed here is left out, as the ready-made one runs it.
 * The same job in several of the systems is there once.
 * A task for accounts in some state is there only when one of states is among them. Ready-made
 * tasks, which span systems, come last.
 */
export function fitting(tasks: TaskSummary[], kind: string, systems: string[], states: string[] = []): Fit[] {
  const where = new Set(systems);
  const now = (k: TaskSummary) => !k.fits?.length || k.fits.some((f) => states.includes(f));
  const fit = (k: TaskSummary) => (k.picks || []).includes(kind) && on(k, where) && now(k);
  // A job stands for the tasks of the systems it runs on, when it runs on several of these.
  const jobs = tasks.filter((k) => k.id.startsWith(JOB) && fit(k) && (k.systems || []).filter((s) => where.has(s)).length > 1);
  const covered = new Set(jobs.map((k) => k.id));
  const found = [...jobs, ...single(tasks).filter((k) => fit(k) && !(k.every && covered.has(k.every)))];
  const ready = new Set(found.filter((k) => k.id.startsWith(RECIPE)).map((k) => k.id.slice(RECIPE.length)));
  const shown = found.filter((k) => !(k.joins && ready.has(k.joins)) && !(k.part_of && ready.has(k.part_of.slice(RECIPE.length))));
  shown.sort((a, b) => Number(a.id.startsWith(RECIPE)) - Number(b.id.startsWith(RECIPE)));
  const titles = new Map<string, number>();
  for (const k of shown) titles.set(k.title, (titles.get(k.title) || 0) + 1);
  return shown.map((k) => ({
    id: k.id,
    label: (titles.get(k.title) || 0) > 1 && k.systems?.length === 1 ? `${k.title} · ${k.systems[0]}` : k.title,
    fits: k.fits || [],
  }));
}

/**
 * actionsFor are the actions with an input that takes the thing, on one of the systems, that the
 * tasks don't offer there already. Kinds no word exists for are all "other", so those must come
 * from the list with the thing's label. Actions for specialists are left out.
 */
export function actionsFor(actions: ActionSummary[], tasks: TaskSummary[], kind: string, label: string, systems: string[]): ActionSummary[] {
  const takes = (a: ActionSummary) =>
    (a.picks || []).some((p) => p.kinds.includes(kind) && inList(kind, label, p.list) && (!!p.list || kind !== "other"));
  return withoutTasks(actions, tasks).filter((a) => !a.expert && systems.includes(a.system) && takes(a));
}

/** states are the states of an account a task can fit. */
export function states(a: Account): string[] {
  const out: string[] = [];
  if (a.on === false) out.push("off");
  if (a.two_step === false) out.push("two_step_off");
  return out;
}

/** forAccount is the person's task that fits the account's state, on its system, if there is one. */
export function forAccount(tasks: TaskSummary[], a: Account): TaskSummary | undefined {
  const now = states(a);
  if (!now.length) return undefined;
  return tasks.find(
    (k) => (k.picks || []).includes("person") && (k.systems || []).includes(a.system) && (k.fits || []).some((f) => now.includes(f)),
  );
}

/**
 * forPerson are the tasks for a person. main is the one that fits how their accounts are now, such
 * as turned off; it comes first. For most people there is none.
 */
export function forPerson(tasks: TaskSummary[], person: PersonView): { fits: Fit[]; main?: string } {
  const found = fitting(tasks, "person", person.accounts.map((a) => a.system), person.accounts.flatMap(states));
  const one = single(tasks);
  const main = person.accounts
    .flatMap((a) => { const k = forAccount(one, a); return k ? [k.id, k.every] : []; })
    .find((id) => id && found.some((f) => f.id === id));
  return { fits: main ? [...found.filter((f) => f.id === main), ...found.filter((f) => f.id !== main)] : found, main };
}

/** runsAbout are the runs given the person or thing, newest first as they come. */
export function runsAbout(runs: TaskRun[], match: (a: TaskAbout) => boolean): TaskRun[] {
  return runs.filter((r) => (r.about || []).some(match));
}
