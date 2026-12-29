// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { addStep, askFacts, blank, goThrough, items, lists, missing, move, remove, sources, suiting, toModel, toTask } from "../src/lib/owntask";
import type { OwnTask, OwnTaskLook, TaskForm, TaskInput } from "../src/lib/types";
import { app } from "../src/lib/store.svelte";
import OpenTask from "../src/places/OpenTask.svelte";
import OwnTaskPage from "../src/places/OwnTask.svelte";
import ApprovalPage from "../src/places/Approval.svelte";
import TasksPage from "../src/places/Tasks.svelte";
import { choosing, chosen, groups, needed, stages } from "../src/places/tasks";

const input = (key: string, more: Partial<TaskInput> = {}): TaskInput => ({ key, label: key, type: "text", required: false, ...more });
const form = (id: string, system: string, inputs: TaskInput[], more: Partial<TaskForm> = {}): TaskForm => ({
  id, title: id, systems: [system], changes: true, report: false, steps: 1, inputs, can_schedule: true,
  steps_by_system: [{ system, steps: [{ id: `${system}/run`, title: id, optional: false, on: true, changes: true }] }], ...more,
});
const who = input("who", { type: "person", pick: "person", required: true });
const FORMS: Record<string, TaskForm> = {
  "action:Shop:list": form("action:Shop:list", "Shop", [input("status")], {
    title: "List orders", changes: false,
    outputs: [{ path: "orders.id", label: "Orders · Number", many: true }, { path: "orders.email", label: "Orders · Email", many: true }],
  }),
  "action:Shop:note": form("action:Shop:note", "Shop", [input("id", { required: true }), input("count", { type: "number" }), input("to", { type: "list" })], { title: "Add a note" }),
  "action:Shop:off": form("action:Shop:off", "Shop", [who], { title: "Turn off" }),
  "action:Desk:off": form("action:Desk:off", "Desk", [who], { title: "Close" }),
  "task:Desk:tidy": form("task:Desk:tidy", "Desk", [], {
    title: "Tidy up",
    steps_by_system: [{ system: "Desk", steps: [{ id: "Desk/tell", title: "Tell", optional: true, on: true, changes: true }, { id: "Desk/admin", title: "Admin", optional: true, on: false, admin: true, changes: true }] }],
  }),
};

test("a task goes through the editor unchanged", () => {
  const own: OwnTask = {
    id: "a", forms: ["action:Shop:list", "action:Shop:note", "action:Desk:off", "task:Desk:tidy", "action:Gone:x"],
    task: {
      name: "Friday", systems: { shop: { integration: "shop", id: "1", name: "Shop" }, desk: { integration: "desk", name: "Desk" }, gone: { integration: "gone", id: "9" } },
      inputs: [{ key: "status", label: "Which?", type: "text", required: true, default: "open" }, { key: "x", label: "X", type: "text" }],
      steps: [
        { key: "find", system: "shop", action: "list", input: { status: { ask: "status" } } },
        { key: "note", system: "shop", action: "note", optional: true, input: { id: { from: { step: "find", value: "orders.id" } }, count: { always: 3 }, to: { always: ["a", "b"] } } },
        { key: "off", system: "desk", action: "off", input: { who: { always: { person: "mei@example.org", title: "Mei Chen", accounts: ["5"] } } } },
        { key: "tidy", system: "desk", task: "tidy", off: true, choices: { "desk/tell": false } },
        { key: "old", system: "gone", action: "x", input: { y: { ask: "x" } } },
      ],
    },
  };
  const m = toModel(own, FORMS);
  expect(m.steps[1].details.to).toEqual({ kind: "always", value: "a\nb" });
  expect(m.steps[2].details.who).toMatchObject({ kind: "always", value: { kind: "person", id: "mei@example.org", title: "Mei Chen" } });
  const back = toTask(m);
  expect({ ...back, systems: undefined }).toEqual({ ...own.task, systems: undefined });
  expect(back.systems).toEqual({ shop: { integration: "shop", name: "Shop" }, desk: { integration: "desk", name: "Desk" }, gone: { integration: "gone", id: "9" } });
  expect(missing(m)).toEqual({ what: "gone", step: 5 });
});

