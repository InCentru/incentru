// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { setPicked, takePicked } from "../src/lib/picked";
import type { Account, TaskRun, TaskSummary } from "../src/lib/types";
import { fitting, forAccount, runsAbout } from "../src/places/fits";

const task = (id: string, title: string, systems: string[], picks: string[], more: Partial<TaskSummary> = {}): TaskSummary =>
  ({ id, title, systems, picks, changes: true, report: false, steps: 1, ...more });

const tasks = [
  task("recipe:someone_leaving", "Someone is leaving", ["Staff", "Mail"], ["person"]),
  task("task:Staff:leaving", "Turn off their account", ["Staff"], ["person"], { joins: "someone_leaving" }),
  task("task:Staff:password", "Set a new password", ["Staff"], ["person"]),
  task("task:Mail:password", "Set a new password", ["Mail"], ["person"]),
  task("task:Staff:unlock", "Unlock an account", ["Staff"], ["person"], { fits: ["off"] }),
  task("task:Assets:hand_out", "Hand out a laptop", ["Assets"], ["device", "person"]),
  task("task:Wiki:report", "Count pages", ["Wiki"], []),
];

test("a person's page offers the tasks for a person on their systems, ready-made ones last", () => {
  expect(fitting(tasks, "person", ["Staff", "Mail"]).map((f) => f.label)).toEqual([
    "Set a new password · Staff", "Set a new password · Mail", "Someone is leaving",
  ]);
  expect(fitting(tasks, "person", ["Staff"], ["off"]).map((f) => f.label)).toContain("Unlock an account");
  expect(fitting(tasks, "person", ["Wiki"])).toEqual([]);
  expect(fitting(tasks, "device", ["Assets"]).map((f) => f.id)).toEqual(["task:Assets:hand_out"]);
});

test("an account that is turned off gets the task that turns it back on", () => {
  const account = (on: boolean, system = "Staff"): Account =>
    ({ system, connector: "dir", id: "u1", on, admin: false, groups: [], roles: [], facts: [] });
  expect(forAccount(tasks, account(false))?.id).toBe("task:Staff:unlock");
  expect(forAccount(tasks, account(true))).toBeUndefined();
  expect(forAccount(tasks, account(false, "Mail"))).toBeUndefined();
});

test("what was done shows the runs given this person", () => {
  const run = (id: string, about: TaskRun["about"]): TaskRun =>
    ({ id, task: "t", title: "t", state: "done", summary: "", by: "You", by_kind: "you", systems: [], can_undo: false, about });
  const runs = [run("r1", [{ kind: "person", id: "p1" }]), run("r2", [{ kind: "person", id: "p2" }]), run("r3", undefined)];
  expect(runsAbout(runs, (a) => a.kind === "person" && a.id === "p1").map((r) => r.id)).toEqual(["r1"]);
});

test("the picked person reaches only the task they were picked for, once", () => {
  setPicked("task:Staff:unlock", { kind: "person", id: "p1", title: "Mei Chen" });
  expect(takePicked("task:Staff:unlock")?.id).toBe("p1");
  expect(takePicked("task:Staff:unlock")).toBeUndefined();
  setPicked("task:Staff:unlock", { kind: "person", id: "p1", title: "Mei Chen" });
  expect(takePicked("task:Mail:password")).toBeUndefined();
});
