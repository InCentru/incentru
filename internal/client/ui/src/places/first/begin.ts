// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The first look at the task chosen in the first start, shown in the pane beside Tasks. It never
// changes anything: a routine asks before each change, and a task is only previewed.

import { get, post } from "../../lib/api";
import { t, tn } from "../../lib/i18n";
import { app, openSide, toast, type Check, type Side } from "../../lib/store.svelte";
import type { RoutineRun, RoutineSummary, TaskPlan, TaskShown } from "../../lib/types";
import type { Job } from "../firstrun";

const LINES = 5;

const shows = (side: Side) => app.side?.kind === side.kind && app.side.id === side.id;

async function routine(id: string): Promise<Check> {
  const run = await post<RoutineRun>(`/api/routines/${encodeURIComponent(id)}/run`);
  const bad = run.state === "failed" || run.state === "blocked";
  const lines = [...(run.found || []).map((f) => f.says), ...(run.did || [])];
  if (!lines.length) lines.push(run.headline || run.state_words);
  lines.push(...(run.quiet || []));
  const says = lines.slice(0, LINES);
  const more = lines.length - says.length;
  if (more) says.push(tn(more, "And {n} more.", "And {n} more."));
  return { busy: false, bad, says };
}

function short(result: TaskShown): TaskShown {
  const extra = Math.max(0, (result.rows?.length || 0) - LINES);
  return { ...result, rows: result.rows?.slice(0, LINES), more: (result.more || 0) + extra, parts: result.parts?.map(short) };
}

async function task(side: Side): Promise<Check> {
  let plan = await post<TaskPlan>(`/api/tasks/${encodeURIComponent(side.id)}/preview`, { inputs: {}, steps: {}, systems: {} });
  // A long list is checked in the background: this asks until it is done or the pane shows something else.
  while (plan.checking && shows(side)) {
    await new Promise((ok) => setTimeout(ok, 1000));
    plan = await get<TaskPlan>(`/api/checks/${encodeURIComponent(plan.checking!.key)}`);
  }
  if (plan.report) {
    const results = plan.results?.map(short);
    const says = [...(plan.blocked || []), ...(plan.cut || []), ...(plan.not_known || [])];
    if (!results?.length && !says.length) says.push(t("Nothing found."));
    return { busy: false, bad: !!plan.blocked?.length, says, results };
  }
  return { busy: false, says: [plan.summary, ...(plan.blocked || [])].filter(Boolean).slice(0, LINES) };
}

/** look checks what the pane shows, and says there what it found. */
export async function look(side: Side): Promise<void> {
  const say = (check: Check) => {
    if (shows(side)) app.side!.check = check;
  };
  say({ busy: true, says: [] });
  try {
    say(side.kind === "routine" ? await routine(side.id) : await task(side));
  } catch (e) {
    say({ busy: false, bad: true, says: [(e as Error).message] });
  }
}

/** begin sets the first task up and looks once. */
export async function begin(job: Job): Promise<void> {
  try {
    let side: Side = { kind: "task", id: job.id, title: job.title, line: job.line };
    if (job.kind === "routine") {
      side = { kind: "routine", id: job.has || "", title: job.title, line: job.line };
      if (!job.has) {
        side.id = (await post<RoutineSummary>("/api/routines", { ready: job.id, inputs: {}, ask_first: true })).id;
      }
    }
    openSide(side);
    await look(side);
  } catch (e) {
    toast(t("{title} could not be started: {problem}", { title: job.title, problem: (e as Error).message }), true);
  }
}
