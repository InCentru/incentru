// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import type { TaskRun, TaskSystemView, UndoThings } from "../src/lib/types";
import RunSteps from "../src/parts/RunSteps.svelte";
import RunThings from "../src/parts/RunThings.svelte";
import TaskLook from "../src/parts/TaskLook.svelte";
import { count, over, permanent, reached, runState, undoing } from "../src/places/tasks";

const step = { id: "each/run", title: "For each one", on: true, optional: false, changes: true, can_undo: false, state: "", undo: "" };
const list = (counts: Record<string, number>, undo: "yes" | "part" | "no" = "yes") =>
  ({
    system: "", stage: "each", stage_title: "For each one in a list", steps: [step],
    things: { id: "ab12", of: Object.values(counts).reduce((a, b) => a + b, 0), undo, systems: ["Directory"], counts: Object.entries(counts).map(([state, n]) => ({ state, words: "state " + state, n })) },
  }) as unknown as TaskSystemView;
const run = (state: string, counts: Record<string, number>, more: Partial<TaskRun> = {}) =>
  ({ id: "r1", task: "own:x", title: "X", state, summary: "", by: "you", by_kind: "you", can_undo: false, systems: [list(counts)], ...more }) as TaskRun;

const asked: { path: string; body?: unknown }[] = [];
function answers(give: (path: string) => unknown) {
  asked.length = 0;
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push({ path: String(path), body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return new Response(JSON.stringify(give(String(path))), { headers: { "Content-Type": "application/json" } });
  });
}
const settle = async () => {
  await new Promise((r) => setTimeout(r, 0));
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
};
const button = (words: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === words);
afterEach(() => vi.unstubAllGlobals());

test("a list shows its counts, its things with those to look at first, and undoes one or an outcome", async () => {
  answers((path) => {
    const q = new URL(path, "http://x").searchParams;
    if (path.includes("/ab12/")) return { systems: [{ system: "Directory", steps: [{ ...step, title: "Add a person", state: "done", items: [{ id: "i", state: "done" }] }] }] };
    const things = [{ n: 7, name: "Ana Pop", state: "failed", words: "Failed", problem: "It is locked." }, { n: 1, name: "Dan Ion", state: "made", words: "Made", can_undo: true }];
    return { things: q.get("outcome") ? things.filter((x) => x.state === q.get("outcome")) : things, found: 450, page: Number(q.get("page")), size: 200 };
  });
  const undone: UndoThings[] = [];
  const view = mount(RunSteps, { target: document.body, props: { systems: [list({ made: 449, failed: 1 })], onundothings: (w: UndoThings) => undone.push(w) } });
  try {
    await settle();
    expect(asked[0].path).toContain("/api/run-things/ab12?");
    expect([...document.querySelectorAll(".rows .name span:first-child")].map((x) => x.textContent)).toEqual(["Ana Pop", "Dan Ion"]);
    expect(document.body.textContent).toContain("It is locked.");
    expect(document.body.textContent).toContain("1 to 200 of 450");
    button("Undo")!.click();
    button("Next")!.click();
    await settle();
    expect(asked.at(-1)!.path).toContain("page=1");
    button("state made · 449")!.click();
    await settle();
    expect(asked.at(-1)!.path).toContain("outcome=made");
    expect(asked.at(-1)!.path).toContain("page=0");
    button("Undo these 449")!.click();
    expect(undone).toEqual([{ of: "each", things: [1] }, { of: "each", outcome: "made" }]);
    document.querySelector<HTMLButtonElement>(".rows .name")!.click();
    await settle();
    expect(asked.at(-1)!.path).toBe("/api/run-things/ab12/1");
    expect(document.querySelector(".inside")?.textContent).toContain("Add a person");
  } finally {
    await unmount(view);
  }
});

test("a run through a list can stop, go on and be undone", async () => {
  let now = run("running", { made: 30, will_make: 70 }, { can_stop: true });
  expect(reached(now)).toEqual({ done: 30, of: 100 });
  answers((path) => (path.endsWith("/undo") ? { steps: [], run: now } : now));
  const got: string[] = [];
  const show = (r: TaskRun) => mount(RunThings, { target: document.body, props: { run: r, onrun: (x: TaskRun) => got.push(x.state) } });
  let view = show(now);
  flushSync();
  expect(document.querySelector("progress")?.value).toBe(30);
  now = run("paused", { made: 31, will_make: 69 }, { can_undo: true, why: "The first 5 did not work, so incentru did not go on." });
  button("Stop")!.click();
  await settle();
  expect(asked.at(-1)!.path).toBe("/api/runs/r1/stop");
  await unmount(view);
  view = show(now);
  flushSync();
  expect(document.body.textContent).toContain("The first 5 did not work");
  button("Go on")!.click();
  await settle();
  expect(asked.at(-1)!.path).toBe("/api/runs/r1/go-on");
  button("Undo all")!.click();
  flushSync();
  expect(document.body.textContent).toContain("Undo what changed for 31 things?");
  button("Undo them")!.click();
  await settle();
  expect(asked.at(-1)).toEqual({ path: "/api/runs/r1/undo", body: { of: "all" } });
  expect(got).toEqual(["paused", "paused", "paused"]);
  await unmount(view);
});

test("a paused run is not over, and a list says whether it can be undone", () => {
  expect(over(run("paused", { made: 1 }))).toBe(false);
  expect(over(run("undoing", { made: 1 }))).toBe(false);
  expect(runState(run("paused", { failed: 5 }, { failed: true }))).toBe("paused");
  expect(reached(run("undoing", { made: 3, undone: 7 }))).toEqual({ done: 7, of: 10 });
  expect([undoing([list({ will_make: 2 })]), undoing([list({ will_make: 2 }, "part")]), undoing([list({ will_make: 2 }, "no")])]).toEqual(["all", "some", ""]);
  expect(permanent([list({ will_change: 1 }, "no")])).toBe(false);
  expect(count({ changes: 2, systems: [list({ will_make: 2 })] })).toBe("2 changes");
});

test("a file's steps for each thing are shown under the step, with what the first one gives", async () => {
  const inner = { title: "Make a group", known: true, systems: ["Directory"], changes: true, if: ["Only when “Dn” is empty"], details: [{ label: "Name", kind: "formula" as const, says: "lower(item.name)" }] };
  const look = {
    task: { version: 2, name: "Groups", steps: [] }, systems: [], questions: [],
    steps: [{ title: "Rows", known: true, systems: ["Files"], changes: false, details: [] }, { title: "For each one in a list", known: true, systems: [], changes: true, details: [], steps: [inner] }],
  };
  const sample = { steps: [{ values: [] }, { values: [], steps: [{ values: [{ label: "Name", value: "sales" }] }] }] };
  const view = mount(TaskLook, { target: document.body, props: { look, sample } });
  try {
    const text = document.querySelector("ol ol")?.textContent;
    expect(text).toContain("2.1. Make a group");
    expect(text).toContain("Only when “Dn” is empty");
    expect(text).toContain("lower(item.name)");
    expect(text).toContain("sales");
  } finally {
    await unmount(view);
  }
});
