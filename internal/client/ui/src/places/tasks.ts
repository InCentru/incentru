// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the Tasks screens show, worked out from the Client's answers.

import { literal } from "../lib/cel";
import { EVERY, NONE, type Systems } from "../lib/clients";
import { N_, t, tn } from "../lib/i18n";
import { to } from "../lib/router";
import { local } from "../lib/when";
import type { Customer, PreviewRow, Routine, TaskForm, TaskFormStep, TaskFormSystem, TaskInput, TaskPlan, TaskRun, TaskItemView, TaskShown, TaskStepView, TaskSummary, TaskSystemView } from "../lib/types";

/** FAMILIES are the kinds of work, in the order Tasks shows them. */
export const FAMILIES: [string, string][] = [
  ["website", N_("Website")],
  ["shop", N_("Shop")],
  ["people", N_("People and access")],
  ["files", N_("Files")],
  ["helpdesk", N_("Helpdesk")],
  ["messages", N_("Messages")],
  ["devices", N_("Devices")],
  ["reports", N_("Reports")],
];

export interface TaskGroup {
  key: string;
  title: string;
  tasks: TaskRow[];
}

export interface TaskRow {
  id: string;
  title: string;
  line: string;
  problem?: boolean;
  /** The systems to choose one of, for a task that runs on one at a time and that many have. */
  on?: { id: string; system: string }[];
}

/** A_FEW is how many systems are named one by one, or shown each with all their changes. */
export const A_FEW = 3;

/** where names the systems, or counts them when there are more than a few. */
export const where = (systems: string[] | null | undefined): string =>
  (systems || []).length > A_FEW ? tn(systems!.length, "{n} system", "{n} systems") : (systems || []).join(", ");

const JOB = "job:";

/**
 * once has each job there once: it leaves out the tasks of one system that another in the list
 * does on several at once, and the parts of a ready-made task in the list.
 */
export function once(tasks: TaskSummary[]): TaskSummary[] {
  const several = new Set(tasks.filter((k) => k.several && (k.systems || []).length > 1).map((k) => k.id));
  const ids = new Set(tasks.map((k) => k.id));
  return tasks.filter((k) => (k.several ? several.has(k.id) : !k.every || !several.has(k.every)) && !(k.part_of && ids.has(k.part_of)));
}

/** single leaves out the tasks for several systems at once, where a person or a thing of one system is shown. */
export const single = (tasks: TaskSummary[]): TaskSummary[] => tasks.filter((k) => !k.several);

/** line is what stands under a task's name: where it runs, and that it asks first. */
export function line(task: TaskSummary): string {
  if (task.problem) return task.problem;
  return [where(task.systems), task.changes ? t("Waits for your OK") : ""].filter(Boolean).join(" · ");
}

/** partOf names the ready-made task a system's task is part of, or is "". */
export function partOf(task: TaskSummary, tasks: TaskSummary[]): string {
  const whole = task.part_of && tasks.find((k) => k.id === task.part_of);
  return whole ? t("Part of {task}", { task: whole.title }) : "";
}

/** oneOf says the rows are the same job in different systems, or one task that many systems have. */
const oneOf = (row: TaskSummary[]): boolean =>
  row.length > A_FEW || (row.length > 1 && !!row[0].same?.startsWith(JOB) && new Set(row.map((k) => (k.systems || []).join())).size === row.length);

type Kind = Pick<TaskSummary, "id" | "family" | "joins">;

/** overPeriod says a task is a report over a period, which needs days of data. */
export const overPeriod = (k: Kind): boolean => k.family === "reports" || /^recipe:.*report$/.test(k.id) || /report$/.test(k.joins || "");

/** nowFirst puts the tasks that give an answer at once before the reports over a period. */
export const nowFirst = <T extends Kind>(tasks: T[]): T[] => [...tasks.filter((k) => !overPeriod(k)), ...tasks.filter(overPeriod)];

/** ownId is the id of a task a person made, in the address of its editor, or "". */
export const ownId = (task: string): string => (task.startsWith("own:") ? task.slice(4) : "");

/**
 * groups puts the tasks a person made first, and the others under their kind of work. With
 * system, only the tasks that run there.
 */
