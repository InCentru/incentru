// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { FindResult, TaskInput } from "../src/lib/types";
import Pick from "../src/parts/Pick.svelte";

let drawn: object | undefined;
beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  if (drawn) unmount(drawn);
  drawn = undefined;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** look types a name in the field of a person; each look then gets the next of the answers, and the last one again. */
async function look(...answers: Partial<FindResult>[]) {
  const fetched = vi.fn(async () => {
    const next = answers.length > 1 ? answers.shift() : answers[0];
    return new Response(JSON.stringify(next), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  vi.stubGlobal("fetch", fetched);
  drawn = mount(Pick, { target: document.body, props: { id: "who", input: { key: "who", label: "Who is leaving", type: "person", pick: "person" } as TaskInput } });
  const field = document.querySelector("input")!;
  field.focus();
  field.value = "priya";
  field.dispatchEvent(new Event("input", { bubbles: true }));
  await later(300);
  return fetched;
}
async function later(ms: number) {
  await vi.advanceTimersByTimeAsync(ms);
  flushSync();
}

test("a name typed while a system is first listed turns up by itself", async () => {
  await look({ groups: [], filling: true }, { groups: [], filling: true },
    { filling: false, groups: [{ kind: "person", items: [{ kind: "person", id: "p1", title: "Priya Nair", systems: ["chat"] }] }] as unknown as FindResult["groups"] });
  expect(document.body.textContent).toContain("still listing what is in your systems");
  await later(2100);
  expect(document.body.textContent).toContain("still listing what is in your systems");
  await later(2100);
  expect(document.body.textContent).toContain("Priya Nair");
  expect(document.body.textContent).not.toContain("still listing");
});

test("a name nobody has is looked for once", async () => {
  const fetched = await look({ groups: [], filling: false });
  expect(document.body.textContent).toContain("Nothing found. Try another name.");
  await later(10000);
  expect(fetched).toHaveBeenCalledTimes(1);
});

test("it stops looking once the field is gone", async () => {
  const fetched = await look({ groups: [], filling: true });
  unmount(drawn!);
  drawn = undefined;
  await later(10000);
  expect(fetched).toHaveBeenCalledTimes(1);
});
