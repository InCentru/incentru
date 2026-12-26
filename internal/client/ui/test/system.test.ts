// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { TestResult } from "../src/lib/systemtypes";
import type { TaskSummary } from "../src/lib/types";
import { failed, listed, passed, todo, todoLine } from "../src/places/system";

const task = (id: string, title: string, more: Partial<TaskSummary> = {}): TaskSummary =>
  ({ id, title, systems: ["Staff"], changes: true, report: false, steps: 1, ...more });

test("a system's own tasks come first, then the ready-made ones, then the reports", () => {
  const tasks = [
    task("recipe:report", "Monthly report", { family: "reports", changes: false }),
    task("recipe:someone_leaving", "Someone is leaving"),
    task("task:Staff:leaving", "Turn off their account", { part_of: "recipe:someone_leaving" }),
    task("task:Staff:unlock", "Unlock an account"),
  ];
  const shown = todo(tasks);
  expect(shown.map((k) => k.id)).toEqual(["task:Staff:leaving", "task:Staff:unlock", "recipe:someone_leaving", "recipe:report"]);
  expect(shown.map((k) => todoLine(k, tasks))).toEqual(["Part of Someone is leaving · Waits for your OK", "Waits for your OK", "Waits for your OK", ""]);
});

test("a failed check is something to fix, and the others say how it is doing", () => {
  const result: TestResult = {
    works: true, counts: [], tested: "2026-12-14T07:00:00Z",
    checks: [{ title: "Reached it", ok: true }, { title: "Doesn't say", ok: null }, { title: "Can't set passwords", ok: false, fix: "Ask for the right." }],
  };
  expect(passed(result).map((c) => c.title)).toEqual(["Reached it", "Doesn't say"]);
  expect(failed(result).map((c) => c.fix)).toEqual(["Ask for the right."]);
  // A system that does not answer says so by itself.
  expect(failed({ ...result, works: false })).toEqual([]);
});

test("a system's lists are one line when they were read together, and one each otherwise", () => {
  const system = { system: "Base", state: "idle", people: 0, things: 0, last: new Date().toISOString() };
  const people = { kind: "person", label: "People", last: system.last };
  const tables = { kind: "other", label: "Tables", last: new Date(Date.now() - 3 * 3600_000).toISOString(), every_minutes: 1440 };
  expect(listed(system)).toEqual(["Listed just now"]);
  expect(listed({ ...system, lists: [people, { ...people, label: "Groups" }] })).toEqual(["Listed just now"]);
  expect(listed({ ...system, lists: [people, tables] })).toEqual(["People: listed just now", "Tables: listed 3 hours ago, at most every 24 hours"]);
  expect(listed({ ...system, lists: [people, { ...tables, last: undefined }] })[1]).toBe("Tables: not listed yet");
  expect(listed(undefined)).toEqual([]);
});
