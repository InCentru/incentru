// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the Tasks screens show, worked out from the Client's answers.

import { literal } from "../lib/cel";
import { N_, t, tn } from "../lib/i18n";
import type { Routine, TaskForm, TaskPlan, TaskRun, TaskShown, TaskStepView, TaskSummary, TaskSystemView } from "../lib/types";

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
  tasks: { id: string; title: string; line: string }[];
}

/** line is what stands under a task's name: where it runs, and that it asks first. */
export function line(task: TaskSummary): string {
  const where = (task.systems || []).join(", ");
  return [where, task.changes ? t("Waits for your OK") : ""].filter(Boolean).join(" · ");
}

type Kind = Pick<TaskSummary, "id" | "family" | "joins">;

/** overPeriod says a task is a report over a period, which needs days of data. */
export const overPeriod = (k: Kind): boolean => k.family === "reports" || /^recipe:.*report$/.test(k.id) || /report$/.test(k.joins || "");

/** nowFirst puts the tasks that give an answer at once before the reports over a period. */
export const nowFirst = <T extends Kind>(tasks: T[]): T[] => [...tasks.filter((k) => !overPeriod(k)), ...tasks.filter(overPeriod)];

/** groups puts the tasks under their kind of work. With system, only the tasks that run there. */
export function groups(tasks: TaskSummary[], system?: string | null): TaskGroup[] {
  const shown = nowFirst(system ? tasks.filter((k) => (k.systems || []).includes(system)) : tasks);
  const known = new Set(FAMILIES.map(([f]) => f));
  const out: TaskGroup[] = [...FAMILIES, ["", N_("Other")] as [string, string]].map(([key, title]) => ({
    key: key || "other",
    title: t(title),
    tasks: shown
      .filter((k) => (key ? k.family === key : !known.has(k.family || "")))
      .map((k) => ({ id: k.id, title: k.title, line: line(k) })),
  }));
  return out.filter((g) => g.tasks.length);
}

export interface ChangeRow {
  system: string;
  what: string;
  now: string;
  after: string;
  /** A problem with this change, in words. */
  problem?: string;
}

const changing = (s: TaskStepView) => s.changes && s.on && !s.skipped;

/** changes are the rows of the table of what a task will change, system by system. */
export function changes(systems: TaskSystemView[] | null): ChangeRow[] {
  const rows: ChangeRow[] = [];
  for (const sys of systems || []) {
    if (sys.off || sys.left_out) continue;
    for (const step of (sys.steps || []).filter(changing)) {
      if (step.later) {
        const what = step.wait_days ? `${step.title} · ${tn(step.wait_days, "After {n} day", "After {n} days")}` : step.title;
        rows.push({ system: sys.system, what, now: "", after: step.names?.length ? step.names.join(", ") : t("Worked out when it runs") });
        continue;
      }
      for (const item of step.items || []) {
        const problem = [step.blocked, ...(item.problems || [])].filter(Boolean).join(" ") || undefined;
        const p = item.preview;
        const fields = p?.rows || [];
        if (!fields.length) {
          rows.push({ system: sys.system, what: p?.summary || step.title, now: "", after: "", problem });
          continue;
        }
        for (const r of fields) {
          const what = p?.target ? `${p.target} · ${r.field}` : r.field;
          rows.push({ system: sys.system, what, now: r.has_before ? r.before || "" : "", after: r.after || "", problem });
        }
      }
    }
  }
  return rows;
}

/** leftOut are the administrator rights a plan does not give, system by system. */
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
  const systems = (plan.systems || []).filter((s) => !s.off && !s.left_out && (s.steps || []).some(changing)).length;
  const n = tn(plan.changes, "{n} change", "{n} changes");
  return systems > 1 ? t("{changes} in {systems} systems", { changes: n, systems }) : n;
}

/** permanent says some change of the plan can't be undone. */
export const permanent = (systems: TaskSystemView[] | null): boolean =>
  (systems || []).some((s) => !s.off && !s.left_out && (s.steps || []).some((k) => changing(k) && k.undo === "no"));

/** choosing says a person can choose what a task does: which systems, or which optional steps. */
export const choosing = (form: Pick<TaskForm, "steps_by_system">): boolean =>
  form.steps_by_system.length > 1 || form.steps_by_system.some((s) => s.steps.some((k) => k.optional));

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

/** undoable says some change of the plan can be undone. */
export const undoable = (systems: TaskSystemView[] | null): boolean =>
  (systems || []).some((s) => (s.steps || []).some((st) => changing(st) && st.undo !== "no"));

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
  cancelled: N_("Cancelled"),
  scheduled: N_("Planned"),
};

/** stateWords says a step's or a run's state in words. */
export const stateWords = (state?: string): string => (state && STATES[state] ? t(STATES[state]) : "");

/** dot is the colour that goes with a state. */
export function dot(state?: string): "ok" | "warn" | "bad" | "none" {
  if (state === "done" || state === "read") return "ok";
  if (state === "failed" || state === "stopped") return "bad";
  if (state === "waiting" || state === "running" || state === "pending" || state === "scheduled") return "warn";
  return "none";
}

/** over says a run will run no more steps. */
export const over = (run: TaskRun): boolean => !["scheduled", "running", "waiting"].includes(run.state);

const DAYS = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
const pad = (n: number) => String(n).padStart(2, "0");

/**
 * routineFrom is a new routine that runs the task again with the same inputs: every week, on
 * this day at this hour, asking first.
 */
export function routineFrom(form: Pick<TaskForm, "id" | "title" | "inputs">, inputs: Record<string, unknown>, now = new Date()): Routine {
  const input: Record<string, string> = {};
  for (const i of form.inputs) {
    const v = inputs[i.key];
    if (v === undefined || v === "" || i.type === "password") continue;
    input[i.key] = literal(v);
  }
  return {
    name: form.title,
    when: { schedule: { every: "week", days: [DAYS[now.getDay()]], at: `${pad(now.getHours())}:00` } },
    do: [{ task: { id: form.id, input } }],
    ask_first: true,
  };
}
