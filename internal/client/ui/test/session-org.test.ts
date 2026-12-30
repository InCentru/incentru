// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test } from "vitest";
import { clearedWords, type SessionOrg as Org } from "../src/lib/sessions";
import SessionOrg from "../src/parts/SessionOrg.svelte";
import Terms from "../src/parts/Terms.svelte";
import { pick, rows, type Entry } from "../src/places/activity";

let mounted: object | undefined;
afterEach(async () => {
  if (mounted) await unmount(mounted);
  mounted = undefined;
});
function show(o: Org): string {
  mounted = mount(SessionOrg, { target: document.body, props: { o } });
  flushSync();
  return document.body.textContent!.replace(/\s+/g, " ");
}
const at = "2026-03-10T14:00:00Z";

test("a session shows exactly what the organisation has, and that nobody opened its names", () => {
  const text = show({
    name: "Example Org", state: "has", sent: at, looks: [], cut: 3,
    purposes: [{ text: "Unlock [name 1]", at }],
    steps: [{ n: 1, at, what: "read", untold: true, found: 1, about: [{ token: "[id 1]" }] }],
  });
  expect(text).toContain("Example Org has this record");
  expect(text).toContain("What for, in the AI's words: Unlock [name 1]");
  expect(text).toContain("a system Example Org wasn't told about · 1 found");
  expect(text).toContain("[id 1]");
  expect(text).toContain("3 steps in the middle were left out");
  expect(text).toContain("Nobody has opened the names of this session.");
});

test("who opened the names is told with when and why", () => {
  const text = show({ name: "Example Org", state: "has", sent: at, looks: [{ name: "Tom Ellis", why: "A customer complained", at, values: 2 }] });
  expect(text).toContain("Tom Ellis");
  expect(text).toContain("A customer complained");
  expect(text).toContain("2 details opened");
  expect(text).not.toContain("Nobody has opened");
});

test("a session that is not collected says so", () => {
  expect(show({ name: "Example Org", state: "not", looks: [] })).toContain("Example Org does not get this record");
});

test("the terms say who, why and how long", () => {
  mounted = mount(Terms, { target: document.body, props: { o: { on: true, org: "Example Org", since: at, reason: "We check customer data.", look: ["Tom Ellis", "Lena Hartmann"], keep_days: 90, longer_because: "An audit.", terms: "x" } } });
  flushSync();
  const text = document.body.textContent!;
  for (const part of ["Example Org keeps a record of your AI sessions", "We check customer data.", "Tom Ellis, Lena Hartmann", "90 days · An audit."]) expect(text).toContain(part);
});

test("a deleted session says when its record stays", () => {
  expect(clearedWords({}, "Gone")).toBe("Gone");
  expect(clearedWords({ stay: 1, org: "Example Org" }, "Gone")).toContain("stays until Example Org has received it");
});

test("opened names are a row of their own in Activity, not a request of an AI tool", () => {
  const entry: Entry = { time: at, tool: "Tom Ellis", action: "reveal", ok: true, reveal: "organisation", revealed: 2, session: "abcd2345" };
  const list = pick(rows({ log: { entries: [entry], refusals: [] } as never }), "ai");
  expect(list.map((r) => [r.who, r.what, r.detail, r.action?.href])).toEqual([["Tom Ellis", "Opened the names of an AI session", "2 details opened", "#sessions/abcd2345"]]);
});