test("a new step asks for what it must have, and for the same person once", () => {
  const m = blank();
  addStep(m, FORMS["action:Shop:off"]);
  addStep(m, FORMS["action:Desk:off"]);
  m.name = "Bye";
  expect(m.questions).toHaveLength(1);
  expect(missing(m)).toBeUndefined();
  expect(toTask(m)).toMatchObject({
    systems: { s1: { name: "Shop" }, s2: { name: "Desk" } }, inputs: [{ key: "q1", type: "person", required: true }],
    steps: [{ system: "s1", action: "off", input: { who: { ask: "q1" } } }, { system: "s2", action: "off", input: { who: { ask: "q1" } } }],
  });
  expect(suiting(m, 1, who).map((q) => q.key)).toEqual(["q1"]);
  remove(m, 0);
  remove(m, 0);
  expect(missing(m)).toEqual({ what: "steps" });
});

test("only a person's email address goes from one system to another", () => {
  const m = blank();
  addStep(m, FORMS["action:Shop:list"]);
  addStep(m, FORMS["action:Desk:off"]);
  addStep(m, FORMS["action:Shop:off"]);
  expect(sources(m, 1, who).map((s) => s.output.path)).toEqual(["orders.email"]);
  expect(sources(m, 2, who).map((s) => s.output.path)).toEqual(["orders.id", "orders.email"]);
  expect(sources(m, 1, input("id")).map((s) => s.output.path)).toEqual(["orders.id", "orders.email"]);
  expect(sources(m, 1, input("when", { type: "period" }))).toEqual([]);
});

test("a step moved before the one it takes a value from has to be told again", () => {
  const m = blank();
  m.name = "x";
  addStep(m, FORMS["action:Shop:list"]);
  addStep(m, FORMS["action:Shop:note"]);
  m.steps[1].details.id = { kind: "from", step: "s1", value: "orders.id", all: false };
  expect(missing(m)).toBeUndefined();
  expect(move(m, 1, -1)).toEqual([{ step: "Add a note", label: "id" }]);
  expect(m.steps[0].details.id).toEqual({ kind: "from", step: "", value: "", all: false });
  expect(missing(m)).toEqual({ what: "detail", step: 1, label: "id" });
  expect(move(m, 0, -1)).toEqual([]);
});

const LIST = form("action:Shop:list", "Shop", [input("since")], { title: "List orders", changes: false, outputs: [
  { path: "total", label: "Total" },
  { path: "orders.id", label: "Orders · Number", many: true, list: "orders", list_label: "Orders", field: "id" },
  { path: "orders.state", label: "Orders · State", many: true, list: "orders", list_label: "Orders", field: "state" }] });

test("a step for each thing in a list goes through the editor unchanged", () => {
  const own: OwnTask = {
    id: "a", forms: ["action:Shop:list", "action:Shop:note"],
    task: { name: "Old orders", systems: { s: { integration: "shop", name: "Shop" } }, steps: [
      { key: "find", system: "s", action: "list", input: { since: { days_ago: 30 } } },
      { key: "note", system: "s", action: "note", input: { id: { item: "id" } }, each: { step: "find", list: "orders", where: [
        { field: "state", is: "is", value: ["open", "held"] }, { field: "state", is: "not_empty" }, { field: "id", is: "more_than", value: 1.5 }, { field: "id", is: "is", value: 7 }] } },
    ] },
  };
  const m = toModel(own, { ...FORMS, "action:Shop:list": LIST });
  expect(m.steps[1].each!.where.map((w) => w.values)).toEqual(["open\nheld", "", "1.5", "7"]);
  expect(toTask(m)).toEqual(own.task);
  expect(missing(m)).toBeUndefined();
  // What the person types is kept as text, or as the number the condition asks for.
  Object.assign(m.steps[1].each!.where[0], { values: "closed\n" });
  Object.assign(m.steps[1].each!.where[2], { values: "2,5" });
  expect(toTask(m).steps[1].each!.where!.slice(0, 3).map((w) => w.value)).toEqual(["closed", undefined, 2.5]);
  m.steps[1].each!.where[2].values = "many";
  expect(missing(m)).toEqual({ what: "where", step: 2 });
});

test("a step is made to go through a list, and told again when the list moves", () => {
  const m = blank();
  m.name = "x";
  addStep(m, LIST);
  addStep(m, FORMS["action:Shop:note"]);
  addStep(m, FORMS["action:Shop:off"]);
  expect(lists(m, 1).map((l) => [l.step, l.label, l.fields.map((f) => f.label)])).toEqual([["s1", "Orders", ["Number", "State"]]]);
  goThrough(m, 1, lists(m, 1)[0]);
  expect(missing(m)).toEqual({ what: "item", step: 2 });
  expect(items(m, 1, input("id")).map((f) => f.field)).toEqual(["id", "state"]);
  m.steps[1].details.id = { kind: "item", field: "id" };
  expect(missing(m)).toBeUndefined();
  expect(lists(m, 2).map((l) => l.step)).toEqual(["s1"]); // a step that goes through a list gives none
  expect(move(m, 0, 1)).toEqual([{ step: "Add a note", label: "" }]);
  expect(missing(m)).toEqual({ what: "each", step: 1 });
  goThrough(m, 0);
  expect(m.steps[0].each).toBeUndefined();
  expect(m.steps[0].details.id).toBeUndefined();
});