export function groups(tasks: TaskSummary[], system?: string | null): TaskGroup[] {
  const here = system ? single(tasks).filter((k) => (k.systems || []).includes(system)) : once(tasks);
  const own = { key: "own", title: t("Your tasks"), tasks: here.filter((k) => k.own).map((k) => ({ id: k.id, title: k.title, line: line(k), problem: !!k.problem })) };
  const shown = nowFirst(here.filter((k) => !k.own));
  const known = new Set(FAMILIES.map(([f]) => f));
  const out: TaskGroup[] = [...FAMILIES, ["", N_("Other")] as [string, string]].map(([key, title]) => ({
    key: key || "other",
    title: t(title),
    tasks: shown
      .filter((k) => (key ? k.family === key : !known.has(k.family || "")))
      .reduce<TaskSummary[][]>((rows, k) => {
        const row = k.same ? rows.find((r) => r[0].same === k.same) : undefined;
        if (row) row.push(k);
        else rows.push([k]);
        return rows;
      }, [])
      .flatMap((row): TaskRow[] =>
        oneOf(row)
          ? [{ id: row[0].same!, title: row[0].same_title || row[0].title, line: line({ ...row[0], systems: row.flatMap((k) => k.systems || []) }),
              on: row.map((k) => ({ id: k.id, system: (k.systems || []).join(", ") })) }]
          : row.map((k) => ({ id: k.id, title: k.title, line: (system && partOf(k, tasks)) || line(k) })),
      ),
  }));
  return [own, ...out].filter((g) => g.tasks.length);
}

export interface ChangeRow {
  system: string;
  /** What the change does and to whom, in one sentence. */
  does: string;
  /** What is known of when or how it is worked out. */
  note?: string;
  /** What undoing the change does. */
  undoHow?: string;
  /** Each value it sets. */
  rows: PreviewRow[];
  /** It already is so: nothing is changed. */
  same?: boolean;
  /** A problem with this change, in words. */
  problem?: string;
}

const changing = (s: TaskStepView) => s.changes && s.on && !s.skipped;

/** still says everything the step would change already is so. */
const still = (s: TaskStepView) => !!s.items?.length && s.items.every((i) => i.same);

/** changes are what a task will change, one row for each change, system by system. */
export function changes(systems: TaskSystemView[] | null): ChangeRow[] {
  const rows: ChangeRow[] = [];
  for (const sys of systems || []) {
    if (sys.off || sys.left_out || sys.things) continue;
    for (const step of (sys.steps || []).filter(changing)) {
      if (step.later) {
        const wait = step.wait_days ? tn(step.wait_days, "After {n} day", "After {n} days") : "";
        const known = step.does?.length ? step.does : step.names?.length ? step.names.map((n) => `${step.title}: ${n}`) : [];
        const note = [wait, ...(sys.details || []), known.length || sys.details?.length ? "" : t("Worked out when it runs")].filter(Boolean).join(" · ");
        for (const does of known.length ? known : [step.title]) rows.push({ system: sys.system, does, rows: [], note: note || undefined });
        continue;
      }
      for (const item of step.items || []) {
        const problem = [step.blocked, ...(item.problems || [])].filter(Boolean).join(" ") || undefined;
        const p = item.preview;
        rows.push({
          system: sys.system, does: p?.does || p?.summary || step.title, rows: p?.rows || [],
          undoHow: item.same ? undefined : p?.undo_how, problem, same: item.same || undefined,
        });
      }
    }
  }
  return rows;
}

/** split parts the values incentru read now, where they differ, from the others a change sends. A value that is empty now and stays so says nothing. */
export function split(rows?: PreviewRow[] | null): { read: PreviewRow[]; sent: PreviewRow[] } {
  const read = (rows || []).filter((r) => r.has_before && (r.before || "") !== (r.after || ""));
  return { read, sent: (rows || []).filter((r) => !read.includes(r) && !(r.has_before && !r.before && !r.after)) };
}

/** already says why nothing changes: the values as they are now, such as "Account: not locked". */
export const already = (row: ChangeRow): string => row.rows.map((r) => `${r.field}: ${r.after || t("nothing")}`).join(" · ");

/** MANY is how many sentences stand for a system's changes before the others are counted. */
const MANY = 3;

/**
 * perSystem is one row for each system, those with a problem first: its change, or what its
 * changes are when it has several.
 */
