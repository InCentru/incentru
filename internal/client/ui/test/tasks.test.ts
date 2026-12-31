// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { Customer, TaskPlan, TaskShown, TaskSummary, TaskSystemView } from "../src/lib/types";
import { local } from "../src/lib/when";
import { already, changes, csv, perSystem, split } from "../src/places/changes";
import { choosing, clientOf, count, failedFirst, foundAfter, groups, lacking, made, nowFirst, once, permanent, reportClient, routineFrom, routineSystems, runState, runWords, stepSystems, systemOn, systemState, undoable } from "../src/places/tasks";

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

test("a kind of work outside the usual groups takes its title from the words", () => {
  const jobs = [{ ...task("send", "delivery", ["Warehouse"]), family_title: "Deliveries" }];
  expect(groups(jobs).map((g) => [g.key, g.title])).toEqual([["delivery", "Deliveries"]]);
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
        { id: "1", can_undo: false, preview: { does: "Turn off Jonas Berg’s account", target: "Jonas Berg", rows: [{ field: "Account", before: "On", has_before: true, after: "Off" }] } },
      ] },
      { id: "Staff/read", title: "Read the groups", changes: false, optional: false, on: true, can_undo: false, items: [] },
    ] },
    { system: "Helpdesk", steps: [
      { id: "Helpdesk/hand", title: "Give the tickets to someone", changes: true, optional: false, on: true, later: true, can_undo: false, items: [] },
      { id: "Helpdesk/del", title: "Delete the account", changes: true, optional: true, on: false, can_undo: false, items: [] },
    ] },
  ],
};

