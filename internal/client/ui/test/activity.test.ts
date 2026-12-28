// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { counts, days, pick, requestWords, rows, type Entry } from "../src/places/activity";
import type { RoutineRun, TaskRun } from "../src/lib/types";

const run = (id: string, by_kind: TaskRun["by_kind"], finished: string, can_undo = false): TaskRun => ({
  id, task: "t", title: "Unlock an account", state: "done", summary: "", by: by_kind === "ai" ? "example-ai" : "You", by_kind,
  finished, systems: [{ system: "Staff", steps: [] }], can_undo,
});
const routine: RoutineRun = {
  id: "r1", routine: "morning", name: "Morning check", trigger: "schedule", started: "2026-03-10T08:00:00Z",
  finished: "2026-03-10T08:01:00Z", headline: "2 accounts are locked", state: "done", state_words: "Done", task_run: "t2",
};
const entry = (time: string, extra: Partial<Entry> = {}): Entry => ({ time, tool: "example-ai", connection: "Helpdesk", action: "search", ok: true, ...extra });

test("each kind of activity becomes a row, newest first, and a routine's task run shows once", () => {
  const list = rows({
    approvals: [
      { id: "abcd2345", ai_tool: "example-ai", tool: "set", requested: "2026-03-10T09:00:00Z", expires: "2026-03-10T09:10:00Z", state: "pending", summary: "Turn off Priya Nair" },
      { id: "efgh2345", ai_tool: "example-ai", tool: "set", requested: "2026-03-10T07:00:00Z", expires: "2026-03-10T07:10:00Z", decided: "2026-03-10T07:05:00Z", state: "approved", summary: "Unlock Jonas Berg" },
    ],
    runs: [run("t1", "you", "2026-03-10T10:42:00Z", true), run("t2", "routine", "2026-03-10T08:01:00Z", true)],
    routineRuns: [routine],
    noticed: [{ id: "n1", time: "2026-03-10T11:05:00Z", system: "Staff", kind: "admin_given", words: "Lena Hartmann was made an administrator in Staff.", item_kind: "person", item_id: "lena", person: "p1" }],
    names: { "example-ai": "Example AI" },
  });
  expect(list.map((r) => [r.kind, r.key])).toEqual([
    ["noticed", "noticed:n1"],
    ["you", "run:t1"],
    ["routine", "routine:r1"],
    ["ai", "approval:efgh2345"],
  ]);
  expect(list[0].action?.href).toBe("#person/p1");
  expect(list[1].undoRun).toBe("t1");
  expect(list[2].undoRun).toBe("t2");
  expect(list[3].what).toBe("Approved: Unlock Jonas Berg");
});

test("an AI tool's requests group into its kept session, and the rest into bursts", () => {
  const list = rows({
    log: {
      days: 1, more: false, records: [], refusals: [],
      entries: [
        entry("2026-03-10T14:10:00Z", { hidden: 3 }),
        entry("2026-03-10T14:12:00Z", { change: true }),
        entry("2026-03-10T16:00:00Z"),
        entry("2026-03-10T17:00:00Z"),
        entry("2026-03-10T17:05:00Z", { tool: "incentru Client" }),
      ],
    },
    sessions: [{ id: "s1", ai_tool: "example-ai", started: "2026-03-10T14:09:00Z", last: "2026-03-10T14:13:00Z", calls: 2, connections: ["Helpdesk"] }],
    names: { "example-ai": "Example AI" },
  });
  expect(list.map((r) => r.key)).toEqual(["burst:example-ai:2026-03-10T17:00:00Z", "burst:example-ai:2026-03-10T16:00:00Z", "session:s1"]);
  expect(list[2].what).toBe("Example AI: 2 requests to Helpdesk");
  expect(list[2].detail).toBe("1 change · 3 details hidden from the AI");
  expect(list[2].action?.href).toBe("#sessions/s1");
  expect(list[0].requests).toHaveLength(1);
});

test("chips pick their rows and count them, and rows fall into days", () => {
  const list = rows({ runs: [run("t1", "you", "2026-03-10T10:00:00Z"), run("t3", "ai", "2026-03-09T10:00:00Z")] });
  expect(pick(list, "you").map((r) => r.key)).toEqual(["run:t1"]);
  expect(pick(list, "all")).toHaveLength(2);
  expect(counts(list, 2)).toMatchObject({ all: 2, waiting: 2, you: 1, ai: 1, routine: 0, noticed: 0 });
  expect(days(list, new Date("2026-03-10T18:00:00Z")).map((d) => d.label)).toEqual(["Today", "Yesterday"]);
});

test("a decision made from a paired app names the app", () => {
  const e: Entry = { time: "2026-03-10T07:05:00Z", tool: "incentru Client", ok: true, change: true, approval: "approved", app: "Front desk" };
  expect(requestWords(e).tags).toContain("approved from Front desk");
  expect(requestWords({ ...e, app: undefined }).tags).toContain("approved");
});

test("starting either record is a person's action", () => {
  const time = "2026-03-10T10:42:00Z";
  const restart = { user: "alex", file: "activity-until-2026-03-10.log", kind: "unnumbered", entries: 12 };
  const list = rows({ log: {
    days: 1, more: false, records: [],
    entries: [entry(time, { tool: "incentru Client", restart })],
    refusals: [{ time, lock: "", what: "", restart: { ...restart, file: "lock-refusals-until-2026-03-10.jsonl" } }],
  } });
  expect(list.map(r => r.kind)).toEqual(["you", "you"]);
  expect(list[0].what).toContain(restart.file);
  expect(list[0].detail).toContain("no number");
});