export function perSystem(rows: ChangeRow[]): (ChangeRow & { all: ChangeRow[] })[] {
  const by = new Map<string, ChangeRow[]>();
  for (const r of rows) by.set(r.system, [...(by.get(r.system) || []), r]);
  const out = [...by.entries()].map(([system, all]) => {
    const problem = [...new Set(all.map((r) => r.problem).filter(Boolean))].join(" ") || undefined;
    if (all.length === 1) return { ...all[0], problem, all };
    const undoHow = [...new Set(all.map((r) => r.undoHow).filter(Boolean))].join(" ") || undefined;
    const says = [...new Set(all.map((r) => r.does))];
    const more = says.length - MANY;
    return { system, does: [...says.slice(0, MANY), ...(more > 0 ? [tn(more, "and {n} more", "and {n} more")] : [])].join(" · "), rows: [], problem, undoHow, all };
  });
  return [...out.filter((r) => r.problem), ...out.filter((r) => !r.problem)];
}

/** lacking says a step is about someone or something the person did not pick, so it does not run. */
export const lacking = (step: Pick<TaskFormStep, "needs">, has: (key: string) => boolean): boolean => (step.needs || []).some((k) => !has(k));

const WORST = ["failed", "stopped", "running", "waiting", "pending", "scheduled", "undone", "cancelled", "done", "read", "skipped"];

/** systemState is how one system of a run is: the state of its step that matters most, or "partly" when only some of its changes are undone. */
export function systemState(sys: TaskSystemView): string {
  const steps = (sys.steps || []).filter((s) => s.on && !s.skipped);
  const states = steps.flatMap((s) => (s.items?.length ? s.items.map((i) => i.state || s.state) : [s.state]));
  const worst = WORST.find((w) => states.includes(w)) || "";
  const stays = steps.some((s) => s.changes && s.items?.some((i) => (i.state || s.state) === "done" && !i.unchanged));
  return worst === "undone" && stays ? "partly" : worst;
}

/** made is how many changes a run made that still stand. What was already so is not one. */
export const made = (run: TaskRun): number =>
  (run.systems || []).flatMap((s) => (s.steps || []).filter((st) => st.changes).flatMap((st) => (st.items || []).filter((i) => (i.state || st.state) === "done" && !i.unchanged))).length;

/** undoable is how many of a run's changes can be undone. */
export const undoable = (run: TaskRun): number =>
  (run.systems || []).flatMap((s) => s.steps || []).flatMap((s) => s.items || []).filter((i) => i.can_undo).length;

/** failedFirst puts the systems where something failed before the others. */
export const failedFirst = (systems: TaskSystemView[]): TaskSystemView[] => {
  const failed = (s: TaskSystemView) => ["failed", "stopped"].includes(systemState(s));
  return [...systems.filter(failed), ...systems.filter((s) => !failed(s))];
};

/** wentWrong are the changes of a run that did not work, with why. Things of a list are not in it: the list has them first. */
export const wentWrong = (systems: TaskSystemView[] | null): { system: string; does: string; why: string }[] =>
  (systems || []).filter((s) => !s.off && !s.left_out && !s.things).flatMap((s) =>
    (s.steps || []).filter((st) => st.on && !st.skipped).flatMap((st) =>
      (st.items?.length ? st.items : [{ state: st.state } as TaskItemView])
        .filter((i) => (i.state || st.state) === "failed")
        .map((i) => ({ system: s.system, does: i.preview?.does || i.preview?.summary || st.title, why: [st.blocked, i.message, ...(i.problems || [])].filter(Boolean).join(" ") }))));

/** PICK is how many systems a task has before they are picked from a list with a search. */
export const PICK = 6;

/** clientOf is the id of the client whose systems, of all these, are just the ticked ones, or "". */
export function clientOf(ticked: string[], all: string[], clients: Customer[], of: (system: string) => string | undefined): string {
  const same = (id: string) => {
    const theirs = all.filter((s) => of(s) === id);
    return theirs.length > 0 && theirs.length === ticked.length && theirs.every((s) => ticked.includes(s));
  };
  return clients.find((c) => same(c.id))?.id || "";
}

/**
 * reportClient is the id of the client a report is about, or "" for every system. ticked is the
 * client whose systems are just the ticked ones, and chosen the one the screens show. When there
 * was nothing to tick of the chosen client's, the report is still about that client alone.
 */
export function reportClient(on: string[], all: string[], ticked: string, chosen: string, shown: Systems): string {
  if (ticked || chosen === EVERY || chosen === NONE) return ticked;
  const untouched = on.length === all.length && !all.some((s) => shown?.has(s));
  return all.length < 2 || untouched ? chosen : "";
}