test("a person's own tasks come first, and their steps are chosen one by one", () => {
  const g = groups([{ ...FORMS["action:Shop:off"], family: "shop" }, { ...FORMS["action:Shop:list"], id: "own:a", own: true, problem: "Step 1: gone." }]);
  expect(g.map((x) => [x.key, x.tasks[0].line])).toEqual([["own", "Step 1: gone."], ["shop", "Shop · Waits for your OK"]]);
  const sys = (stage: string, system: string, optional = false) => ({ system, steps: [], stage, stage_title: stage, stage_optional: optional });
  const f = { steps_by_system: [sys("a", "Shop"), sys("b", "Shop"), sys("b", "Desk")] };
  expect(stages(f).map((s) => [s.key, s.systems.length])).toEqual([["a", 1], ["b", 2]]);
  expect(choosing({ steps_by_system: [sys("a", "Shop"), sys("b", "Shop")] })).toBe(false);
  expect(choosing(f)).toBe(true);
  const page = input("page", { required: true, stages: ["b", "c"] });
  expect(needed(page, { "@b": false, "@c": true })).toBe(true);
  expect(needed(page, { "@b": false, "@c": false })).toBe(false);
  expect(chosen({ steps_by_system: [sys("a", "Shop"), { ...sys("b", "Shop", true), stage_on: true }, { ...sys("c", "Shop", true), stage_on: true }] }, { "@b": false, "@c": true })).toEqual({ "@b": false });
});

const asked: { path: string; body?: unknown }[] = [];
function client(answers: Record<string, unknown>) {
  asked.length = 0;
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push({ path: `${init?.method || "GET"} ${path}`, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const body = answers[decodeURIComponent(path.split("?")[0])];
    return body === undefined ? new Response('{"error":"Not here."}', { status: 404 }) : new Response(JSON.stringify(body));
  });
}
const settle = async () => {
  for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 5));
  flushSync();
};
let page: object | undefined;
afterEach(() => {
  if (page) unmount(page);
  page = undefined;
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});
const button = (name: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === name);

const look: OwnTaskLook = {
  task: { name: "Close old orders", systems: { s: { integration: "shop" } }, steps: [{ key: "a", system: "s", action: "note" }] },
  systems: [{ key: "s", integration: "shop", name: "Example Shop", chosen: "", choices: ["North", "South"] }],
  questions: [{ label: "Which order?", type: "text", required: true }],
  steps: [{ title: "Add a note", known: true, systems: ["North"], changes: true, details: [
    { label: "Order", kind: "ask", says: "Which order?" }, { label: "Text", kind: "always", says: "Closed" }] }],
  problem: "Choose which Example Shop to use.",
};

test("opening a file shows all it holds, and adds it only when asked", async () => {
  client({ "/api/own-tasks/open": look, "/api/own-tasks": { id: "t1", task: look.task, forms: [] } });
  page = mount(OpenTask, { target: document.body });
  const field = document.querySelector<HTMLInputElement>("#file")!;
  Object.defineProperty(field, "files", { value: [new File(['{"name":"x"}'], "x.json")] });
  field.dispatchEvent(new Event("change", { bubbles: true }));
  await settle();
  const text = document.body.textContent!;
  for (const s of ["Close old orders", "Add a note", "Makes a change", "Closed", "Your answer to “Which order?”", "Choose which Example Shop to use."]) expect(text).toContain(s);
  expect(button("Add this task")!.disabled).toBe(true);
  expect(asked.map((a) => a.path)).toEqual(["POST /api/own-tasks/open"]);
  const pick = document.querySelector<HTMLSelectElement>("#sys-s")!;
  client({ "/api/own-tasks/open": { ...look, problem: undefined }, "/api/own-tasks": { id: "t1", task: look.task, forms: [] } });
  pick.value = "South";
  pick.dispatchEvent(new Event("change", { bubbles: true }));
  await settle();
  expect(asked[0].body).toMatchObject({ systems: { s: "South" } });
  button("Add this task")!.click();
  await settle();
  expect(asked.at(-1)!.path).toBe("POST /api/own-tasks");
  expect(location.hash).toBe("#task/own%3At1");
});

