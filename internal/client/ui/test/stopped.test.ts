// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { app } from "../src/lib/store.svelte";
import type { TaskForm, TaskPlan } from "../src/lib/types";
import Dialog from "../src/parts/Dialog.svelte";
import TaskFlow from "../src/places/TaskFlow.svelte";

const step = { id: "each/run", title: "For each one", on: true, optional: false, changes: true, can_undo: false, state: "", undo: "" };
const STOPPED = "It would remove 12, more than 5";
const later = () => new Date(Date.now() + 60_000).toISOString();
/** plan is a check of a list of twelve, with so many left out. */
const plan = (out: number, more: Partial<TaskPlan> = {}): TaskPlan => ({
  id: "p1", task: "own:x", title: "Tidy", changes: 12 - out, report: false, expires: later(), brake: 12 - out > 5 ? STOPPED : undefined,
  systems: [{ system: "", stage: "each", stage_title: "For each one in a list", steps: [step],
    things: { id: "l1", of: 12, undo: "yes", systems: ["Directory"], left_out: out || undefined, counts: [{ state: "will_change", words: "Will change", n: 12 - out }] } }],
  ...more,
}) as unknown as TaskPlan;
const form = (more: Partial<TaskForm> = {}): TaskForm =>
  ({ id: "own:x", title: "Tidy", systems: ["Directory"], changes: true, report: false, steps: 1, inputs: [], can_schedule: true, through: true, steps_by_system: [{ system: "Directory", steps: [step] }], ...more }) as TaskForm;

const asked: { path: string; body?: Record<string, unknown> }[] = [];
let wait: Promise<void> | undefined;
let views: object[] = [];
const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 0));
  flushSync();
};
const button = (words: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === words);
const to = (path: string) => asked.filter((x) => x.path === path);
Element.prototype.scrollIntoView ??= () => {}; // jsdom has none
HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) { this.open = true; };

/** open mounts the task's page with what the app answers; next is the check it gives now. */
async function open(f: TaskForm, next: () => TaskPlan | { error: string }) {
  asked.length = 0;
  const names = ["Ana Pop", "Dan Ion"];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const at = decodeURIComponent(String(path)).split("?")[0];
    asked.push({ path: at, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const json = (x: unknown, status = 200) => new Response(JSON.stringify(x), { status, headers: { "Content-Type": "application/json" } });
    if (at === "/api/tasks/own:x") return json(f);
    if (at.endsWith("/preview")) { const p = next(); return json(p, "error" in p ? 409 : 200); }
    if (at === "/api/tasks/leave-out") {
      await wait;
      const b = asked.at(-1)!.body as { out: boolean; things: number[] };
      return json(plan(b.out ? b.things.length || 12 : 0));
    }
    if (at.endsWith("/brake")) return json({ takes_away: ["removed"], rules: [], suggested: [], runs: [] });
    if (at === "/api/tasks/run") return json({ id: "r1", task: "own:x", title: "Tidy", state: "done", summary: "", by: "you", by_kind: "you", can_undo: false, systems: [] });
    if (at === "/api/run-things/l1") return json({ things: names.map((name, i) => ({ n: i + 1, name, state: "will_change", words: "Will change" })), found: 12, page: 0, size: 200 });
    if (at === "/api/tables/read") return json({ draft: "d1", columns: ["User"], first: [["ana"]], count: 1, match: { User: "login" } });
    return json([]);
  });
  app.route = { ...app.route, screen: "task", arg: "own:x" } as typeof app.route;
  views = [mount(TaskFlow, { target: document.body }), mount(Dialog, { target: document.body })];
  await settle();
}
async function check() {
  button("Next: check the changes")!.click();
  await settle();
}
/** yes answers the question whether to do it anyway. */
async function yes() {
  button("Do it anyway")!.click();
  await settle();
  const all = [...document.querySelectorAll("button")].filter((b) => b.textContent?.trim() === "Do it anyway");
  expect(all.length).toBeGreaterThan(1);
  return all.at(-1)!;
}
afterEach(async () => {
  for (const v of views) await unmount(v);
  views = [];
  wait = undefined;
  vi.unstubAllGlobals();
});

test("a check over its rules runs only after a yes to it", async () => {
  await open(form(), () => plan(0));
  await check();
  expect(document.querySelector("h2")!.textContent).toContain(STOPPED);
  expect(button("Make the 12 changes")).toBeUndefined();
  const sure = await yes();
  expect(to("/api/tasks/run")).toHaveLength(0);
  sure.click();
  await settle();
  expect(to("/api/tasks/run")[0].body).toMatchObject({ plan: "p1", over_brake: true });
});

