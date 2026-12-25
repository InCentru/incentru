// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import DoTask from "../src/parts/DoTask.svelte";
import type { Do } from "../src/lib/types";

let shown: object | undefined;
afterEach(() => {
  if (shown) unmount(shown);
  vi.unstubAllGlobals();
});

test("a routine's page shows and changes the systems of each step of a task the person made", async () => {
  const sys = (system: string, stage: string) => ({ system, stage, stage_title: stage === "tell" ? "Tell the teams" : "Look", steps: [] });
  const form = { id: "own:tell", title: "Tell", inputs: [], steps_by_system: [sys("North", "look"), sys("North", "tell"), sys("South", "tell")] };
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify(form)));
  let task: NonNullable<Do["task"]> = { id: "own:tell", input: {}, systems: ["North@tell"] };
  const props = { tasks: [], n: 0, hasItem: false, get task() { return task; }, set task(v) { task = v; } };
  shown = mount(DoTask, { target: document.body, props });
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  const sets = [...document.querySelectorAll("fieldset")];
  expect(sets.map((f) => f.querySelector("legend")!.textContent)).toEqual(["Tell the teams"]);
  const [north, south] = sets[0].querySelectorAll<HTMLInputElement>("input");
  expect([north.checked, south.checked]).toEqual([true, false]);
  north.click();
  expect(task.systems).toEqual(["@tell"]);
});