/**
 * byPerson are the systems of a task in groups, one for each of the people it is for; a task for
 * one person is one group without a name.
 */
export function byPerson(systems: TaskSystemView[] | null): { n: number; name: string; systems: TaskSystemView[] }[] {
  const out: { n: number; name: string; systems: TaskSystemView[] }[] = [];
  for (const s of systems || []) {
    const n = s.for?.n || 0;
    if (out.at(-1)?.n !== n) out.push({ n, name: s.for?.name || "", systems: [] });
    out.at(-1)!.systems.push(s);
  }
  return out;
}

/** leftOut are the administrator rights a plan does not give, system by system. */
export const leftOut = (systems: TaskSystemView[] | null): { system: string; names: string }[] =>
  (systems || [])
    .filter((s) => !s.off && !s.left_out)
    .map((s) => ({ system: s.system, names: (s.steps || []).flatMap((k) => k.left || []).join(", ") }))
    .filter((s) => s.names);

/**
 * fillIn puts the suggested values in the fields the person has not written in: an empty one
 * never touched, or one that still holds the last suggestion. It returns what it suggested.
 */
export function fillIn(values: Record<string, unknown>, before: Record<string, string>, now: Record<string, string>): Record<string, string> {
  const out = { ...before };
  for (const [key, v] of Object.entries(now)) {
    if ((values[key] ?? "") !== (before[key] ?? "")) continue;
    values[key] = v;
    out[key] = v;
  }
  return out;
}

/** count says how many changes in how many systems, such as "5 changes in 3 systems". */
export function count(plan: Pick<TaskPlan, "changes" | "systems">): string {
  const systems = (plan.systems || []).filter((s) => !s.off && !s.left_out && (s.steps || []).some((k) => changing(k) && !still(k))).length;
  const n = tn(plan.changes, "{n} change", "{n} changes");
  return systems > 1 ? t("{changes} in {systems} systems", { changes: n, systems }) : n;
}

/**
 * foundAfter is what a run found, for below its steps. A run that changed something looked first, so
 * what it found is from before the change: only the steps show it, in the order they ran.
 */
export const foundAfter = (run: Pick<TaskRun, "systems" | "results">): TaskShown[] =>
  (run.systems || []).some((s) => !s.off && !s.left_out && (s.steps || []).some(changing)) ? [] : run.results || [];

/** permanent says some change of the plan can't be undone. Of a list it is only known what can be undone from here. */
export const permanent = (systems: TaskSystemView[] | null): boolean =>
  (systems || []).some((s) => !s.off && !s.left_out && !s.things && (s.steps || []).some((k) => changing(k) && !still(k) && k.undo === "no"));

/** A step of a person's own task, or the whole of any other task, with the systems it runs on. */
export interface Stage {
  key: string;
  title: string;
  /** It can be left out as a whole, by the id "@<key>". */
  optional: boolean;
  systems: TaskFormSystem[];
}

/** stages are the parts of a task to choose from. A task nobody made has one, without a key. */
export function stages(form: Pick<TaskForm, "steps_by_system">): Stage[] {
  const out: Stage[] = [];
  for (const s of form.steps_by_system) {
    const key = s.stage || "";
    if (out.at(-1)?.key !== key || !out.length) out.push({ key, title: s.stage_title || "", optional: !!s.stage_optional, systems: [] });
    out.at(-1)!.systems.push(s);
  }
  return out;
}

/** systemKey is what a request turns the system on or off by, in that step of an own task. */
export const systemKey = (s: TaskFormSystem): string => (s.stage ? `${s.system}@${s.stage}` : s.system);

/** needed says an input has to do with what the person's own task will run, with its steps on or off. */
export const needed = (i: TaskInput, on: Record<string, boolean>): boolean => !i.stages?.length || i.stages.some((k) => on["@" + k] !== false);

/**
 * choosing says a person can choose what a task does inside its steps: which systems, or which
 * optional steps. A whole step of an own task is chosen before, with what it asks for.
 */
export const choosing = (form: Pick<TaskForm, "steps_by_system">): boolean =>
  stages(form).some((g) => g.systems.length > 1 || g.systems.some((s) => s.steps.some((k) => k.optional)));

