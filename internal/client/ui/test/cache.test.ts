// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, expect, test, vi } from "vitest";
import { clear, load, save } from "../src/lib/cache";
import { setScope } from "../src/lib/session";
import { answers, ask, clearCache } from "../src/lib/store.svelte";
import { homeRows } from "../src/places/systems";
import { needs } from "../src/places/waiting";
import { example } from "./example";

beforeEach(() => {
  localStorage.clear();
  setScope("");
});

const stored = () => Object.values({ ...localStorage }).join("\n");

test("the screens draw from what was kept, without the people", () => {
  save(example());
  for (const secret of ["Priya", "Jonas", "Example AI", "Turn off"]) expect(stored()).not.toContain(secret);
  expect(load().overview?.approvals_pending).toBe(1);
  expect(needs(load()).map((n) => n.key)).toEqual(["system-signin/Helpdesk"]);
  expect(homeRows(load())[0].words).toBe("Working · 214 people");
  expect(load().tasks?.[0].title).toBe("Someone is leaving");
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