test("a yes to a check that is too old is not taken for the new one", async () => {
  let n = 0;
  await open(form(), () => plan(0, n++ ? { id: "p2" } : { expires: new Date(Date.now() - 1000).toISOString() }));
  await check();
  (await yes()).click();
  await settle();
  expect(to("/api/tasks/run")).toHaveLength(0);
  expect(document.body.textContent).toContain("so incentru checked again");
  (await yes()).click();
  await settle();
  expect(to("/api/tasks/run").map((x) => x.body)).toMatchObject([{ plan: "p2", over_brake: true }]);
});

test("things are left out one request at a time, and the rest runs without a yes", async () => {
  await open(form(), () => plan(0));
  await check();
  let go = () => {};
  wait = new Promise((r) => (go = r));
  const boxes = () => [...document.querySelectorAll<HTMLInputElement>(".rows input[type=checkbox]")];
  boxes()[0].click();
  await settle();
  expect(boxes().every((b) => b.disabled)).toBe(true);
  expect(button("Do it anyway")!.disabled).toBe(true);
  go();
  await settle();
  expect(to("/api/tasks/leave-out").map((x) => x.body)).toEqual([{ plan: "p1", list: "l1", things: [1], out: true }]);
  expect(document.body.textContent).toContain("You left 1 out");
  button("Leave all out")!.click();
  await settle();
  expect(document.querySelector("h2")!.textContent).not.toContain(STOPPED);
  expect(button("Do it anyway")).toBeUndefined();
  button("Take all")!.click();
  await settle();
  expect(document.querySelector("h2")!.textContent).toContain(STOPPED);
  expect(to("/api/tasks/leave-out").slice(1).map((x) => x.body)).toMatchObject([{ things: [], out: true }, { things: [], out: false }]);
});

test("a list that is read again says that it has what was left out", async () => {
  await open(form(), () => plan(0));
  await check();
  expect(document.body.textContent).not.toContain("What you left out is in the list again.");
  document.querySelector<HTMLInputElement>(".rows input[type=checkbox]")!.click();
  await settle();
  expect(document.body.textContent).toContain("You left 1 out");
  button("Read the list again")!.click();
  await settle();
  expect(document.body.textContent).toContain("What you left out is in the list again.");
});

test("a task takes its rows and one thing, then all of them", async () => {
  await open(form({ tables: [{ key: "people", label: "People", given: true, columns: [{ key: "login", label: "Login", required: true }] }] } as Partial<TaskForm>), () => plan(10));
  expect(button("Next: check the changes")!.disabled).toBe(true);
  button("Paste rows")!.click();
  flushSync();
  const text = document.querySelector("textarea")!;
  text.value = "User\nana";
  text.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
  button("Use these rows")!.click();
  await settle();
  expect(to("/api/tables/read")[0].body).toEqual({ task: "own:x", table: "people", text: "User\nana", sheet: "" });
  document.querySelectorAll<HTMLInputElement>("input[name=which]")[1].click();
  flushSync();
  await check();
  const previews = () => asked.filter((x) => x.path.endsWith("/preview")).map((x) => x.body);
  expect(previews()[0]).toMatchObject({ tables: { people: { draft: "d1", match: { User: "login" } } }, pick: { first: 1 } });
  button("Make the 2 changes")!.click();
  await settle();
  expect(to("/api/tasks/run")[0].body!.over_brake).toBeUndefined();
  expect(document.body.textContent).toContain("You give its rows each time");
  button("Now check all of them")!.click();
  await settle();
  expect(previews()[1]!.pick).toBeUndefined();
});

test("rows that are no longer in memory are asked for again", async () => {
  await open(form({ tables: [{ key: "people", label: "People", given: true, columns: [{ key: "login", label: "Login", required: true }] }] } as Partial<TaskForm>), () => ({ error: "The file is no longer in memory. Choose it again." }));
  button("Paste rows")!.click();
  flushSync();
  const text = document.querySelector("textarea")!;
  text.value = "ana";
  text.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
  button("Use these rows")!.click();
  await settle();
  await check();
  expect(document.body.textContent).toContain("no longer in memory");
  expect(button("Next: check the changes")!.disabled).toBe(true);
  expect(button("Paste rows")).toBeDefined();
});