/** csv is a report's results as a spreadsheet file reads them, each table with its name above it. */
export function csv(results: TaskShown[]): string {
  const line = (cells: string[]) => cells.map((c) => `"${String(c ?? "").replaceAll('"', '""')}"`).join(",");
  const table = (r: TaskShown): string[] => {
    const lines = [line([r.label])];
    if (r.columns?.length) lines.push(line(r.columns), ...(r.rows || []).map(line));
    else if (r.value || !r.parts?.length) lines.push(line([r.value || ""]));
    return [lines.join("\n"), ...(r.parts || []).flatMap(table)];
  };
  return results.flatMap(table).join("\n\n");
}

/**
 * undoing says how much of the plan's changes can be undone: "all" when every change can, "some"
 * when only part can, "" when none is known to be undoable.
 */
export const undoing = (systems: TaskSystemView[] | null): "all" | "some" | "" => {
  const undos = [
    ...(systems || []).filter((s) => !s.things).flatMap((s) => (s.steps || []).filter((k) => changing(k) && !still(k))).map((st) => st.undo),
    ...lists(systems).flatMap((s) => (s.things!.undo ? [s.things!.undo as string] : [])),
  ];
  const yes = undos.filter((u) => u === "yes").length;
  return yes === undos.length && yes ? "all" : yes || undos.includes("part") ? "some" : "";
};

/** lists are the steps that go through a list, with several steps for each thing. */
export const lists = (systems: TaskSystemView[] | null): TaskSystemView[] => (systems || []).filter((s) => !s.off && !s.left_out && s.things);

/** reached is how many things of a run's lists are finished: done, or undone while it is being undone. */
export function reached(run: Pick<TaskRun, "state" | "systems">): { done: number; of: number } {
  const all = lists(run.systems).flatMap((s) => s.things!.counts);
  const left = run.state === "undoing" ? ["made", "changed", "undoing"] : ["will_make", "will_change", "running"];
  const sum = (list: typeof all) => list.reduce((n, c) => n + c.n, 0);
  return { done: sum(all.filter((c) => !left.includes(c.state))), of: sum(all) };
}

/** thingDot is the colour that goes with the state of a thing of a list. */
export function thingDot(state: string): "ok" | "warn" | "bad" | "none" {
  if (["made", "changed", "already", "read"].includes(state)) return "ok";
  if (["failed", "wrong", "check"].includes(state)) return "bad";
  return ["will_make", "will_change", "running", "undoing"].includes(state) ? "warn" : "none";
}

const STATES: Record<string, string> = {
  read: N_("Read"),
  pending: N_("Not yet"),
  waiting: N_("Waiting"),
  running: N_("Running"),
  done: N_("Done"),
  failed: N_("Failed"),
  skipped: N_("Skipped"),
  stopped: N_("Stopped"),
  undone: N_("Undone"),
  partly: N_("Partly undone"),
  cancelled: N_("Cancelled"),
  scheduled: N_("Planned"),
  asked: N_("Waits for an OK"),
  paused: N_("Paused"),
  undoing: N_("Being undone"),
};

/** stateWords says a step's or a run's state in words. */
export const stateWords = (state?: string): string => (state && STATES[state] ? t(STATES[state]) : "");

/** dot is the colour that goes with a state. */
export function dot(state?: string): "ok" | "warn" | "bad" | "none" {
  if (state === "done" || state === "read") return "ok";
  if (state === "failed" || state === "stopped") return "bad";
  if (state === "waiting" || state === "running" || state === "pending" || state === "scheduled" || state === "asked" || state === "partly" || state === "paused" || state === "undoing") return "warn";
  return "none";
}

/** runHref is the page of a run: a task run for every row of a spreadsheet has its own. */
export const runHref = (run: Pick<TaskRun, "id" | "list">): string => to(run.list ? "list" : "run", run.id);

/** listLine says how far a list came, or how many rows were undone; "" for any other run. */
export function listLine(run: Pick<TaskRun, "list" | "state">): string {
  if (!run.list) return "";
  if (run.state === "undone") return tn(run.list.undone, "{n} row", "{n} rows");
  return t("{done} of {n} done", { done: run.list.done + run.list.undone, n: run.list.total });
}

/** runState is the state to show for a run: one with a failed step shows as failed while it waits, and one with some changes undone and others not as partly undone. */
export const runState = (run: TaskRun): string => (["paused", "undoing"].includes(run.state) ? run.state : run.failed ? "failed" : run.state === "done" && run.systems?.some((s) => ["undone", "partly"].includes(systemState(s))) ? "partly" : run.state);

