// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import type { TaskRun } from "../src/lib/types";
import { app } from "../src/lib/store.svelte";
import TaskFlow from "../src/places/TaskFlow.svelte";
import Run from "../src/places/Run.svelte";

function run(state: string, ...states: string[]): TaskRun {
  return {
    id: "job", task: "job", title: "Changes", state, by: "You", by_kind: "you",
    summary: "All changes", can_undo: state === "done",
    systems: states.map((state, n) => ({
      system: "System " + n,
      steps: [{ id: String(n), title: "Change", on: true, optional: false, changes: true, can_undo: false,
        items: [{ id: String(n), state, can_undo: false, message: state === "failed" ? "No access" : undefined }] }],
    })),
  } as TaskRun;
}

let view: ReturnType<typeof mount>;
const advance = async (ms: number) => {
  await vi.advanceTimersByTimeAsync(ms);
  flushSync();
};
const words = () => [...document.querySelectorAll(".steplist .state")].map(s => s.textContent);
const visible = (hidden: boolean) => {
  vi.spyOn(document, "hidden", "get").mockReturnValue(hidden);
  document.dispatchEvent(new Event("visibilitychange"));
};
async function open(...answers: unknown[]) {
  vi.useFakeTimers();
  visible(false);
  const fetch = vi.fn(async () => Response.json(answers.shift()));
  vi.stubGlobal("fetch", fetch);
  view = mount(Run, { target: document.body });
  flushSync();
  await advance(0);
  return fetch;
}
afterEach(async () => {
  await unmount(view);
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

test("six changes settle in order before the summary and controls appear", async () => {
  await open(run("running", ...Array(6).fill("pending")), run("done", ...Array(6).fill("done")));
  expect(document.querySelectorAll(".steplist")).toHaveLength(1);
  expect(document.querySelectorAll(".slab.dim")).toHaveLength(6);
  await advance(200);
  for (let n = 0; n < 6; n++) {
    expect(words()).toEqual([...Array(n).fill("Done"), "Running", ...Array(5 - n).fill("Not yet")]);
    expect(document.querySelector(".run")?.parentElement?.textContent).toContain("System " + n);
    expect(document.body.textContent).not.toContain("All changes");
    expect(document.body.textContent).not.toContain("Undo all");
    await advance(80);
  }
  expect(words()).toEqual(Array(6).fill("Done"));
  expect(document.body.textContent).toContain("All changes");
  expect(document.body.textContent).toContain("Undo all");
  expect(document.querySelector('[role="status"]')?.textContent).toBe("Done");
});

test("what was looked up before the run is not counted and its thread waits for the run", async () => {
  const states = ["pending", "read", "pending", "pending"];
  const looked = (r: TaskRun) => { r.systems![1].steps![0].changes = false; return r; };
  await open(looked(run("running", ...states)), looked(run("running", "done", "read", "running", "pending")));
  expect(document.querySelectorAll(".steplist li.go")).toHaveLength(0);
  await advance(300);
  expect(document.querySelectorAll(".steplist li.go")).toHaveLength(2);
  expect(document.querySelector('[role="status"]')?.textContent).toBe("1 of 3 done");
});

test("what a step says of its result waits until the step has settled", async () => {
  const next = run("done", "done", "done");
  next.systems![0].steps![0].items![0].message = "It was already so";
  await open(run("running", "pending", "pending"), next);
  await advance(200);
  expect(words()).toEqual(["Running", "Not yet"]);
  expect(document.body.textContent).not.toContain("It was already so");
  await advance(90);
  expect(words()).toEqual(["Done", "Running"]);
  expect(document.body.textContent).toContain("It was already so");
});

test("a single change settles immediately with reduced motion", async () => {
  vi.stubGlobal("matchMedia", () => ({ matches: true }));
  await open(run("running", "pending"), run("done", "done"));
  await advance(200);
  expect(words()).toEqual(["Done"]);
});

test("failure shows its reason immediately and leaves skipped steps dim", async () => {
  await open(run("running", "running", "pending", "pending"), run("failed", "done", "failed", "skipped"));
  await advance(200);
  expect(words()).toEqual(["Done", "Failed", "Skipped"]);
  expect(document.querySelector(".wait")?.parentElement?.textContent).toContain("No access");
  expect(document.querySelectorAll(".slab.dim")).toHaveLength(1);
});

test("opening during a long run shows its current system and folds finished systems", async () => {
  await open(run("running", ...Array(30).fill("done"), "running", ...Array(29).fill("pending")), run("done", ...Array(60).fill("done")));
  expect(document.querySelectorAll("details[open]")).toHaveLength(1);
  expect(document.querySelector("details[open] summary")?.textContent).toContain("System 30");
  expect(document.querySelector('[role="status"]')?.textContent).toBe("30 of 60 done");
  await advance(700);
  expect(document.querySelectorAll("details[open]")).toHaveLength(0);
  expect(document.querySelectorAll("details")).toHaveLength(60);
  expect(document.body.textContent).toContain("All changes");
});

test.each(["waiting", "paused"])("%s slows reads until work resumes", async state => {
  const calls = await open(run("running", "done", "pending"), run(state, "done", "waiting"),
    run("running", "done", "running"), run("done", "done", "done"));
  await advance(5199);
  expect(calls).toHaveBeenCalledTimes(2);
  expect(words()).toEqual(["Done", "Waiting"]);
  await advance(1);
  expect(words()).toEqual(["Done", "Running"]);
  await advance(290);
  expect(words()).toEqual(["Done", "Done"]);
});

test("reads stop in a hidden page and resume once on return", async () => {
  const calls = await open(run("running", "pending"), run("done", "done"));
  visible(true);
  await advance(5000);
  expect(calls).toHaveBeenCalledTimes(1);
  visible(false);
  visible(false);
  await advance(100);
  expect(calls).toHaveBeenCalledTimes(2);
  expect(words()).toEqual(["Done"]);
});

test("an older run starts folded and undo follows the order of its preview", async () => {
  const original = run("done", ...Array(4).fill("done"));
  const steps = ["3", "2", "1", "0"].map(id => ({ id, system: "System " + id, title: "Change", ok: true }));
  await open(original, { run: original, steps }, { run: run("undone", ...Array(4).fill("undone")), steps });
  expect(document.querySelectorAll("details")).toHaveLength(4);
  for (const label of ["Undo all", "Undo them"]) {
    [...document.querySelectorAll("button")].find(b => b.textContent?.trim() === label)!.click();
    await advance(0);
  }
  expect(document.querySelector(".steplist li")?.textContent).toContain("System 3");
  await advance(90);
  expect(words()).toEqual(["Undone", "Being undone", "Not yet", "Not yet"]);
  await advance(270);
  expect(words()).toEqual(Array(4).fill("Undone"));
});

test("returning during undo keeps the pending request and reports a refused change", async () => {
  const original = run("done", "done");
  const step = { id: "0", system: "System 0", title: "Change", ok: true };
  const calls = await open(original, { run: original, steps: [step] });
  [...document.querySelectorAll("button")].find(b => b.textContent?.trim() === "Undo all")!.click();
  await advance(0);
  let reply!: (r: Response) => void;
  calls.mockImplementationOnce(() => new Promise(resolve => { reply = resolve; }));
  [...document.querySelectorAll("button")].find(b => b.textContent?.trim() === "Undo them")!.click();
  await advance(0);
  visible(true);
  visible(false);
  await advance(6000);
  expect(calls).toHaveBeenCalledTimes(3);
  expect(words()).toEqual(["Being undone"]);
  reply(Response.json({ run: original, steps: [{ ...step, ok: false, message: "Denied" }] }));
  await advance(0);
  expect(words()).toEqual(["Failed"]);
  expect(document.querySelector(".steplist")?.textContent).toContain("Denied");
  expect(document.querySelector('[role="status"]')?.textContent).toBe("Couldn't undo it");
});

test("a change completed by the start request still settles on the task page", async () => {
  vi.useFakeTimers();
  visible(false);
  Element.prototype.scrollIntoView ??= () => {};
  const result = run("done", "done");
  const form = { id: "written:one", title: result.title, written: true, changes: true, inputs: [], steps_by_system: result.systems };
  vi.stubGlobal("fetch", async (path: string) => {
    if (path.endsWith("/preview")) return Response.json({ ...result, changes: 1, expires: "2099-01-01T00:00:00Z" });
    if (path.endsWith("/run")) return Response.json(result);
    return Response.json(path.startsWith("/api/tasks/") ? form : []);
  });
  app.route = { ...app.route, screen: "task", arg: form.id } as typeof app.route;
  view = mount(TaskFlow, { target: document.body });
  flushSync();
  await advance(0);
  for (const label of ["Next: check the changes", "Make the change"]) {
    const button = [...document.querySelectorAll("button")].find(b => b.textContent?.includes(label));
    expect(button, document.body.textContent || "").toBeDefined();
    button!.click();
    await advance(0);
  }
  expect(words()).toEqual(["Running"]);
  await advance(90);
  expect(words()).toEqual(["Done"]);
  expect(document.body.textContent).toContain("All changes");
});
