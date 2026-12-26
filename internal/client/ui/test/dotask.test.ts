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

test("an issue picked for a routine's task brings its repository, and another repository takes it out", async () => {
  const thing = (kind: string, id: string, title: string) => ({ kind, id, title, system: "hub" });
  const pick = (key: string, kind: string, more = {}) => ({ key, label: key, type: kind, pick: kind, required: true, ...more });
  const form = { id: "action:hub:comment", title: "Comment", steps_by_system: [{ system: "hub", steps: [] }],
    inputs: [pick("repository", "other"), pick("issue", "issue", { within: "repository" })] };
  const asked: string[] = [];
  vi.stubGlobal("fetch", async (url: string) => {
    asked.push(url);
    const items = url.includes("kinds=issue") ? [thing("issue", "i1", "Broken link")] : [thing("other", "r2", "example/shop")];
    return new Response(JSON.stringify(url.endsWith("/within") ? { value: thing("other", "r1", "example/website") }
      : url.startsWith("/api/find") ? { groups: [{ kind: items[0].kind, items }] } : form));
  });
  let task: NonNullable<Do["task"]> = { id: "action:hub:comment", input: {} };
  const props = { tasks: [], n: 0, hasItem: false, get task() { return task; }, set task(v) { task = v; } };
  shown = mount(DoTask, { target: document.body, props });
  const settle = async () => { await new Promise((ok) => setTimeout(ok, 30)); flushSync(); };
  const choose = async (key: string) => {
    document.getElementById(`do-0-${key}`)!.click();
    await settle();
    document.querySelector<HTMLButtonElement>(".found button")!.click();
    await settle();
  };
  await settle();
  await choose("issue");
  expect(task.input?.issue).toContain("'i1'");
  expect(task.input?.repository).toContain("'r1'");
  [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Change")!.click();
  await settle();
  await choose("repository");
  expect(task.input?.repository).toContain("'r2'");
  expect(task.input?.issue).toBeUndefined();
  document.getElementById("do-0-issue")!.click();
  await settle();
  expect(asked.at(-1)).toContain("&task=action%3Ahub%3Acomment&input=issue&within=");
});
