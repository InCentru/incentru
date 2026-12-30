// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { app, clearCache } from "../src/lib/store.svelte";
import type { ListedTask } from "../src/lib/types";
import Tasks from "../src/places/Tasks.svelte";
import { example } from "./example";
import "./pages";

const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toISOString();
const row = (id: string, more: Partial<ListedTask> = {}): ListedTask => ({ id, name: id, steps: 2, starts: "person", when: "When you run it", on: true, runs: [], task: "own:" + id, own: true, ...more });
const runs = (n: number) => Array.from({ length: n }, (_, i) => ({ at: ago(n - i), n: i % 5 }));
const ROWS = [
  row("Leavers", { task: "own:l", routine: "l", starts: "schedule", when: "Every day at 02:00", script: "leavers.ps1", runs: [...runs(13), { at: ago(0), n: 212, state: "stopped" }],
    approval: "a1", stopped: { of: "turned_off", more_than: 20, n: 212, most: 7, runs: 13 }, last: { at: ago(0), words: "Stopped itself", state: "stopped" } }),
  row("Once", { runs: runs(1), last: { at: ago(1), words: "4 changed" } }),
  row("Never"),
];

let shown: ReturnType<typeof mount> | undefined;
let sent: string[] = [];
const settle = async () => {
  for (let i = 0; i < 4; i++) {
    await new Promise((ok) => setTimeout(ok, 15));
    flushSync();
  }
};
async function open(name = "tasks", rows = ROWS, more: Record<string, unknown> = {}, system: string | null = null) {
  sent = [];
  const a = example();
  const answers: Record<string, unknown> = {
    "/api/task-list": rows, "/api/overview": { ...a.overview, waiting: 1 }, "/api/connections": a.connections, "/api/tasks": a.tasks, "/api/me": {}, "/api/demo": { connections: false },
    "/api/written-tasks": [], "/api/ai-job-offer": null, "/api/routines/ready": [], "/api/tasks/own:Once/brake": { takes_away: [], rules: [{ more_than: 20, of: "turned_off", words: "" }], suggested: [], runs: [] },
    "/api/tasks/own:Once": { id: "own:Once", title: "Once", inputs: [], report: false, steps_by_system: [{ system: "Staff", steps: [{ id: "s", title: "Turn off the account", on: true, changes: true, optional: false }] }] },
    ...more,
  };
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = decodeURIComponent(url.split("?")[0]);
    if (init?.method && init.method !== "GET") sent.push(`${init.method} ${path} ${init.body || ""}`);
    const body = answers[path];
    return body === undefined ? new Response('{"error":"No."}', { status: 404 }) : new Response(JSON.stringify(body));
  });
  app.route = { name, hash: "#" + name, arg: system } as unknown as typeof app.route;
  shown = mount(Tasks, { target: document.body });
  await settle();
}
const names = () => [...document.querySelectorAll("#task-rows .title")].map((e) => e.textContent);
const press = async (key: string) => {
  (document.activeElement as HTMLElement).dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
  await settle();
};
const button = (words: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === words);
afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
  clearCache();
  vi.unstubAllGlobals();
});

test("each tab has its tasks, and the page is always called Tasks", async () => {
  for (const [tab, want] of [["tasks", ["Leavers", "Once", "Never"]], ["routines", ["Leavers"]], ["by-hand", ["Once", "Never"]]] as const) {
    await open(tab);
    expect(names(), tab).toEqual(want);
    expect(document.querySelector("h1")!.textContent).toBe("Tasks");
    unmount(shown!);
    shown = undefined;
  }
});

const leaving = () => document.querySelector('.group a[href="#task/recipe%3Asomeone_leaving"]');

test.each([1, 5])("ready-made tasks follow a table of %i rows", async (n) => {
  const routines = [ROWS[0], ...Array.from({ length: n - 1 }, (_, i) => row("Routine " + i, { starts: "schedule" }))];
  await open("tasks", routines);
  expect(names()).toHaveLength(n);
  expect(document.querySelector("a.halted")).not.toBeNull();
  expect(document.querySelector("table")!.compareDocumentPosition(leaving()!))
    .toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  expect(document.querySelector('p a[href="#by-hand"]')).toBeNull();
});

test("six rows leave a focusable link to the ready-made tasks", async () => {
  await open("tasks", Array.from({ length: 6 }, (_, i) => row("Task " + i)));
  expect(names()).toHaveLength(6);
  expect(leaving()).toBeNull();
  const link = document.querySelector<HTMLAnchorElement>('p a[href="#by-hand"]')!;
  expect(link.textContent).toBe("1 more task that your systems bring");
  expect(link.tabIndex).toBe(0);
  link.focus();
  expect(document.activeElement).toBe(link);
  app.route = { ...app.route, name: "by-hand", hash: "#by-hand" };
  await settle();
  expect(leaving()).not.toBeNull();
});

