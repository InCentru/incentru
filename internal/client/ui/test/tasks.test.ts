// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { TaskPlan, TaskSummary } from "../src/lib/types";
import { changes, choosing, count, csv, groups, nowFirst, routineFrom, runState } from "../src/places/tasks";

const task = (id: string, family: string, systems: string[], changes = false): TaskSummary =>
  ({ id, title: id, family, systems, changes, report: !changes, steps: 1 });

test("tasks are grouped by the kind of work, in a fixed order", () => {
  const list = [
    task("refund", "shop", ["Example Shop"], true),
    task("leaving", "people", ["Staff", "Helpdesk"], true),
    task("backup", "website", ["example.org"]),
    task("odd", "", ["Staff"]),
  ];
  const g = groups(list);
  expect(g.map((x) => [x.title, x.tasks.map((k) => k.id)])).toEqual([
    ["Website", ["backup"]], ["Shop", ["refund"]], ["People and access", ["leaving"]], ["Other", ["odd"]],
  ]);
  expect(g[2].tasks[0].line).toBe("Staff, Helpdesk · Waits for your OK");
  expect(groups(list, "Staff").flatMap((x) => x.tasks.map((k) => k.id))).toEqual(["leaving", "odd"]);
});

test("what answers now comes before the reports, which need days of data", () => {
  const list = [
    task("recipe:report", "reports", ["Shop"]), { ...task("task:site:uptime", "website", ["site"]), joins: "report" },
    task("task:site:up", "website", ["site"]), task("task:shop:refund", "shop", ["Shop"], true), task("recipe:website_report", "reports", ["site"]),
  ];
  expect(nowFirst(list).map((k) => k.id)).toEqual(
    ["task:site:up", "task:shop:refund", "recipe:report", "task:site:uptime", "recipe:website_report"]);
  expect(groups(list, "site")[0].tasks.map((k) => k.id)).toEqual(["task:site:up", "task:site:uptime"]);
});

const plan: TaskPlan = {
  id: "p1", task: "recipe:someone_leaving", title: "Someone is leaving", summary: "", changes: 3, report: false, expires: "",
  systems: [
    { system: "Staff", steps: [
      { id: "Staff/off", title: "Turn off the account", changes: true, optional: false, on: true, can_undo: false, items: [
        { id: "1", can_undo: false, preview: { target: "Jonas Berg", rows: [{ field: "Account", before: "On", has_before: true, after: "Off" }] } },
      ] },
      { id: "Staff/read", title: "Read the groups", changes: false, optional: false, on: true, can_undo: false, items: [] },
    ] },
    { system: "Helpdesk", steps: [
      { id: "Helpdesk/hand", title: "Give the tickets to someone", changes: true, optional: false, on: true, later: true, can_undo: false, items: [] },
      { id: "Helpdesk/del", title: "Delete the account", changes: true, optional: true, on: false, can_undo: false, items: [] },
    ] },
  ],
};

test("the table of changes and how many there are", () => {
  expect(changes(plan.systems)).toEqual([
    { system: "Staff", what: "Jonas Berg · Account", now: "On", after: "Off", problem: undefined },
    { system: "Helpdesk", what: "Give the tickets to someone", now: "", after: "Worked out when it runs" },
  ]);
  expect(count(plan)).toBe("3 changes in 2 systems");
  expect(count({ changes: 1, systems: [plan.systems![0]] })).toBe("1 change");
});

test("a task run becomes a weekly routine with the same inputs", () => {
  const form = { id: "recipe:someone_leaving", title: "Someone is leaving", inputs: [
    { key: "who", label: "Who", type: "person", pick: "person", required: true },
    { key: "note", label: "Note", type: "text", required: false },
    { key: "secret", label: "Password", type: "password", required: false },
  ] };
  const r = routineFrom(form, { who: { person: "p1", title: "Jonas Berg" }, note: "It's done", secret: "x" }, new Date(2026, 0, 5, 9, 30));
  expect(r.when).toEqual({ schedule: { every: "week", days: ["mon"], at: "09:00" } });
  expect(r.do).toEqual([{ task: { id: "recipe:someone_leaving", input: { who: "{'person': 'p1', 'title': 'Jonas Berg'}", note: "'It\\'s done'" } } }]);
  expect(r.ask_first).toBe(true);
});

test("a saved file holds every table as it was read, the lists a thing holds included", () => {
  const items = { label: "Items", columns: ["Name", "Sent"], rows: [['A "big" mug', "2026-01-05"]] };
  expect(csv([{ label: "Order", columns: ["", ""], rows: [["Number", "1001"]], parts: [items] }, { label: "Count", value: "2" }])).toBe(
    '"Order"\n"",""\n"Number","1001"\n\n"Items"\n"Name","Sent"\n"A ""big"" mug","2026-01-05"\n\n"Count"\n"2"',
  );
});

test("there is something to choose with several systems or an optional step", () => {
  const step = (optional: boolean) => ({ id: "s", title: "S", optional, on: true, changes: true });
  expect(choosing({ steps_by_system: [{ system: "Shop", steps: [step(false)] }] })).toBe(false);
  expect(choosing({ steps_by_system: [{ system: "Shop", steps: [step(true)] }] })).toBe(true);
  expect(choosing({ steps_by_system: [{ system: "Shop", steps: [step(false)] }, { system: "Staff", steps: [step(false)] }] })).toBe(true);
});

test("a run with a failed step shows as failed while other steps wait", () => {
  const run = { id: "r", task: "t", title: "T", summary: "", by: "You", by_kind: "you" as const, systems: null, can_undo: false };
  expect(runState({ ...run, state: "waiting", failed: true })).toBe("failed");
  expect(runState({ ...run, state: "waiting" })).toBe("waiting");
});