/** nextStep is when the first of a run's waiting steps runs, or "" when none waits. */
export function nextStep(run: Pick<TaskRun, "systems">): string {
  const items = (run.systems || []).flatMap((s) => s.steps || []).flatMap((s) => s.items || []);
  const due = items.flatMap((i) => (i.state === "waiting" && i.due ? [i.due] : []));
  return due.sort((a, b) => Date.parse(a) - Date.parse(b))[0] || "";
}

/** runWords says a run's state in words, and when its next step runs while one waits. */
export function runWords(run: TaskRun): string {
  const state = runState(run);
  const due = nextStep(run);
  const later = due && t("A step runs {when}", { when: local(due) });
  return [later && state === "waiting" ? "" : stateWords(state), later].filter(Boolean).join(" · ");
}

/** over says a run will run no more steps. */
export const over = (run: TaskRun): boolean => !["scheduled", "asked", "running", "waiting", "paused", "undoing"].includes(run.state);

const DAYS = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
const pad = (n: number) => String(n).padStart(2, "0");

/** chosen are the steps turned on or off otherwise than the task's form has them. */
export function chosen(form: Pick<TaskForm, "steps_by_system">, on: Record<string, boolean>): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  const add = (id: string, usual: boolean) => {
    if (on[id] !== undefined && on[id] !== usual) out[id] = on[id];
  };
  for (const s of form.steps_by_system) {
    if (s.stage_optional) add("@" + s.stage, !!s.stage_on);
    for (const st of s.steps) if (st.optional) add(st.id, st.on);
  }
  return out;
}

/**
 * systemOn says a routine's task runs on the system, in that step of an own task. An entry
 * "<system>@<step>" limits that step alone, and "@<step>" leaves all of its systems out.
 */
export function systemOn(systems: string[] | undefined, form: Pick<TaskForm, "steps_by_system">, sys: TaskFormSystem): boolean {
  const all = systems || [];
  const names = new Set(form.steps_by_system.map((s) => s.system));
  const ofStep = (s: string) => !names.has(s) && /@[a-z][a-z0-9_]*$/.test(s);
  const whole = all.filter((s) => !ofStep(s));
  const here = all.filter((s) => ofStep(s) && s.endsWith("@" + sys.stage));
  return (!whole.length || whole.includes(sys.system)) && (!here.length || here.includes(systemKey(sys)));
}

/** stepSystems are the entries that leave the systems turned off out of an own task's steps. */
export function stepSystems(form: Pick<TaskForm, "steps_by_system">, on: (s: TaskFormSystem) => boolean): string[] {
  return stages(form).flatMap((g) => {
    const here = g.systems.filter(on);
    if (here.length === g.systems.length) return [];
    return here.length ? here.map(systemKey) : ["@" + g.key];
  });
}

/** routineSystems are the systems a routine keeps from a run: none when it was all of them. */
export function routineSystems(form: Pick<TaskForm, "id" | "choose" | "steps_by_system">, on: Record<string, boolean>, client = ""): string[] {
  if (ownId(form.id)) return stepSystems(form, (s) => on[systemKey(s)] !== false);
  if (client) return ["client:" + client];
  const systems = form.steps_by_system.map((s) => s.system);
  const ticked = systems.filter((s) => on[s]);
  return form.choose || ticked.length < systems.length ? ticked : [];
}

/**
 * routineFrom is a new routine that runs the task again with the same inputs and steps: every
 * week, on this day at this hour, asking first. systems are the ones it runs on, all without them.
 */
export function routineFrom(form: Pick<TaskForm, "id" | "title" | "inputs">, inputs: Record<string, unknown>, now = new Date(), steps: Record<string, boolean> = {}, systems: string[] = []): Routine {
  const input: Record<string, string> = {};
  for (const i of form.inputs) {
    const v = inputs[i.key];
    if (v === undefined || v === "" || i.type === "password") continue;
    input[i.key] = literal(v);
  }
  return {
    name: form.title,
    when: { schedule: { every: "week", days: [DAYS[now.getDay()]], at: `${pad(now.getHours())}:00` } },
    do: [{ task: { id: form.id, input, ...(systems.length ? { systems } : {}), ...(Object.keys(steps).length ? { steps } : {}) } }],
    ask_first: true,
  };
}
