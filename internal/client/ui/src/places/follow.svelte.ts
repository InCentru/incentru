// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { onDestroy } from "svelte";
import { get } from "../lib/api";
import { t } from "../lib/i18n";
import type { TaskItemView, TaskRun, TaskSystemView, TaskUndo } from "../lib/types";
import { lists, over, runWords } from "./tasks";

const working = (r: TaskRun) => r.state === "running" || r.state === "undoing";
const finished = (i: TaskItemView) => ["done", "read", "undone"].includes(i.state || "");
export const itemsOf = (systems: TaskSystemView[]) =>
  systems.flatMap(s => (s.steps || []).flatMap(step => step.items || []));

// Give even a step without items a row. Work on copies so intermediate states
// never change the answer used for the summary or the next undo.
function stack(run: TaskRun, undo?: TaskUndo, preview = false): TaskSystemView[] {
  const order = new Map(undo?.steps?.map((s, i) => [s.id, { ...s, i }]));
  const rank = (item: TaskItemView) => order.get(item.id)?.i ?? Infinity;
  const systems = (run.systems || []).filter(s => !s.off && !s.left_out).map(sys => ({
    ...sys,
    steps: (sys.steps || []).filter(s => s.on && !s.skipped).map(step => {
      const items = (step.items?.length ? step.items : [{ id: step.id, can_undo: false }]).map(item => {
        const result = order.get(item.id);
        let state = item.state || step.state || "pending";
        if (result && preview) state = result.i ? "pending" : "undoing";
        else if (result && !result.ok) return { ...item, state: "failed", message: result.message };
        return { ...item, state };
      });
      if (undo) items.sort((a, b) => rank(a) - rank(b));
      return { ...step, items };
    }),
  })).filter(s => s.steps.length);
  if (undo) {
    for (const s of systems) s.steps.sort((a, b) => rank(a.items[0]) - rank(b.items[0]));
    systems.sort((a, b) => rank(a.steps[0].items[0]) - rank(b.steps[0].items[0]));
  }
  return systems;
}

// A newly reported failure takes priority over replaying earlier successes.
function sequence(previous: TaskSystemView[], next: TaskSystemView[]) {
  const before = new Map(itemsOf(previous).map(i => [i.id, i.state]));
  const changed = itemsOf(next).filter(i => before.get(i.id) !== i.state);
  if (changed.some(i => i.state === "failed" || i.state === "stopped")) return [];
  return changed.filter(finished);
}

// Only the current row lifts. Hold back the next running row and any output
// from completed rows until their turn.
function frame(systems: TaskSystemView[], order: Map<TaskItemView, number>, current: number, undo: boolean) {
  function row(item: TaskItemView) {
    const index = order.get(item);
    if (index === current) return { ...item, state: undo ? "undoing" : "running", shown: undefined, message: undefined };
    if ((index !== undefined && index > current) || item.state === "running") return { ...item, state: "pending", shown: undefined, message: undefined };
    return item;
  }
  return systems.map(sys => ({
    ...sys,
    steps: sys.steps!.map(step => ({ ...step, items: step.items!.map(row) })),
  }));
}