const worksOut: OwnTaskLook = {
  ...look, problem: undefined, questions: [], systems: [], task: { version: 2, name: "Greet", steps: [] },
  steps: [
    { title: "Sort a list", known: true, systems: [], changes: false, list: ["From “List orders”", "By Number"], details: [] },
    { title: "Add a note", known: true, systems: ["South"], changes: true, if: ["Only when Login is ana"],
      details: [{ label: "Text", kind: "text", says: "Hello «Login»" }, { label: "Number", kind: "formula", says: "upper(steps.a.id)" }] },
  ],
};
async function openFile() {
  page = mount(OpenTask, { target: document.body });
  const field = document.querySelector<HTMLInputElement>("#file")!;
  Object.defineProperty(field, "files", { value: [new File(['{"name":"x"}'], "x.json")] });
  field.dispatchEvent(new Event("change", { bubbles: true }));
  await settle();
}

test("a task that works things out is tried before it is added, and never by itself", async () => {
  client({ "/api/own-tasks/open": worksOut, "/api/own-tasks/sample": { steps: [{ values: [], note: "Nothing came." }, { values: [{ label: "Text", value: "Hello ana" }] }] } });
  await openFile();
  for (const s of ["By Number", "Only when Login is ana", "Hello «Login»", "upper(steps.a.id)"]) expect(document.body.textContent).toContain(s);
  expect(asked.map((a) => a.path)).toEqual(["POST /api/own-tasks/open"]);
  expect(button("Add this task")).toBeUndefined();
  button("Try it on the first one")!.click();
  await settle();
  for (const s of ["Hello ana", "Nothing came."]) expect(document.body.textContent).toContain(s);
  expect(button("Add this task")!.disabled).toBe(false);
});

test("a task that asks something can be added without trying it", async () => {
  client({ "/api/own-tasks/open": { ...worksOut, questions: [{ label: "Who?", type: "text", required: true }] } });
  await openFile();
  button("Try it on the first one")!.click();
  await settle();
  expect(asked).toHaveLength(1);
  expect(document.body.textContent).toContain("It asks you something first");
  expect(button("Add this task")).toBeDefined();
});

test("a task that works things out keeps its steps when its name changes", async () => {
  const task = { ...worksOut.task, steps: [{ key: "a", system: "s", action: "x", input: { y: { text: "Hello {today}" } } }] } as OwnTask["task"];
  client({ "/api/own-tasks/t1": { id: "t1", task, forms: ["action:South:x"], look: worksOut }, "/api/own-tasks": { id: "t1", task, forms: [] } });
  app.route = { name: "own-task", arg: "t1", hash: "#own-task/t1" };
  page = mount(OwnTaskPage, { target: document.body });
  await settle();
  expect(document.body.textContent).toContain("Hello «Login»");
  expect(button("Add a step")).toBeUndefined();
  expect(button("Save")!.disabled).toBe(true);
  const name = document.querySelector<HTMLInputElement>("#name")!;
  name.value = "Greet all";
  name.dispatchEvent(new Event("input", { bubbles: true }));
  await settle();
  button("Save")!.click();
  await settle();
  expect(asked.at(-1)!.body).toMatchObject({ id: "t1", task: { ...task, name: "Greet all" } });
});

test("saving to a file shows what it holds and what became a question", async () => {
  Element.prototype.scrollIntoView = () => {}; // jsdom has none
  const own: OwnTask = { id: "t1", forms: ["action:Shop:off"], task: { name: "Bye", systems: { s: { integration: "shop", name: "Shop" } },
    steps: [{ key: "a", system: "s", action: "off", input: { who: { always: { person: "mei@example.org", title: "Mei Chen" } } } }] } };
  client({ "/api/own-tasks/t1": own, "/api/tasks/action:Shop:off": FORMS["action:Shop:off"],
    "/api/own-tasks/t1/share": { name: "bye.json", text: "{}", look, asked: ["Who"] } });
  app.route = { name: "own-task", arg: "t1", hash: "#own-task/t1" };
  page = mount(OwnTaskPage, { target: document.body });
  await settle();
  expect(document.body.textContent).toContain("Mei Chen");
  expect(button("Save")!.disabled).toBe(true);
  button("Save to a file")!.click();
  await settle();
  expect(document.body.textContent).toContain("whoever opens the file is asked for them: Who.");
  expect(button("Save the file")).toBeDefined();
});