test("one row for each change and how many there are", () => {
  expect(changes(plan.systems)).toEqual([
    { system: "Staff", does: "Turn off Jonas Berg’s account", rows: [{ field: "Account", before: "On", has_before: true, after: "Off" }], problem: undefined, same: undefined },
    { system: "Helpdesk", does: "Give the tickets to someone", rows: [], note: "Worked out when it runs" },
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

test("a run says when its next step runs while one waits", () => {
  const wait = (due: string) => ({ id: "s", title: "S", optional: false, on: true, changes: true, can_undo: false, state: "waiting",
    items: [{ id: "s", state: "waiting", due, can_undo: false }] });
  const systems = [{ system: "Chat", steps: [wait("2027-01-05T14:30:00Z")] }, { system: "Staff", steps: [wait("2027-01-03T14:30:00Z")] }];
  const run = { id: "r", task: "t", title: "T", summary: "", by: "You", by_kind: "you" as const, systems, can_undo: false, state: "waiting" };
  const first = "A step runs " + local("2027-01-03T14:30:00Z");
  expect(runWords(run)).toBe(first);
  expect(runWords({ ...run, failed: true })).toBe("Failed · " + first);
  expect(runWords({ ...run, state: "done", systems: null })).toBe("Done");
});

const names = Array.from({ length: 100 }, (_, i) => `site-${i + 1}`);

test("with many systems, each task is one row", () => {
  const list = [
    { ...task("every:website:up", "website", names), several: true },
    ...names.map((n) => ({ ...task(`task:${n}:up`, "website", [n]), every: "every:website:up", same: "website:up" })),
    ...names.map((n) => ({ ...task(`task:${n}:refund`, "shop", [n], true), title: "Refund an order", same: "shop:refund" })),
    { ...task("task:a:pay", "shop", ["a"], true), same: "pay:pay" }, { ...task("task:b:pay", "shop", ["b"], true), same: "pay:pay" },
  ];
  const [web, shop] = groups(list);
  expect(web.tasks).toEqual([{ id: "every:website:up", title: "every:website:up", line: "100 systems" }]);
  expect(shop.tasks.map((k) => [k.title, k.line, k.on?.length])).toEqual([
    ["Refund an order", "100 systems · Waits for your OK", 100], ["task:a:pay", "a · Waits for your OK", undefined], ["task:b:pay", "b · Waits for your OK", undefined]]);
  expect(shop.tasks[0].on![6]).toEqual({ id: "task:site-7:refund", system: "site-7" });
  // A system's own page keeps its own tasks, and one system left of several needs no task for many.
  expect(groups(list, "site-7").flatMap((g) => g.tasks.map((k) => k.id))).toEqual(["task:site-7:up", "task:site-7:refund"]);
  expect(once([{ ...list[0], systems: ["site-1"] }, list[1]]).map((k) => k.id)).toEqual(["task:site-1:up"]);
});

test("many changes are one line for each system, with problems first", () => {
  const row = (system: string, does: string, problem?: string) => ({ system, does, rows: [], problem });
  const rows = perSystem([row("a", "Plugin"), row("a", "Theme"), row("b", "Plugin"), row("c", "Plugin", "No room left")]);
  expect(rows.map((r) => [r.system, r.does, r.problem])).toEqual([
    ["c", "Plugin", "No room left"], ["a", "Plugin · Theme", undefined], ["b", "Plugin", undefined]]);
  expect(perSystem(["1", "2", "3", "4", "5"].map((n) => row("a", n)))[0].does).toBe("1 · 2 · 3 · and 2 more");
});

test("only a value that was read shows as now and after, and what already is so is not counted", () => {
  const read = { field: "Account", before: "locked", has_before: true, after: "unlocked" };
  const kept = { field: "Role", before: "agent", has_before: true, after: "agent" };
  expect(split([read, kept, { field: "User id", after: "Felix Novak" }])).toEqual({ read: [read], sent: [kept, { field: "User id", after: "Felix Novak" }] });
  expect(split([{ field: "Reason", has_before: true, before: "", after: "" }])).toEqual({ read: [], sent: [] });
  const item = { id: "1", can_undo: false, same: true, preview: { does: "Unlock Jonas Berg’s account", rows: [{ field: "Account", before: "not locked", has_before: true, after: "not locked" }] } };
  const systems = [{ system: "Staff", steps: [{ id: "Staff/u", title: "Unlock", changes: true, optional: false, on: true, undo: "no", can_undo: false, items: [item] }] }];
  const [row] = changes(systems);
  expect([row.same, already(row)]).toEqual([true, "Account: not locked"]);
  expect(permanent(systems)).toBe(false);
});

test("a step about something that was not picked does not run", () => {
  expect(lacking({ needs: ["device"] }, () => false)).toBe(true);
  expect(lacking({ needs: ["device"] }, (k) => k === "device")).toBe(false);
  expect(lacking({}, () => false)).toBe(false);
});

test("a system of a run is as its worst step, and the failed ones come first", () => {
  const sys = (system: string, ...states: string[]): TaskSystemView => ({ system, steps: states.map((state, i) => ({
    id: `${system}/${i}`, title: "x", changes: true, optional: false, on: true, can_undo: false, state, items: [{ id: `${system}/${i}`, state, can_undo: false }] })) });
  const list = [sys("a", "done", "done"), sys("b", "done", "failed"), sys("c", "read", "waiting")];
  expect(list.map(systemState)).toEqual(["done", "failed", "waiting"]);
  expect(failedFirst(list).map((s) => s.system)).toEqual(["b", "a", "c"]);
});

test("a system is partly undone while a change of its stays", () => {
  const step = (state: string, more: { changes?: boolean; unchanged?: boolean } = {}) => ({
    id: state, title: "x", changes: more.changes ?? true, optional: false, on: true, can_undo: false, state,
    items: [{ id: state, state, can_undo: state === "done" && !more.unchanged, unchanged: more.unchanged }] });
  const sys = (...steps: ReturnType<typeof step>[]): TaskSystemView => ({ system: "devices", steps });
  expect(systemState(sys(step("undone"), step("done")))).toBe("partly");
  expect(systemState(sys(step("undone"), step("done", { unchanged: true })))).toBe("undone");
  expect(systemState(sys(step("undone"), step("read", { changes: false })))).toBe("undone");
  expect(systemState(sys(step("done"), step("done")))).toBe("done");
  const run = { id: "r", task: "t", title: "T", state: "done", summary: "", by: "You", by_kind: "you" as const, can_undo: true };
  expect(runState({ ...run, systems: [sys(step("done")), sys(step("undone"))] })).toBe("partly");
  expect(runState({ ...run, systems: [sys(step("done")), sys(step("done"))] })).toBe("done");
  expect(runState({ ...run, state: "undone", systems: [sys(step("undone"))] })).toBe("undone");
  const systems = [sys(step("done"), step("undone")), sys(step("done"), step("done", { unchanged: true }), step("skipped"), step("done", { changes: false }))];
  expect(made({ ...run, systems })).toBe(2);
  expect(undoable({ ...run, systems: systems.slice(0, 1) })).toBe(1);
});

test("ticking just the systems of a client is choosing the client", () => {
  const clients: Customer[] = [{ id: "k1", name: "Example Org", emails: [], systems: [] }, { id: "k2", name: "Example Shop", emails: [], systems: [] }];
  const of = (s: string) => ({ a: "k1", b: "k1", c: "k2" })[s];
  expect(clientOf(["b", "a"], ["a", "b", "c", "d"], clients, of)).toBe("k1");
  expect(clientOf(["a"], ["a", "b", "c"], clients, of)).toBe("");
  expect(clientOf(["a", "b", "c"], ["a", "b", "c"], clients, of)).toBe("");
  const r = routineFrom({ id: "every:website:up", title: "Up", inputs: [] }, {}, new Date(2026, 0, 5, 9), {}, ["client:k1"]);
  expect(r.do[0].task).toEqual({ id: "every:website:up", input: {}, systems: ["client:k1"] });
});

test("a routine keeps the systems that were ticked", () => {
  const sys = (system: string, stage?: string) => ({ system, connector: "shop", steps: [], ...(stage ? { stage, stage_title: stage } : {}) });
  const ready = { id: "recipe:someone_leaving", steps_by_system: [sys("A"), sys("B")] };
  expect(routineSystems(ready, { A: true, B: false })).toEqual(["A"]);
  expect(routineSystems(ready, { A: true, B: true })).toEqual([]);
  expect(routineSystems(ready, { A: true, B: false }, "k1")).toEqual(["client:k1"]);
  expect(routineSystems({ ...ready, choose: true }, { A: true, B: true })).toEqual(["A", "B"]);

  const own = { id: "own:tidy", steps_by_system: [sys("A", "find"), sys("B", "find"), sys("A", "tell"), sys("B", "tell"), sys("A", "last")] };
  const all = { "A@find": true, "B@find": true, "A@tell": true, "B@tell": true, "A@last": true };
  expect(routineSystems(own, all)).toEqual([]);
  expect(routineSystems(own, { ...all, "B@find": false })).toEqual(["A@find"]);
  expect(routineSystems(own, { ...all, "A@tell": false, "B@tell": false })).toEqual(["@tell"]);

  // The routine's page reads them back as they were chosen.
  const on = (systems?: string[]) => own.steps_by_system.filter((s) => systemOn(systems, own, s)).map((s) => `${s.system}@${s.stage}`);
  expect(on()).toEqual(Object.keys(all));
  expect(on(["A@find"])).toEqual(["A@find", "A@tell", "B@tell", "A@last"]);
  expect(on(["@tell"])).toEqual(["A@find", "B@find", "A@last"]);
  expect(on(["B"])).toEqual(["B@find", "B@tell"]);
  expect(stepSystems(own, (s) => systemOn(["B"], own, s))).toEqual(["B@find", "B@tell", "@last"]);
});

test("a client's report is never about another client's systems", () => {
  const theirs = new Set(["a", "b"]);
  expect(reportClient(["a", "b"], ["a", "b", "c"], "k1", "k1", theirs)).toBe("k1");
  expect(reportClient(["c"], ["c"], "", "k1", theirs)).toBe("k1");
  expect(reportClient(["c", "d"], ["c", "d"], "", "k1", theirs)).toBe("k1");
  expect(reportClient(["a", "c"], ["a", "b", "c"], "", "k1", theirs)).toBe("");
  expect(reportClient(["c"], ["c"], "", "", null)).toBe("");
});

test("after a change, what the run looked up before it is not shown as how things are now", () => {
  const step = (changes: boolean, skipped = false) => ({ id: "s", title: "s", changes, skipped, optional: false, on: true, items: [], can_undo: false });
  const results = [{ label: "The order", fields: [], rows: [], count: 1 }] as unknown as TaskShown[];
  const run = (...steps: ReturnType<typeof step>[]) => ({ systems: [{ system: "Example Shop", steps }] as TaskSystemView[], results });
  expect(foundAfter(run(step(false), step(true)))).toEqual([]);
  expect(foundAfter(run(step(false)))).toBe(results);
  expect(foundAfter(run(step(false), step(true, true)))).toBe(results);
  expect(foundAfter({ systems: null })).toEqual([]);
});
