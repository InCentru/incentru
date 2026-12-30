// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { pick, rows } from "../src/places/activity";
import { cameOf, stepRows, type Counts, type SessionStep } from "../src/places/sessionSteps";

const at = (m: number) => `2026-03-10T14:${String(m).padStart(2, "0")}:00Z`;
const step = (n: number, what: string, extra: Partial<SessionStep> = {}): SessionStep => ({ n, at: at(n), what, system: "Staff", about: [], ...extra });
const none: Counts = { reads: 0, found: 0, changes: 0, undone: 0, refused: 0, failed: 0, waiting: 0 };

test("a session reads step by step", () => {
  const list = stepRows([
    step(1, "prep", { system: undefined }),
    step(2, "prep"),
    step(3, "read", { title: "Search the directory", found: 14, hidden: 28, line: 1 }),
    step(4, "refused", { title: "Delete an account", why: "lock" }),
    step(5, "refused", { title: "Change an account", why: "rules" }),
    step(6, "asked", { title: "Unlock an account", approval: "abcd2345", decision: { state: "approved", at: at(7), by: { kind: "you" } } }),
    step(8, "changed", { title: "Unlock an account", fields: ["dn"], about: [{ token: "[id 1]", value: "uid=ada" }] }),
    step(9, "asked", { title: "Remove from a group", approval: "efgh2345" }),
    step(10, "asked", { title: "Remove from a group", expired: true }),
    step(11, "task", { title: "Somebody leaves", system: undefined, run: "r1", ended: { state: "undone", at: at(12), changes: 3, undone: 3, by: { kind: "you" } } }),
    step(13, "read", { times: 300 }),
  ]);
  expect(list.map((r) => [r.slab, r.name, r.line])).toEqual([
    ["dim", "Found out what it can do", "Staff"],
    ["done", "Search the directory", "Staff · 14 found · 28 details hidden from the AI"],
    ["dim", "Delete an account", "Staff · refused by a safety rule on this computer"],
    ["dim", "Change an account", "Staff · refused: the rules about who may do what don't allow it"],
    ["done", "Unlock an account", "Staff · you said yes"],
    ["done", "Unlock an account", "Staff · done · gave: dn"],
    ["ask", "Remove from a group", "Staff · waits for an OK"],
    ["done", "Remove from a group", "Staff · nobody decided in time"],
    ["done", "Somebody leaves", "undone · 3 changes · 3 changes taken back"],
    ["done", "Read something", "Staff · 300 times"],
  ]);
  expect(list[6].action?.href).toBe("#approvals/efgh2345");
  expect(list[8].action?.href).toBe("#run/r1");
  expect(list[1].call).toBe(1);
});

test("the one who decided is named", () => {
  const by = (by: SessionStep["decision"] extends infer D ? NonNullable<D> extends { by: infer B } ? B : never : never, state = "rejected") =>
    stepRows([step(1, "asked", { system: undefined, decision: { state, at: at(2), by } })])[0].line;
  expect(by({ kind: "app", name: "Phone" })).toBe("rejected from Phone");
  expect(by({ kind: "person", name: "Priya Nair" }, "approved")).toBe("Priya Nair said yes");
  expect(by({ kind: "organisation" }, "approved")).toBe("approved in InCentru Cloud");
});

test("what the AI tool went on to stands between the steps", () => {
  const purposes = [{ text: "Unlock accounts", at: at(0) }, { text: "Then check the groups", at: at(2) }];
  expect(stepRows([step(1, "read"), step(3, "read")], purposes).map((r) => r.name)).toEqual([
    "What for, in the AI's words: Unlock accounts", "Read something", "What for, in the AI's words: Then check the groups", "Read something",
  ]);
  expect(stepRows([step(1, "read")], purposes.slice(0, 1))).toHaveLength(1);
});

test("what came of it says first what matters most", () => {
  expect(cameOf({ ...none, reads: 2, found: 14 })).toBe("Nothing changed · 14 things read");
  expect(cameOf({ ...none, waiting: 1, refused: 2 })).toBe("1 change waits for an OK · 2 refused");
});

test("a recorded session is one row a day, with what it was for", () => {
  const day = (day: string, last: string, extra: Partial<Counts> = {}) => ({ ...none, day, first: last, last, systems: ["Staff"], ...extra });
  const input = {
    since: "2026-03-09T00:00:00Z",
    names: { "example-ai": "Example AI" },
    log: { days: 2, more: false, records: [], refusals: [], entries: [
      { time: "2026-03-10T14:10:00Z", tool: "example-ai", ok: true, session: "s1" },
      { time: "2026-03-10T14:10:00Z", tool: "example-ai", ok: true, session: "s1", approval: "requested", approval_id: "abcd2345" },
      { time: "2026-03-10T14:11:00Z", tool: "example-ai", ok: true, session: "gone" },
    ] },
    approvals: [{ id: "abcd2345", ai_tool: "example-ai", tool: "set", requested: "2026-03-10T14:10:00Z", expires: "2026-03-10T14:20:00Z", decided: "2026-03-10T14:12:00Z", state: "approved", summary: "Unlock Jonas Berg" }],
    sessions: [{ id: "s1", ai_tool: "example-ai", started: "2026-03-08T09:00:00Z", last: "2026-03-10T14:13:00Z", calls: 9, connections: ["Staff"], recorded: true,
      purposes: [{ text: "Unlock accounts", at: "2026-03-08T09:00:00Z" }, { text: "Check the groups", at: "2026-03-10T14:00:00Z" }],
      days: [day("2026-03-08", "2026-03-08T09:30:00Z"), day("2026-03-09", "2026-03-09T10:00:00Z", { found: 3 }), day("2026-03-10", "2026-03-10T14:13:00Z", { changes: 1 })] }],
  };
  const all = rows(input);
  const ai = pick(all, "ai");
  expect(ai.map((r) => [r.key, r.what, r.detail])).toEqual([
    ["session:s1:2026-03-10", "Example AI: Check the groups", "1 change"],
    ["burst:example-ai:2026-03-10T14:11:00Z", "Example AI: 1 request", ""],
    ["session:s1:2026-03-09", "Example AI: Unlock accounts", "Nothing changed · 3 things read"],
  ]);
  expect(all.map((r) => r.key)).toContain("approval:abcd2345");
});