export function follow(report?: (error: string) => void) {
  let run = $state.raw<TaskRun>();
  let live = $state.raw<TaskSystemView[]>();
  let speech = $state("");
  let announced = 0;
  let path = "";
  let timer: ReturnType<typeof setTimeout>;
  let reading = false;
  let revision = 0;
  let undoing = false;
  let gone = false;
  let started = 0;
  let wake: (() => void) | undefined;

  function schedule() {
    clearTimeout(timer);
    if (gone || undoing || document.hidden || !run || over(run) || run.state === "scheduled") return;
    const age = Date.now() - started;
    let delay = 1500;
    if (!working(run)) delay = 5000;
    else if (live && age < 10000) delay = age < 4000 ? 200 : 600;
    timer = setTimeout(read, delay);
  }

  function show(next: TaskRun, systems?: TaskSystemView[]) {
    if (gone) return;
    if (working(next) && (!run || !working(run))) {
      started = Date.now();
      announced = 0;
    }
    run = next;
    live = systems;
    if (!live) speech = "";
    else {
      // The page's title counts changes, so what was only looked up doesn't count here either.
      const changes = live.map(s => ({ ...s, steps: s.steps!.filter(step => step.changes) }));
      const items = itemsOf(changes).length ? itemsOf(changes) : itemsOf(live);
      const done = items.filter(finished).length;
      if (!working(next)) speech = runWords(next);
      else if (next.state === "undoing") speech = t("Undoing it…");
      else if (done && Date.now() - announced >= 1500) {
        speech = t("{done} of {n} done", { done, n: items.length });
        announced = Date.now();
      }
    }
  }

  async function update(next: TaskRun, undo?: TaskUndo) {
    const began = run?.state === "asked" && next.started;
    if (lists(next.systems).length || (!live && !working(next) && !began && !undo)) {
      show(next);
      return;
    }
    const systems = stack(next, undo);
    const reduced = document.hidden || !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    const changes = live && !reduced ? sequence(live, systems) : [];
    const order = new Map(changes.map((item, index) => [item, index]));
    // Use one deadline for the whole answer, even when timers run late.
    const start = Date.now();
    const interval = Math.min(90, 480 / Math.max(1, changes.length));
    for (let i = 0; i < changes.length && !gone && !document.hidden;) {
      live = frame(systems, order, i, !!undo);
      await new Promise<void>(resolve => {
        const timeout = setTimeout(resolve, start + (i + 1) * interval - Date.now());
        wake = () => { clearTimeout(timeout); resolve(); };
      });
      wake = undefined;
      i = Math.max(i + 1, Math.floor((Date.now() - start) / interval));
    }
    show(next, systems);
    if (undo?.steps?.some(s => !s.ok)) speech = t("Couldn't undo it");
  }

  async function read() {
    if (reading || undoing || gone || document.hidden || !path) return;
    reading = true;
    const request = revision;
    try {
      const next = await get<TaskRun>(path);
      if (!gone && revision === request) {
        report?.("");
        await update(next);
      }
    } catch (e) {
      if (!gone && revision === request) report?.((e as Error).message);
    } finally {
      reading = false;
      schedule();
    }
  }

  function visibility() {
    clearTimeout(timer);
    if (document.hidden) wake?.();
    else if (!run || (!over(run) && run.state !== "scheduled")) void read();
  }
  document.addEventListener("visibilitychange", visibility);
  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
    wake?.();
    document.removeEventListener("visibilitychange", visibility);
  });

  return {
    get run() { return run; },
    get live() { return live; },
    get working() { return !!live && !!run && working(run); },
    get speech() { return speech; },
    open(url: string) { path = url; return read(); },
    start(next: TaskRun) {
      revision++;
      path = `/api/runs/${encodeURIComponent(next.id)}`;
      // A fast task can finish before the start request returns. A page
      // opened from history goes through open() and never replays this work.
      const list = lists(next.systems).length > 0;
      if (!list && over(next)) {
        const { id, task, title, by, by_kind } = next;
        show({ id, task, title, by, by_kind, state: "running", summary: "", systems: null, can_undo: false }, []);
        reading = true;
        void update(next).finally(() => { reading = false; schedule(); });
        return;
      }
      show(next, working(next) && !list ? stack(next) : undefined);
      schedule();
    },
    async undo(plan: TaskUndo, send: () => Promise<TaskUndo>) {
      // Ordinary undo is a single request. Its preview lists the items in
      // execution order. Only the answer tells us which changes were undone.
      revision++;
      undoing = true;
      const original = run!;
      const previous = live;
      clearTimeout(timer);
      show({ ...original, state: "undoing", finished: undefined, can_undo: false }, stack(original, plan, true));
      try {
        const answer = await send();
        if (!gone) await update(answer.run, answer);
        return answer;
      } catch (e) {
        show(original, previous);
        throw e;
      } finally {
        undoing = false;
        schedule();
      }
    },
  };
}