test("a job an AI tool wrote can be saved from the list, or turned down", async () => {
  const own: OwnTask = { id: "", forms: ["action:Shop:list"], task: { name: "Orders this week", systems: { s: { integration: "shop", name: "Shop" } }, steps: [{ key: "a", system: "s", action: "list" }] } };
  const listed = { id: "written:w1", title: "Orders this week", systems: ["Shop"], changes: false, report: true, steps: 1, written: true, ai_tool: "Example AI", time: "2026-05-01T10:00:00Z" };
  client({ "/api/written-tasks": [listed, { ...listed, id: "written:w2", title: "Another" }], "/api/tasks": [], "/api/written-tasks/w2": {},
    "/api/written-tasks/w1": own, "/api/tasks/action:Shop:list": LIST, "/api/own-tasks": { ...own, id: "t9" } });
  app.route = { name: "tasks", arg: null, hash: "#tasks" };
  page = mount(TasksPage, { target: document.body });
  await settle();
  expect(document.body.textContent).toContain("Orders this week");
  expect(document.querySelector('a[href="#own-task/written%3Aw1"]')).not.toBeNull();
  document.querySelector<HTMLButtonElement>('button[aria-label="No thanks to Another"]')!.click();
  await settle();
  expect(asked.at(-1)!.path).toBe("DELETE /api/written-tasks/w2");
  expect(document.body.textContent).not.toContain("Another");
  unmount(page);
  app.route = { name: "own-task", arg: "written:w1", hash: "#own-task/written%3Aw1" };
  page = mount(OwnTaskPage, { target: document.body });
  await settle();
  button("Save")!.click();
  await settle();
  expect(asked.at(-1)).toMatchObject({ path: "POST /api/own-tasks", body: { id: "", written: "w1", task: { name: "Orders this week" } } });
  expect(location.hash).toBe("#task/own%3At9");
});

test("the approval of a job shows all of it", async () => {
  const each = { ...look, steps: [{ ...look.steps[0], each: ["For each one from “List orders” in North", "Only when State is “open”"] }] };
  client({ "/api/approvals/c1": { id: "c1", state: "pending", input: "{}", input_ai: "{}", filled: 0, values_kept: true, connection: "", tool: "run_task", requested: "2026-05-01T10:00:00Z", expires: "2026-05-01T10:10:00Z", written: { id: "w1", look: each } } });
  app.route = { name: "approvals", arg: "c1", hash: "#approvals/c1" };
  page = mount(ApprovalPage, { target: document.body });
  await settle();
  expect(document.body.textContent).toContain("Only when State is “open”");
  expect(document.querySelector('a[href="#own-task/written%3Aw1"]')).not.toBeNull();
});

test("using a fact makes the step that gives it ask for it", () => {
  const search: TaskForm = {
    ...form("action:dir:search", "dir", [input("facts", { type: "list", options: [{ value: "last_sign_in", label: "Last sign-in" }, { value: "turned_off", label: "Turned off" }] })]),
    outputs: [
      { path: "rows.last_sign_in", label: "Rows · Last sign-in", many: true, list: "rows", list_label: "Rows", field: "last_sign_in", fact: "facts" },
      { path: "rows.turned_off", label: "Rows · Turned off", many: true, list: "rows", list_label: "Rows", field: "turned_off", fact: "facts", yes_no: true },
      { path: "rows.dn", label: "Rows · Dn", many: true, list: "rows", list_label: "Rows", field: "dn" },
    ],
  };
  const m = blank();
  addStep(m, search);
  addStep(m, form("action:dir:disable", "dir", [input("dn", { required: true })]));
  const list = lists(m, 1)[0];
  expect(list.fields.map((f) => [f.label, !!f.yesNo])).toEqual([["Last sign-in", false], ["Turned off", true], ["Dn", false]]);
  goThrough(m, 1, list);
  m.steps[1].details.dn = { kind: "item", field: "dn" };
  askFacts(m);
  expect(m.steps[0].details.facts).toBeUndefined();
  m.steps[1].each!.where = [{ field: "last_sign_in", is: "older_than_days", values: "180" }, { field: "turned_off", is: "is", values: "no" }];
  askFacts(m);
  askFacts(m);
  expect(m.steps[0].details.facts).toEqual({ kind: "always", value: ["last_sign_in", "turned_off"] });
  expect(toTask({ ...m, name: "Unused" }).steps[0].input).toEqual({ facts: { always: ["last_sign_in", "turned_off"] } });
});
