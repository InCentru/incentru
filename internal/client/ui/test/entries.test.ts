// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { Approval } from "../src/lib/approvals";
import { answer, changeKey, entries, has, hour, next, NOTHING, turn } from "../src/places/entries";

const change = (id: string, minute: number, more: Partial<Approval> = {}): Approval => ({
  id, ai_tool: "example", ai_tool_name: "Example AI", tool: "staff_update", connection: "Staff", action: "update",
  requested: `2026-05-01T10:${String(minute).padStart(2, "0")}:00Z`, expires: `2026-05-01T10:${String(minute + 10).padStart(2, "0")}:00Z`,
  state: "pending", names: [], summary: `Change ${id}`, title: "Change a person", simple: true, ...more,
} as Approval);

test("the list is newest first over all kinds, and what has no time comes last", () => {
  const page = turn(NOTHING, [change("a", 1), change("b", 9)]);
  const list = entries(page, [
    { key: "routine:r", dot: "warn", title: "The nightly check found something", lines: ["2 people"], seen: "r", at: "2026-05-01T10:05:00Z" },
    { key: "health:h", dot: "bad", title: "Helpdesk no longer accepts the sign-in.", lines: [] },
  ], [{ id: "s1", name: "Office", n: 2 }]);
  expect(list.map((e) => e.key)).toEqual(["change:b", "routine:r", "change:a", "server:s1", "health:h"]);
  expect(list.map((e) => e.kind)).toEqual(["change", "found", "change", "server", "problem"]);
});

test("a change without a time still has its place", () => {
  const [e] = entries(turn(NOTHING, [change("a", 1, { requested: undefined })]));
  expect([e.at, e.line]).toEqual([0, "Example AI"]);
});

test("requests of one kind become a group, which later ones join while it waits", () => {
  let page = turn(NOTHING, [change("a", 1, { kind: "k" }), change("b", 2, { kind: "k" }), change("c", 3, { kind: "other" })]);
  let list = entries(page);
  expect(list.map((e) => e.key)).toEqual(["change:c", "group:a"]);
  expect(list[1].title).toBe("Change a person: 2 requests");
  expect(has(list[1], changeKey("b"))).toBe(true);

  page = turn(page, [change("a", 1, { kind: "k" }), change("b", 2, { kind: "k" }), change("c", 3, { kind: "other" }), change("d", 4, { kind: "k" })]);
  list = entries(page);
  expect(list.map((e) => e.key)).toEqual(["group:a", "change:c"]);
  expect(list[0].changes!.map((c) => c.id)).toEqual(["a", "b", "d"]);
});

test("a group that was answered stays, and new requests form another", () => {
  const yes = { state: "approved", decided: "2026-05-01T10:06:00Z", kind: "k" } as const;
  const first = turn(NOTHING, [change("a", 1, { kind: "k" }), change("b", 2, { kind: "k" })]);
  const list = entries(turn(first, [change("a", 1, yes), change("b", 2, yes), change("c", 7, { kind: "k" }), change("d", 8, { kind: "k" })]));
  expect(list.map((e) => [e.key, e.state])).toEqual([["group:c", "waiting"], ["group:a", "answered"]]);
});

test("a stopped run and somebody else's change are never in a group", () => {
  const page = turn(NOTHING, [
    change("a", 1, { kind: "k", stopped: "It would turn off 40 people." }), change("b", 2, { kind: "k", stopped: "It would turn off 41 people." }),
    change("c", 3, { kind: "k", not_yours: true }), change("d", 4, { kind: "k", not_yours: true }),
  ]);
  const list = entries(page);
  expect(list.map((e) => e.kind)).toEqual(["change", "change", "change", "change"]);
  expect(list.map((e) => e.slab)).toEqual(["done", "done", "wait", "wait"]);
  expect(list[3].title).toBe("It would turn off 40 people.");
});

test("what was answered while the page is open stays, and what is gone has ended", () => {
  const page = turn(turn(NOTHING, [change("a", 1), change("b", 2)]), [change("a", 1, { state: "approved", decided: "2026-05-01T10:06:00Z" })]);
  const [b, a] = entries(page);
  expect([a.state, a.slab]).toEqual(["answered", "done"]);
  expect(a.line).toMatch(/^you said yes at .*\d\d:06/);
  expect([b.state, b.line]).toEqual(["ended", "it ended before an answer"]);
  expect(next(entries(page), "change:a")).toBeUndefined();
});

test("what was answered before is not listed, except the change the address names", () => {
  const old = [change("a", 1, { state: "used", decided: "2026-05-01T09:00:00Z" }), change("b", 2, { state: "rejected" })];
  expect(entries(turn(NOTHING, old))).toEqual([]);
  expect(entries(turn(NOTHING, old, "b")).map((e) => e.key)).toEqual(["change:b"]);
});

test("an answer from a paired app names it", () => {
  expect(answer(change("a", 1, { state: "approved", decided: "2026-05-01T10:06:00Z", decided_by: "Priya's phone" }))).toMatch(/^answered from Priya's phone at .*\d\d:06/);
  expect(answer(change("a", 1, { state: "rejected" }))).toBe("you said no");
});

test("the next one is the newest that waits", () => {
  const list = entries(turn(NOTHING, [change("a", 1), change("b", 2), change("c", 3, { not_yours: true })]));
  expect(next(list, "change:b")!.key).toBe("change:a");
  expect(next(list, "change:a")!.key).toBe("change:b");
});

test("a request from another day says the day", () => {
  const now = new Date();
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1, 14, 6);
  const day = yesterday.toLocaleDateString(undefined, { month: "short" });
  expect(hour(now.toISOString())).not.toContain(now.toLocaleDateString(undefined, { month: "short" }));
  expect(hour(yesterday.toISOString())).toContain(day);
});