test("the last run's counts read as one sentence", async () => {
  await open("tasks", [row("Someone is leaving", { last: { at: new Date().toISOString(), words: "1 removed, 3 turned off, 2 more" } })]);
  expect(document.querySelector("#task-rows .last")!.textContent).toBe("1 removed, 3 turned off, 2 more");
});

test("choosing a system shows its ready-made tasks", async () => {
  await open("tasks", Array.from({ length: 6 }, (_, i) => row("Task " + i)), {}, "Staff");
  expect(names()).toEqual([]);
  expect(leaving()).not.toBeNull();
});

test("a stopped task says so on top, with its numbers and the way to its answer", async () => {
  await open();
  const on = document.querySelector<HTMLAnchorElement>("a.halted")!;
  expect(on.getAttribute("href")).toBe("#approvals/a1");
  expect(on.textContent).toContain("Leavers stopped itself. 212 would be turned off. In the last 13 runs it was never more than 7.");
});

test("a row shows its script and a bar for each run", async () => {
  await open();
  const [leavers, once, never] = [...document.querySelectorAll("#task-rows tr")];
  expect(leavers.textContent).toContain("was leavers.ps1");
  expect(leavers.querySelectorAll(".bars i")).toHaveLength(14);
  expect(leavers.querySelectorAll(".bars i.stopped")).toHaveLength(1);
  expect(once.querySelectorAll(".bars i")).toHaveLength(1);
  expect(never.textContent).toContain("Has not run yet");
});

test("the arrows move, Enter opens and Escape closes", async () => {
  await open();
  const at = () => document.activeElement?.querySelector(".title")?.textContent;
  document.querySelector<HTMLElement>('#task-rows button[tabindex="0"]')!.focus();
  await press("Home");
  await press("ArrowDown");
  expect(at()).toBe("Once");
  (document.activeElement as HTMLElement).click(); // what Enter does on a button
  await vi.waitFor(() => expect(document.querySelector("#task-pane")?.textContent).toContain("Turn off the account"));
  await press("Escape");
  expect(document.querySelector("#task-pane")).toBeNull();
  await press("End");
  expect(at()).toBe("Never");
});

test("a check in the pane says how many change, and the yes runs that check", async () => {
  const plan = { id: "p1", task: "own:Once", title: "Once", summary: "3 changes", changes: 3, report: false, expires: new Date(Date.now() + 60_000).toISOString(), systems: [] };
  await open("tasks", ROWS, {
    "/api/tasks/own:Once/preview": plan,
    "/api/tasks/run": { id: "r1", task: "own:Once", title: "Once", state: "done", summary: "3 changed.", by: "you", by_kind: "you", can_undo: true, systems: [], started: ago(0), finished: ago(0) },
  });
  document.querySelectorAll<HTMLElement>("#task-rows tr")[1].click();
  await settle();
  expect(document.querySelector("#task-pane")!.textContent).toContain("Stops above 20 turned off");
  button("Check now")!.click();
  await settle();
  expect(sent.some((s) => s.includes("/api/tasks/run"))).toBe(false);
  button("Do these 3 changes")!.click();
  await settle();
  expect(sent.at(-1)).toContain('/api/tasks/run {"plan":"p1"');
  expect(document.querySelector("#task-pane")!.textContent).toContain("3 changed.");
  expect(button("Take back")).toBeDefined();
});

test("a check that is over the brake can't be run from the pane", async () => {
  await open("tasks", ROWS, { "/api/tasks/own:Once/preview": { id: "p1", task: "own:Once", title: "Once", summary: "", changes: 212, brake: "212 would be turned off.", report: false, expires: ago(-1), systems: [] } });
  document.querySelectorAll<HTMLElement>("#task-rows tr")[1].click();
  await settle();
  button("Check now")!.click();
  await settle();
  expect(document.querySelector("#task-pane")!.textContent).toContain("212 would be turned off.");
  expect(button("Do these 212 changes")).toBeUndefined();
});

test("a routine without a task counts what it found, and a kept run is a press away", async () => {
  await open("tasks", [
    row("Is it up", { task: undefined, own: false, routine: "up", starts: "found", when: "Every 5 minutes", runs: [{ at: ago(1), n: 2 }] }),
    row("Once", { runs: runs(1), last: { at: ago(1), words: "4 changed", run: "r9" } }),
  ]);
  const bars = [...document.querySelectorAll("#task-rows .bars i")].map((b) => b.getAttribute("title")!);
  expect(bars[0]).toContain("2 found");
  expect(bars[1]).toContain("changed");
  (document.querySelectorAll("#task-rows button")[1] as HTMLElement).click();
  await vi.waitFor(() => expect(document.querySelector('#task-pane a[href="#run/r9"]')?.textContent).toContain("4 changed"));
});
