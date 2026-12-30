// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { get, post } from "../lib/api";
import type { TaskPlan, TaskUndo } from "../lib/types";
import type { follow } from "./follow.svelte";

/** A plan is kept for 30 minutes: an older one has to be checked again before it runs. */
export const isOld = (plan: Pick<TaskPlan, "expires">): boolean => new Date(plan.expires).getTime() <= Date.now();

/**
 * planOf waits for a plan that is made in the background, because its list is long. It returns
 * undefined when the person left in the meantime.
 */
export async function planOf(first: TaskPlan, step: (c: TaskPlan["checking"]) => void, gone: () => boolean): Promise<TaskPlan | undefined> {
  let p = first;
  while (p.checking && !gone()) {
    step(p.checking);
    p = await get<TaskPlan>(`/api/checks/${encodeURIComponent(p.checking.key)}`);
  }
  return gone() ? undefined : p;
}

/** takeBack undoes a run that is followed: ask shows what an undo would do, and go does it. */
export function takeBack(progress: ReturnType<typeof follow>, fail: (message: string) => void) {
  let asked = $state.raw<{ steps: string[]; answer: TaskUndo }>();
  let done = $state.raw<TaskUndo>();
  let busy = $state(false);
  const path = () => `/api/runs/${encodeURIComponent(progress.run?.id || "")}/undo`;

  async function doing(f: () => Promise<void>) {
    busy = true;
    try {
      await f();
    } catch (e) {
      fail((e as Error).message);
    } finally {
      busy = false;
    }
  }
  return {
    get asked() { return asked; },
    /** What the undo left as it was. */
    get done() { return done; },
    get busy() { return busy; },
    ask: (steps: string[] = []) => doing(async () => {
      asked = { steps, answer: await post<TaskUndo>(path(), { steps, preview: true }) };
    }),
    go: () => doing(async () => {
      if (!asked) return;
      const { steps, answer } = asked;
      done = await progress.undo(answer, () => post<TaskUndo>(path(), { steps }));
      asked = undefined;
    }),
    keep: () => (asked = undefined),
    clear: () => (asked = done = undefined),
  };
}
