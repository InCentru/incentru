// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { amount, bounded, brakeProblem, isShare, isWrong, rule, uncovered } from "../src/lib/brake";
import { resultProblem, toModel, toRoutine } from "../src/lib/routine";
import type { Do, Routine, TaskBrake } from "../src/lib/types";
import Brake from "../src/parts/Brake.svelte";
import DoTask from "../src/parts/DoTask.svelte";
import ResultStep from "../src/parts/ResultStep.svelte";

let shown: object | undefined;
afterEach(async () => {
  if (shown) await unmount(shown);
  shown = undefined;
  vi.unstubAllGlobals();
});
const button = (words: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === words);
type Task = NonNullable<Do["task"]>;

test("a rule holds a number or a share, and none is not the same as 0", () => {
  expect(rule(0, false, "removed")).toEqual({ more_than: 0, of: "removed" });
  expect(rule(10, true)).toEqual({ more_than_percent: 10 });
  expect([amount({ more_than: 0 }), amount(rule(undefined, false))]).toEqual([0, undefined]);
  expect([isShare({ more_than: 1 }), isShare(rule(undefined, true))]).toEqual([false, true]);
  const wrong = (r: object, through = true) => isWrong(r, through);
  expect([wrong({ more_than: 0 }), wrong({ more_than: 1.5 }), wrong({ more_than: -1 }), wrong({ more_than_percent: 0 }), wrong({ more_than_percent: 101 }), wrong({ more_than_percent: 5 }), wrong({ more_than_percent: 5 }, false)])
    .toEqual([false, true, true, true, true, false, true]);
});

test("what a task takes away needs a rule that counts it", () => {
  expect(uncovered(["turned_off", "removed"], undefined, [{ more_than: 5, of: "removed" }], true)).toEqual(["turned_off"]);
  expect(uncovered(["turned_off"], [{ more_than: 5, of: "made" }], [{ more_than: 5 }], true)).toEqual(["turned_off"]);
  expect(uncovered(["turned_off"], [], [{ more_than: 5 }], true)).toEqual([]);
  expect(uncovered(["removed"], [{ more_than_percent: 5 }], [], false)).toEqual(["removed"]);
  const brake = { takes_away: ["removed" as const], rules: [] };
  expect(brakeProblem(brake, undefined, true, false)).toBe("");
  expect(brakeProblem(brake, undefined, true, true)).toContain("remove");
  expect(brakeProblem(brake, [{ more_than: 0 }], true, true)).toBe("");
});

test("a task new in a routine starts with the suggested numbers once, and one that was there keeps its own", () => {
  const brake = { takes_away: ["removed"], rules: [], suggested: [{ more_than: 4, of: "removed" }], runs: [] } as unknown as TaskBrake;
  const show = (fresh: boolean) => {
    const box = $state({ task: { id: "own:x", input: {} } as Task });
    shown = mount(Brake, { target: document.body, props: { get task() { return box.task; }, set task(v) { box.task = v; }, brake, through: true, scheduled: true, fresh, n: 0 } });
    flushSync();
    return box;
  };
  const old = show(false);
  expect(old.task.stop_if).toBeUndefined();
  unmount(shown!);
  const box = show(true);
  expect(box.task.stop_if).toEqual([{ more_than: 4, of: "removed" }]);
  button("Remove")!.click();
  flushSync();
  expect(box.task.stop_if).toBeUndefined();
  button("Use the suggested numbers")!.click();
  flushSync();
  expect(box.task.stop_if).toEqual([{ more_than: 4, of: "removed" }]);
});

test("another task does not keep the numbers of the one before", async () => {
  const form = (id: string) => ({ id, title: id, inputs: [], steps_by_system: [] });
  vi.stubGlobal("fetch", async (url: string) => new Response(JSON.stringify(form(decodeURIComponent(url.split("/").pop()!)))));
  const box = $state({ task: { id: "own:a", input: {}, stop_if: [{ more_than: 3 }] } as Task });
  const tasks = ["own:a", "own:b"].map((id) => ({ id, title: id, systems: [], changes: true, can_schedule: true })) as never[];
  shown = mount(DoTask, { target: document.body, props: { tasks, n: 0, hasItem: false, get task() { return box.task; }, set task(v) { box.task = v; } } });
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  const pick = [...document.querySelectorAll("select")].find((s) => [...s.options].some((o) => o.value === "own:b"))!;
  pick.value = "own:b";
  pick.dispatchEvent(new Event("change", { bubbles: true }));
  flushSync();
  expect(box.task.id).toBe("own:b");
  expect(box.task.stop_if).toBeUndefined();
});

test("a routine's rules and what it does with the result come back as they were", () => {
  const r: Routine = { name: "Weekly teams", when: { schedule: { every: "week", days: ["mon"], at: "07:00" } }, ask_first: false, do: [
    { task: { id: "own:x", input: {}, stop_if: [{ more_than: 0, of: "removed" }, { more_than_percent: 5 }] } },
    { result: { save: "teams", email: true, to: ["it@example.org"], format: "xlsx", show_values: true } } as Do,
  ] };
  expect(toRoutine(toModel(r))).toEqual(r);
  expect(resultProblem(r.do)).toBe("");
  expect(resultProblem([r.do[1], r.do[0]])).toContain("Put the task before");
  expect(resultProblem([r.do[0], { result: {} } as Do])).toContain("name to save it by");
  expect(resultProblem([r.do[0], { result: { save: "My teams" } } as Do])).toContain("lower-case");
});

test("a result is saved by a name, and says when the task gives none", () => {
  const box = $state({ result: { save: "teams" } as NonNullable<Do["result"]> });
  shown = mount(ResultStep, { target: document.body, props: { get result() { return box.result; }, set result(v) { box.result = v; }, n: 1, none: false } });
  flushSync();
  expect([...document.querySelectorAll("input")].some((i) => i.value === "teams")).toBe(true);
});

test("a routine goes by a model's answers only when the person says so, with a number it stops at", () => {
  const brake = { takes_away: [], rules: [], suggested: [], runs: [], asks_model: true } as TaskBrake;
  const box = $state({ task: { id: "own:x" } as Task, asks: true });
  shown = mount(Brake, { target: document.body, props: { get task() { return box.task; }, set task(v) { box.task = v; }, brake, through: true, scheduled: true, fresh: false, get asks() { return box.asks; }, n: 0 } });
  flushSync();
  const tick = () => document.querySelector<HTMLInputElement>(".trust input");
  expect(tick()).toBeNull(); // it asks first anyway
  box.asks = false;
  flushSync();
  expect(tick()!.checked).toBe(false);
  tick()!.click();
  flushSync();
  expect(box.task).toMatchObject({ trust_answers: true, stop_if: [{ more_than: 20 }] });
  tick()!.click();
  flushSync();
  expect(box.task.trust_answers).toBeUndefined();
  expect([bounded([{ more_than: 5, of: "made" }], []), bounded([{ more_than_percent: 5 }], []), bounded(undefined, [{ more_than: 5 }])]).toEqual([false, false, true]);
});
