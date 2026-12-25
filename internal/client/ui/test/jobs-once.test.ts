// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { TaskSummary } from "../src/lib/types";
import { fitting } from "../src/places/fits";
import { groups, once } from "../src/places/tasks";

const task = (id: string, title: string, systems: string[], more: Partial<TaskSummary> = {}): TaskSummary =>
  ({ id, title, systems, family: "people", picks: ["person"], changes: true, report: false, steps: 1, ...more });

const tasks = [
  task("recipe:someone_leaving", "Someone is leaving", ["Staff", "Site"]),
  task("job:set_password", "Set a new password", ["Staff", "Site"], { several: true, job: "set_password" }),
  task("task:Staff:reset_password", "Set a new password", ["Staff"], { every: "job:set_password" }),
  task("task:Site:new_password", "Set a new password for someone", ["Site"], { every: "job:set_password" }),
  task("task:Staff:leaving", "Turn off their account", ["Staff"], { joins: "someone_leaving", part_of: "recipe:someone_leaving" }),
];

test("each job is there once, and no part of a ready-made task", () => {
  expect(once(tasks).map((k) => k.id)).toEqual(["recipe:someone_leaving", "job:set_password"]);
  // Without the ready-made task in the list, its part is the only way to do that job.
  expect(once(tasks.slice(1)).map((k) => k.id)).toContain("task:Staff:leaving");
});

test("a system's own list keeps its parts, and says what they are part of", () => {
  const rows = groups(tasks, "Staff").flatMap((g) => g.tasks);
  expect(rows.find((r) => r.id === "task:Staff:leaving")?.line).toBe("Part of Someone is leaving");
});

test("the same job that can't run at once is one row to choose a system from", () => {
  const add = [
    task("task:Mail:add_person", "Add a person", ["Mail"], { same: "job:add_person", same_title: "Add a person" }),
    task("task:Chat:new_account", "Create an account", ["Chat"], { same: "job:add_person", same_title: "Add a person" }),
  ];
  const [row, ...rest] = groups(add).flatMap((g) => g.tasks);
  expect(rest).toEqual([]);
  expect(row.title).toBe("Add a person");
  expect(row.on?.map((o) => o.system)).toEqual(["Mail", "Chat"]);
});

test("a person in several of a job's systems gets the job, and in one its own task", () => {
  expect(fitting(tasks, "person", ["Staff", "Site"]).map((f) => f.id)).toEqual(["job:set_password", "recipe:someone_leaving"]);
  expect(fitting(tasks, "person", ["Site"]).map((f) => f.id)).toEqual(["task:Site:new_password", "recipe:someone_leaving"]);
});
