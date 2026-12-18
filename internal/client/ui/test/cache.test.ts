// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, expect, test, vi } from "vitest";
import { clear, load, save } from "../src/lib/cache";
import { setScope } from "../src/lib/session";
import { answers, ask, clearCache } from "../src/lib/store.svelte";
import { homeView } from "../src/places/home";
import { example } from "./example";

beforeEach(() => {
  localStorage.clear();
  setScope("");
});

const stored = () => Object.values({ ...localStorage }).join("\n");

test("Home draws from what was kept, without the people", () => {
  save(example());
  for (const secret of ["Priya", "Jonas", "Example AI", "Turn off"]) expect(stored()).not.toContain(secret);
  const v = homeView(load(), new Date(2026, 0, 5, 9));
  expect(v.title).toBe("Good morning. 2 things need you.");
  expect(v.needs[0]).toMatchObject({ title: "1 change waits for your OK", lines: [] });
  expect(v.systems[0].words).toBe("Working · 214 people");
  expect(v.jobs[0].title).toBe("Someone is leaving");
});

test("a field an answer gains is not kept", () => {
  const a = example();
  Object.assign(a.connections[0], { owner: "Omar Haddad" });
  Object.assign(a.health.areas![1].items![0], { seen: "Omar Haddad" });
  Object.assign(a.overview, { last: "Omar Haddad" });
  save(a);
  expect(stored()).not.toContain("Omar");
});

test("a phone keeps nothing, and clearing leaves nothing", () => {
  setScope("approvals");
  save(example());
  expect(localStorage.getItem("incentru.screen.v1")).toBeNull();
  setScope("");
  save(example());
  clear();
  expect(load()).toEqual({});
});

test("an answer that comes after clearing is not kept", async () => {
  let arrive = (_: Response) => {};
  vi.stubGlobal("fetch", () => new Promise<Response>((ok) => (arrive = ok)));
  const slow = ask("health", "/api/health");
  clearCache();
  arrive(new Response(JSON.stringify(example().health)));
  await slow;
  vi.unstubAllGlobals();
  expect(answers()).toEqual({});
  expect(stored()).toBe("");
});
