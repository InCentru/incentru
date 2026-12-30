// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { app } from "../src/lib/store.svelte";
import type { TaskRun, TaskSystemView, UndoThings } from "../src/lib/types";
import RunSteps from "../src/parts/RunSteps.svelte";
import RunThings from "../src/parts/RunThings.svelte";
import TaskLook from "../src/parts/TaskLook.svelte";
import TaskFlow from "../src/places/TaskFlow.svelte";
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
Element.prototype.scrollIntoView ??= () => {}; // jsdom has none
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
  const nothing = { ...list({}), things: undefined, left_out: "Nothing came from Compare two lists.", steps: [{ changes: true, on: true }] } as unknown as ReturnType<typeof list>;
  expect(undoing([list({ will_change: 1 }), nothing])).toBe("all");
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

test("a job an AI tool wrote for several systems is checked on the systems it names", async () => {
  const at = (system: string) => ({ system, stage: system, stage_title: "Read", steps: [{ id: system + "/run", title: "Read", on: true, optional: false, changes: true }] });
  const form = { id: "written:ab", title: "Groups", changes: true, written: true, inputs: [], steps_by_system: [at("lists"), at("directory")] };
  answers((path) => {
    if (path.endsWith("/preview")) return { checking: { key: "k1", checked: 40, of: 5000 }, systems: [] };
    if (path.startsWith("/api/checks/")) return { id: "p", task: "written:ab", title: "Groups", summary: "", changes: 4, results: [{ label: "Rows", columns: ["Name"], rows: [["a long list"]] }], report: false, expires: "2099-01-01T00:00:00Z", systems: [list({ will_make: 4, wrong: 1 }, "no")] };
    if (path.startsWith("/api/run-things/")) return { things: [{ n: 1, name: "night-shift", state: "will_make", words: "Will be made" }], found: 1, page: 0, size: 200 };
    return path.startsWith("/api/tasks/") ? form : [];
  });
  app.route = { ...app.route, screen: "task", arg: "written:ab" } as typeof app.route;
  const view = mount(TaskFlow, { target: document.body });
  try {
    const next = () => [...document.querySelectorAll("button")].find((b) => b.textContent?.includes("Next: check the changes"));
    await vi.waitFor(() => expect(next(), document.body.textContent || "").toBeDefined());
    next()!.click();
    await vi.waitFor(() => expect(document.body.textContent).toContain("night-shift"));
    const sent = asked.find((x) => x.path.endsWith("/preview"))!.body as Record<string, unknown>;
    expect(sent.only).toBeUndefined();
    const read = [...document.querySelectorAll("details")].find((x) => x.textContent?.includes("a long list"));
    expect(read?.open).toBe(false);
    expect(asked.some((x) => x.path === "/api/checks/k1")).toBe(true);
    expect(document.body.textContent).toContain("These changes can't be undone from here.");
  } finally {
    await unmount(view);
  }
});

test("what was read before a list is folded, and what comes after it is not", async () => {
  answers(() => ({ things: [], found: 0, page: 0, size: 200 }));
  const read = (stage: string, cell: string) => ({ system: "", stage, stage_title: stage, steps: [{ ...step, changes: false, state: "read", items: [{ id: stage, state: "read", can_undo: false, shown: { label: stage, columns: ["Name"], rows: [[cell]] } }] }] }) as unknown as TaskSystemView;
  const view = mount(RunSteps, { target: document.body, props: { systems: [read("rows", "everyone"), list({ made: 1 }), read("gone", "not found")] } });
  try {
    await settle();
    const cell = (words: string) => [...document.querySelectorAll("td")].find((x) => x.textContent?.includes(words))!;
    expect(cell("everyone").closest("details")?.open).toBe(false);
    expect(cell("not found").closest("details")).toBeNull();
  } finally {
    await unmount(view);
  }
});

const comparison = {
  label: "Compare two lists", columns: ["Only in the first", "Only in the second", "Different", "The same", "Set apart"],
  rows: [["0", "1", "0", "0", "0"]],
  parts: [{ label: "Only in the second", columns: ["Login"], rows: [["ana.pop"]] }],
};

test("a comparison can ask for one login without a step for each row", async () => {
  const form = { id: "own:people", title: "People", changes: false, report: true, inputs: [], steps_by_system: [], pick_one: true };
  answers((path) => {
    if (path.endsWith("/preview")) return { report: true, systems: [], results: [comparison] };
    return path.startsWith("/api/tasks/") ? form : [];
  });
  app.route = { ...app.route, screen: "task", arg: form.id } as typeof app.route;
  const view = mount(TaskFlow, { target: document.body });
  try {
    await settle();
    expect(document.body.textContent).not.toContain("Try it with one");
    const choose = (words: string) => [...document.querySelectorAll("label")].find((l) => l.textContent?.includes(words))!.click();
    choose("Only for one");
    flushSync();
    const input = document.querySelector<HTMLInputElement>("input[required]")!;
    input.value = "   ";
    input.dispatchEvent(new Event("input"));
    flushSync();
    expect(button("Show")!.disabled).toBe(true);
    input.value = " ana.pop ";
    input.dispatchEvent(new Event("input"));
    flushSync();
    button("Show")!.click();
    await settle();
    const last = () => asked.filter((x) => x.path.endsWith("/preview")).at(-1)?.body;
    expect(last()).toMatchObject({ pick: { ids: ["ana.pop"] } });
    expect(document.body.textContent).toContain("ana.pop");
    choose("All of them");
    flushSync();
    button("Show")!.click();
    await settle();
    expect(last()).not.toHaveProperty("pick");
  } finally {
    await unmount(view);
  }
});

test("a run shows the counts and the rows of a comparison before its changes", async () => {
  answers(() => ({ things: [], found: 0, page: 0, size: 200 }));
  const diff = { system: "", stage: "diff", stage_title: comparison.label, steps: [{ ...step, changes: false, state: "read", items: [{ id: "diff", state: "read", can_undo: false, shown: comparison }] }] };
  const view = mount(RunSteps, { target: document.body, props: { systems: [diff, list({ changed: 1 })] } });
  try {
    await settle();
    const read = document.querySelector("details")!;
    expect(read.textContent).toContain("Only in the second");
    expect([...read.querySelector("tbody")!.rows[0].cells].map((cell) => cell.textContent)).toEqual(comparison.rows[0]);
    expect(read.textContent).toContain("ana.pop");
  } finally {
    await unmount(view);
  }
});
