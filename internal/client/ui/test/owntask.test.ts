// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { setSteps, takeMade } from "../src/lib/draft";
import { PANE } from "../src/lib/editing.svelte";
import type { OwnTask, OwnTaskDraft, OwnTaskFile, OwnTaskLook, TaskForm, TaskInput } from "../src/lib/types";
import { app } from "../src/lib/store.svelte";
import OpenTask from "../src/places/OpenTask.svelte";
import OwnTaskPage from "../src/places/OwnTask.svelte";
import Ask from "../src/parts/Ask.svelte";
import TaskFlow from "../src/places/TaskFlow.svelte";
import ReadyRoutines from "../src/parts/ReadyRoutines.svelte";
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

const LIST = form("action:Shop:list", "Shop", [input("since")], { title: "List orders", changes: false, outputs: [
  { path: "total", label: "Total" },
  { path: "orders.id", label: "Orders · Number", many: true, list: "orders", list_label: "Orders", field: "id" },
  { path: "orders.state", label: "Orders · State", many: true, list: "orders", list_label: "Orders", field: "state" }] });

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
  vi.useRealTimers();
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

test("a ready-made task opens in words and starts a copy without saving", async () => {
  const id = "recipe:orders";
  app.route = { name: "task", arg: id, hash: "#task/" + id };
  client({ "/api/tasks/recipe:orders": form(id, "North", [who]), "/api/ready-tasks/orders": look, "/api/routines/ready": [] });
  page = mount(TaskFlow, { target: document.body });
  await settle();
  button("How it works")!.click();
  await settle();
  expect(document.body.textContent).toContain("Add a note");
  button("Make it mine")!.click();
  expect(takeMade()?.task).toEqual(look.task);
  expect(asked.some((x) => x.path === "POST /api/own-tasks")).toBe(false);
});

test("ready-made routines that fit come in order of use and coverage", async () => {
  const one = (name: string, coverage: number, on = false, available = true) => ({ name, key: name, coverage, on, available });
  client({ "/api/routines/ready": [one("Small", 1), one("Missing", 3, false, false), one("Wide", 4), one("On", 2, true)], "/api/connections": [] });
  page = mount(ReadyRoutines, { target: document.body });
  await settle();
  expect([...document.querySelectorAll("li strong")].map((e) => e.textContent)).toEqual(["On", "Wide", "Small"]);
});

test.each([true, false])("a task's suggested routine keeps its answers and the choice to ask first (%s)", async (ask) => {
  const suggested = { name: "Send orders", when: { schedule: { every: "week" } }, do: [{ task: { id: "own:orders" } }, { tell: { email: true, to: ["input.to"] } }] };
  const offer = { key: "orders", name: suggested.name, when: "Weekly", description: "", on: false, available: true, suggested,
    inputs: [{ key: "to", label: "Send to", type: "emails", required: true }] };
  client({ "/api/routines": { id: "weekly" }, "/api/connections": [] });
  page = mount(ReadyRoutines, { target: document.body, props: { suggestions: [offer] } });
  button("Turn on")!.click();
  await settle();
  expect(button("Turn it on")!.disabled).toBe(true);
  type(document.querySelector<HTMLInputElement>("#ready-to")!, "one@example.org, two@example.org");
  if (!ask) document.querySelector<HTMLButtonElement>('[role="switch"]')!.click();
  await settle();
  button("Turn it on")!.click();
  await settle();
  expect(asked.find((x) => x.path === "POST /api/routines")?.body).toEqual({ routine: {
    ...suggested, ask_first: ask, inputs: { to: ["one@example.org", "two@example.org"] },
  } });
});

test("a suggested routine that nothing here can start says so and has no switch", async () => {
  const suggested = { name: "Leavers", when: { change: { watch: "person_leaving" } }, do: [{ task: { id: "own:leave" } }] };
  client({ "/api/connections": [] });
  page = mount(ReadyRoutines, { target: document.body, props: { suggestions: [{ key: "leave", name: "Leavers", when: "", description: "", on: false, available: false, needs: "Nothing here can start it.", suggested }] } });
  await settle();
  expect(document.body.textContent).toContain("Nothing here can start it.");
  expect(button("Turn on")).toBeFalsy();
});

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

const NOTHING: OwnTaskDraft = { problems: [], steps: {}, tables: {} };
const type = (e: HTMLInputElement | HTMLTextAreaElement, value: string) => {
  e.value = value;
  e.dispatchEvent(new Event("input", { bubbles: true }));
};
const key = (e: Element, name: string, more: KeyboardEventInit = {}) => e.dispatchEvent(new KeyboardEvent("keydown", { key: name, bubbles: true, cancelable: true, ...more }));
/** checked waits until the page has asked what is wrong with the task as it is now. */
const checked = async () => {
  await new Promise((r) => setTimeout(r, 300));
  await settle();
};
const edits = async (arg: string) => {
  app.route = { name: "own-task", arg, hash: "#own-task/" + arg };
  page = mount(OwnTaskPage, { target: document.body });
  await settle();
};
const part = (step: string, name: string) => document.querySelector<HTMLButtonElement>(`[data-step="${step}"] [data-part="${name}"]`)!;
const pane = () => document.querySelector<HTMLElement>("#" + PANE);
const order = () => [...document.querySelectorAll<HTMLElement>("[data-step]")].map((r) => r.dataset.step).filter(Boolean);

const formulas = (): OwnTask => ({ id: "t1", forms: ["action:Shop:note"], task: { version: 2, name: "Greet", systems: { s: { integration: "shop", name: "Shop" } },
  tables: [{ key: "people", label: "People", columns: [{ key: "login", label: "Login" }] }],
  steps: [
    { key: "a", system: "s", action: "note", each: { table: "people" }, input: { id: { formula: "lower(item.login)" } } },
    { key: "b", system: "s", action: "note", input: { id: { always: "1" } } },
  ] } });
const seen: OwnTaskDraft = { problems: [], tables: { people: { gives: { fields: [], lists: [{ path: "", label: "People", item: { fields: [{ path: "login", label: "Login" }], lists: [] } }] } } },
  steps: { a: { item: { fields: [{ path: "login", label: "Login", hidden: true }], lists: [] }, hidden: ["input.id"] } } };
const editable = (more: Record<string, unknown> = {}) => client({ "/api/own-tasks/t1": formulas(), "/api/own-tasks/draft": seen, "/api/tasks/action:Shop:note": FORMS["action:Shop:note"],
  "/api/own-tasks/examples": { reads: ["item.login"], rows: [{ name: "ANA", read: ["ANA"], value: "ana" }], of: 1 }, "/api/own-tasks": formulas(), ...more });

const shop = { id: "action:Shop:note", key: "note", system: "Shop", connector: "shop", changes: true, about: { key: "", kind: "", label: "" } };
const EMPTY: OwnTaskDraft = { ...NOTHING, problems: [{ part: "name", says: "Give the task a name.", missing: "value" }, { part: "steps", says: "Add a step.", missing: "step" }] };

test("a new task says nothing is wrong until it is checked", async () => {
  client({ "/api/own-tasks/draft": EMPTY });
  await edits("new");
  expect(document.querySelector(".standing")!.textContent).toBe("");
  expect(document.querySelector(".problem, .wrong")).toBeNull();
  expect(part("", "name").textContent).toBe("give it a name");
  expect(pane()!.querySelector('[placeholder="What should it do?"]')).not.toBeNull();
  button("Check now")!.click();
  await settle();
  expect(document.querySelector(".standing")!.textContent).toBe("2 things to put right");
  expect(document.querySelector(".steps .problem")!.textContent).toContain("Add a step.");
});

test("a missing value is told once its part is left, and a wrong one at once", async () => {
  const wrong = { step: "b", part: "input.count", says: "This has to be a number." };
  client({ "/api/own-tasks/draft": { ...EMPTY, problems: [EMPTY.problems![0], { step: "b", part: "input.id", says: "Fill in id.", missing: "value" }, wrong] },
    "/api/tasks/action:Shop:note": FORMS["action:Shop:note"] });
  setSteps(["action:Shop:note"]);
  await edits("new");
  const says = () => document.querySelector(".standing")!.textContent;
  expect(says()).toBe("1 thing to put right");
  part("", "name").click(); // the part that is open already is not left
  await settle();
  expect(says()).toBe("1 thing to put right");
  button("Add a step")!.click();
  await settle();
  expect(says()).toBe("2 things to put right");
  expect(document.querySelector('.es[data-step=""] > .wrong')!.textContent).toBe("Give the task a name.");
});

test("a warning stands beside its step and leaves Save available", async () => {
  const warning = "This is the value the system already has.";
  client({ "/api/own-tasks/draft": { ...NOTHING, warnings: [{ step: "s1", part: "input.id", says: warning }] }, "/api/tasks/action:Shop:note": FORMS["action:Shop:note"] });
  setSteps(["action:Shop:note"]);
  await edits("new");
  button("Check now")!.click();
  await settle();
  expect(document.querySelector('.es[data-step="s1"] > .wrong')!.textContent).toBe(warning);
  expect(button("Save")!.disabled).toBe(false);
});

test("saving a task with something missing says what", async () => {
  client({ "/api/own-tasks/draft": { ...EMPTY, problems: [{ step: "s1", part: "input.id", says: "Fill in id.", missing: "value" }] }, "/api/tasks/action:Shop:note": FORMS["action:Shop:note"] });
  setSteps(["action:Shop:note"]);
  await edits("new");
  expect(document.querySelector(".standing")!.textContent).toBe("not saved");
  button("Save")!.click();
  await settle();
  expect(document.querySelector(".standing")!.textContent).toBe("1 thing to put right");
  expect(asked.some((x) => x.path === "POST /api/own-tasks")).toBe(false);
});

test("a word found on one system creates a step for every system that can", async () => {
  const title = "On every system that can: Turn off an account";
  const word = form("word:disable", "Shop", [], { title: "Turn off an account" });
  client({ "/api/own-tasks/draft": NOTHING, "/api/tasks": [word, { ...word, id: "recipe:disable" }], "/api/actions": [], "/api/tasks/word:disable": word });
  await edits("new");
  type(pane()!.querySelector<HTMLInputElement>("#pick-step")!, "Turn off");
  await settle();
  const choice = pane()!.querySelector<HTMLButtonElement>(".picker li button")!;
  expect(choice.textContent).toContain(title);
  expect(pane()!.querySelectorAll(".picker li button")).toHaveLength(1);
  choice.click();
  await checked();
  expect(document.querySelector(".edit .main")!.textContent).toContain(title);
  button("Save")!.click();
  await settle();
  expect(asked.find((x) => x.path === "POST /api/own-tasks")?.body).toMatchObject({ task: { steps: [{ every: "disable" }] } });
});

test("a step asks a model, which answers only when the person presses the button", async () => {
  const chat = { id: "action:Local model:chat", key: "chat", system: "Local model", connector: "llm", changes: false, title: "Ask", about: { key: "", kind: "", label: "" } };
  const looks: OwnTaskDraft = { ...NOTHING, steps: { s1: { system: "Local model", model: "It runs on this computer or its network, and sees the values." } } };
  client({ "/api/own-tasks/draft": looks, "/api/tasks": [], "/api/actions": [chat], "/api/own-tasks/examples": { reads: [], rows: [], of: 0 },
    "/api/own-tasks/answers": { rows: [{ name: "Laptop", shown: { label: "Answer", value: "device" } }, { name: "Hello", not_sure: "The model said it was not sure." }], of: 9, questions: "2 questions to Local model, of at most 100." } });
  await edits("new");
  [...pane()!.querySelectorAll<HTMLButtonElement>("button.whole")].find((b) => b.textContent!.startsWith("Ask a model"))!.click();
  await checked();
  expect(pane()!.textContent).toContain("sees the values");
  type(pane()!.querySelector<HTMLTextAreaElement>('[data-focus="ask_model"]')!, "What is it?");
  type(pane()!.querySelector<HTMLInputElement>('[aria-label="Answer 1"]')!, "device");
  await checked();
  expect(document.querySelector(".edit .main")!.textContent).toContain("Ask Local model: What is it?");
  expect(asked.some((x) => x.path.endsWith("/answers"))).toBe(false);

  button("See its answer")!.click();
  await settle();
  expect(asked.find((x) => x.path === "POST /api/own-tasks/answers")?.body).toMatchObject({ step: "s1", task: { steps: [{ system: "s1", ask_model: { question: "What is it?", choose: [{ value: "device" }, { value: "" }] } }] } });
  expect(pane()!.querySelector(".answers")!.textContent).toMatch(/Laptop.*device.*Hello.*Not sure: The model said.*From 9.*2 questions/s);
  type(pane()!.querySelector<HTMLTextAreaElement>('[data-focus="ask_model"]')!, "Which is it?");
  await settle();
  expect(pane()!.querySelector(".answers")).toBeNull(); // the answers were to another question
});

test("a new task takes the name of its first step until it has one of its own", async () => {
  const off = { ...shop, id: "action:Shop:off", key: "off", title: "Turn off" };
  client({ "/api/own-tasks/draft": NOTHING, "/api/tasks": [], "/api/actions": [off, { ...shop, title: "Add a note" }],
    "/api/tasks/action:Shop:off": FORMS["action:Shop:off"], "/api/tasks/action:Shop:note": FORMS["action:Shop:note"] });
  await edits("new");
  const choose = async (title: string) => {
    [...pane()!.querySelectorAll<HTMLButtonElement>(".picker li button")].find((b) => b.textContent!.startsWith(title))!.click();
    await settle();
  };
  await choose("Turn off");
  expect(part("", "name").textContent).toBe("Turn off");
  expect(document.querySelector('.es[data-step=""] + .es')!.textContent).toContain("Ask for: ");
  button("Take out")!.click();
  await settle();
  button("Add a step")!.click();
  await settle();
  await choose("Add a note");
  expect(part("", "name").textContent).toBe("Add a note");
  part("", "name").click();
  await settle();
  type(pane()!.querySelector<HTMLInputElement>("#name")!, "Friday");
  button("Add a step")!.click();
  await settle();
  await choose("Turn off");
  expect(part("", "name").textContent).toBe("Friday");
});

test("the search for a step puts what has the word in its name first", async () => {
  client({ "/api/own-tasks/draft": NOTHING, "/api/tasks": [{ id: "task:Mail:stop", title: "Stop a spam sender", description: "Suspends the account", systems: ["Mail"], changes: true }],
    "/api/actions": [{ ...shop, id: "action:Shop:users", key: "users", title: "List all users", description: "Also the suspended ones" }, { ...shop, id: "action:Shop:suspend", key: "suspend", title: "Suspend a user" }] });
  await edits("new");
  type(pane()!.querySelector<HTMLInputElement>("#pick-step")!, "suspend");
  await settle();
  expect([...pane()!.querySelectorAll(".picker li button > span:first-child")].map((x) => x.textContent)).toEqual(["Suspend a user", "Stop a spam sender", "List all users"]);
  type(pane()!.querySelector<HTMLInputElement>("#pick-step")!, "nothing like it");
  await settle();
  expect(pane()!.querySelector(".picker")!.textContent).toContain("Nothing found.");
});

test("a directory filter offers text and a relative date is available for plain text", async () => {
  const task = formulas();
  task.task.steps[1].input = { filter: { always: "(objectClass=person)" }, id: { always: "1" } };
  editable({
    "/api/own-tasks/t1": task,
    "/api/tasks/action:Shop:note": { ...FORMS["action:Shop:note"], inputs: [input("filter", { query: "ldap" }), input("id")] },
  });
  await edits("t1");
  part("b", "run").click();
  await settle();
  const choices = async (field: string) => {
    [...pane()!.querySelectorAll<HTMLButtonElement>("dd .hole")].find((b) => b.closest("dd")?.previousElementSibling?.textContent === field)!.click();
    await settle();
    return [...pane()!.querySelector<HTMLSelectElement>(".kind")!.options].map((x) => x.value);
  };
  expect(await choices("filter")).toContain("made");
  expect(await choices("filter")).not.toContain("date");
  expect(await choices("id")).toContain("date");
});

test("the list picker distinguishes search results and names derived lists after where they started", async () => {
  const task = formulas();
  task.task.steps = [
    { key: "search", system: "s", action: "search" },
    { key: "filter", list: { do: "filter", step: "search", list: "rows", where: [{ field: "login", is: "contains", value: "example" }] } },
    { key: "sort", list: { do: "sort", step: "filter", list: "items", by: "login" } },
    { key: "each", each: { step: "sort", list: "items", steps: [] } },
  ];
  const item = { fields: [{ path: "login", label: "Login" }], lists: [] };
  const gives = (paths: [string, string][]) => ({ fields: [], lists: paths.map(([path, label]) => ({ path, label, item })) });
  editable({
    "/api/own-tasks/t1": task,
    "/api/own-tasks/draft": { ...NOTHING, steps: {
      search: { title: "Search entries", gives: gives([["entries", "Entries"], ["rows", "Entries as a table"]]) },
      filter: { gives: gives([["items", "Items"]]) }, sort: { gives: gives([["items", "Items"]]) },
    } },
  });
  await edits("t1");
  expect(part("each", "each").textContent).toBe("Entries as a table, sorted");
  part("each", "each").click();
  await settle();
  const select = pane()!.querySelector<HTMLSelectElement>('select[data-focus="each"]')!;
  expect([...select.options].map((x) => x.text)).toEqual([
    "People", "Entries · Search entries", "Entries as a table · Search entries", "Entries as a table, filtered", "Entries as a table, sorted",
  ]);
  select.value = "step search entries";
  select.dispatchEvent(new Event("change", { bubbles: true }));
  await settle();
  expect(part("each", "each").textContent).toBe("Entries");
});

test("an unread list says why and an empty list shows zero", async () => {
  const task = formulas();
  task.task.tables!.push({ key: "empty", label: "Empty", columns: [] });
  editable({
    "/api/own-tasks/t1": task,
    "/api/own-tasks/examples": { counts: { empty: { "": 0 } }, unread: { people: "The directory did not respond." } },
  });
  await edits("t1");
  await vi.waitFor(() => {
    expect(document.querySelector('[data-step="people"] .unread')!.textContent).toBe("The directory did not respond.");
    expect(document.querySelector('[data-step="empty"] .count')!.textContent).toBe("0 rows");
  }, { timeout: 2000 });
});

test("a changed task is saved as it is shown, and only when nothing is wrong with it", async () => {
  const problems = [{ step: "b", part: "input.id", says: "Say which order." }];
  editable({ "/api/own-tasks/draft": { ...seen, problems } });
  await edits("t1");
  type(document.querySelector<HTMLInputElement>('[data-focus="name"]')!, "Greet all");
  await checked();
  expect(button("Save")!.disabled).toBe(true);
  part("b", "run").click();
  await settle();
  // The reason stands beside the part it is about.
  expect(pane()!.textContent).toContain("Say which order.");
  expect(pane()!.querySelector(".hole.wrong")).not.toBeNull();
  editable();
  button("Check now")!.click();
  await settle();
  expect(button("Save")!.disabled).toBe(false);
  button("Save")!.click();
  await settle();
  expect(asked.at(-1)).toMatchObject({ path: "POST /api/own-tasks", body: { id: "t1", task: { ...formulas().task, name: "Greet all" } } });
});

test("a formula over a hidden value says so, and shows what it comes to", async () => {
  editable();
  await edits("t1");
  part("a", "run").click();
  await settle();
  [...pane()!.querySelectorAll<HTMLButtonElement>(".hole")].find((b) => b.previousElementSibling === null && b.closest("dd")?.previousElementSibling?.textContent === "id")!.click();
  await checked();
  await checked();
  const text = pane()!.textContent!;
  for (const s of ["AI tools see this as hidden", "hidden from AI tools", "ANA", "ana"]) expect(text).toContain(s);
  expect([...pane()!.querySelectorAll("textarea,input")].map((x) => (x as HTMLInputElement).value)).toContain("lower(item.login)");
});

test("steps are moved, taken out and brought back with the keyboard", async () => {
  editable();
  await edits("t1");
  expect(new Set(order())).toEqual(new Set(["people", "a", "b"]));
  key(part("b", "run"), "ArrowUp", { altKey: true });
  await settle();
  expect(order().indexOf("b")).toBeLessThan(order().indexOf("a"));
  expect(document.activeElement?.closest<HTMLElement>("[data-step]")?.dataset.step).toBe("b");
  key(part("b", "run"), "Delete");
  await settle();
  expect(order()).not.toContain("b");
  key(document.body, "z", { ctrlKey: true });
  key(document.body, "z", { ctrlKey: true });
  await settle();
  expect(order().at(-1)).toBe("b");
  expect(button("Undo")!.disabled).toBe(true);
  key(document.body, "z", { ctrlKey: true, shiftKey: true });
  await settle();
  expect(order().indexOf("b")).toBeLessThan(order().indexOf("a"));
});

test("what an AI tool made of a request is shown before it is kept", async () => {
  const theirs = structuredClone(formulas().task) as OwnTaskFile;
  theirs.steps[0].input!.id = { formula: "upper(item.login)" };
  for (const kept of [true, false]) {
    editable({ "/api/own-tasks/words": { id: "w", request: "Change it" }, "/api/own-tasks/words/w": { id: "w", request: "Change it", written: "w9", task: theirs }, "/api/written-tasks/w9": {} });
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const wait = async (ms: number) => {
      await vi.advanceTimersByTimeAsync(ms);
      flushSync();
    };
    app.route = { name: "own-task", arg: "t1", hash: "#own-task/t1" };
    page = mount(OwnTaskPage, { target: document.body });
    await wait(500);
    type(pane()!.querySelector<HTMLInputElement>(".words input")!, "in capitals");
    flushSync();
    button("Ask your AI tool")!.click();
    await wait(4000);
    const text = pane()!.textContent!;
    for (const s of ["lower(item.login)", "upper(item.login)"]) expect(text).toContain(s);
    expect(button("Save")!.disabled).toBe(true);
    expect(asked.map((a) => a.path)).not.toContain("POST /api/own-tasks");
    button(kept ? "Keep it" : "Discard")!.click();
    await wait(500);
    expect(asked.some((a) => a.path === "DELETE /api/written-tasks/w9")).toBe(!kept);
    expect(button("Save")!.disabled).toBe(!kept);
    vi.useRealTimers();
    unmount(page);
    page = undefined;
  }
});

test("saving to a file shows what it holds and what became a question", async () => {
  Element.prototype.scrollIntoView = () => {}; // jsdom has none
  const own: OwnTask = { id: "t1", forms: ["action:Shop:off"], task: { name: "Bye", systems: { s: { integration: "shop", name: "Shop" } },
    steps: [{ key: "a", system: "s", action: "off", input: { who: { always: { person: "mei@example.org", title: "Mei Chen" } } } }] } };
  client({ "/api/own-tasks/draft": NOTHING, "/api/own-tasks/t1": own, "/api/tasks/action:Shop:off": FORMS["action:Shop:off"],
    "/api/own-tasks/t1/share": { name: "bye.json", text: "{}", look, asked: ["Who"] } });
  app.route = { name: "own-task", arg: "t1", hash: "#own-task/t1" };
  page = mount(OwnTaskPage, { target: document.body });
  await settle();
  part("a", "run").click();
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
    "/api/own-tasks/draft": NOTHING, "/api/written-tasks/w1": own, "/api/tasks/action:Shop:list": LIST, "/api/own-tasks": { ...own, id: "t9" } });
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
  const comparisons = [{ label: "Compare two lists", columns: ["Different"], rows: [["1"]], parts: [{ label: "Different", columns: ["Name", "Field", "In the first", "In the second"], rows: [["Ana", "Title", "Lead", "Sales"]] }] }];
  client({ "/api/approvals/c1": { id: "c1", comparisons, state: "pending", input: "{}", input_ai: "{}", filled: 0, values_kept: true, connection: "", tool: "run_task", requested: "2026-05-01T10:00:00Z", expires: "2026-05-01T10:10:00Z", written: { id: "w1", look: each } } });
  app.route = { name: "approvals", arg: "c1", hash: "#approvals/c1" };
  page = mount(Ask, { target: document.body, props: { id: "c1" } });
  await settle();
  expect(document.body.textContent).toContain("Only when State is “open”");
  expect(document.querySelector('a[href="#own-task/written%3Aw1"]')).not.toBeNull();
  const tables = document.querySelectorAll(".shown table");
  expect(tables[0].textContent).toContain("Different1");
  expect(tables[1].textContent).toContain("AnaTitleLeadSales");
});

test("choose two lists, preview their differences and limit what gets turned off", async () => {
  const people = { key: "people", label: "People", columns: [{ key: "login", label: "Login" }, { key: "name", label: "Name" }] };
  const accounts = { key: "accounts", label: "Accounts", columns: [{ key: "who", label: "Account" }, { key: "cn", label: "Full name" }] };
  const task: OwnTaskFile = { version: 2, name: "Accounts", tables: [accounts, people], steps: [] };
  const draft: OwnTaskDraft = { ...NOTHING, steps: { s1: { gives: { fields: [], lists: [
    { path: "only_second", label: "Only in the second", item: { fields: [{ path: "who", label: "Account" }], lists: [] } },
  ] } } } };
  const off = { ...shop, id: "action:Shop:off", key: "off", title: "Turn off" };
  editable({
    "/api/own-tasks/t1": { id: "t1", task, forms: [] }, "/api/own-tasks/draft": draft,
    "/api/tasks": [], "/api/actions": [off], "/api/tasks/action:Shop:off": FORMS["action:Shop:off"],
    "/api/own-tasks/examples": { comparison: { label: "Compare two lists", columns: ["Different"], rows: [["1"]], parts: [
      { label: "Different", columns: ["Field", "In the first", "In the second"], rows: [["Name", "Ana", "Anna"]] },
      { label: "Set apart: nothing to compare by", columns: ["Name"], rows: [["Bo"]] },
    ] } },
  });
  await edits("t1");
  button("Add a step")!.click();
  await settle();
  [...pane()!.querySelectorAll("button")].find((b) => b.textContent!.startsWith("Compare two lists"))!.click();
  await settle();
  const pick = (selector: string, value: string) => {
    const field = pane()!.querySelector<HTMLSelectElement>(selector)!;
    field.value = value;
    field.dispatchEvent(new Event("change", { bubbles: true }));
    flushSync();
  };
  pick('[data-focus="list.first"]', "table people ");
  pick('[data-focus="list.second"]', "table accounts ");
  pick('[data-focus="list.by"]', "login");
  pick('.side select[data-focus=""]', "who");
  button("Compare one more field")!.click();
  flushSync();
  pick('[aria-label="Field in People"]', "name");
  pick('[aria-label="Field in Accounts"]', "cn");
  await checked();
  const list = { do: "compare", first: { table: "people", by: "login" }, second: { table: "accounts", by: "who" }, fields: [{ first: "name", second: "cn" }] };
  const diff = { key: "s1", list };
  expect(asked.at(-1)!.body).toEqual({ task: { ...task, steps: [diff] } });

  document.querySelector<HTMLElement>(".steps summary")!.click();
  await settle();
  const rows = document.querySelectorAll<HTMLTextAreaElement>(".steps textarea");
  type(rows[0], "who,cn\na,Anna");
  type(rows[1], "login,name\na,Ana");
  button("Compare two lists")!.click();
  await settle();
  expect(asked.at(-1)!.body).toEqual({ task: { ...task, steps: [diff] }, compare: "s1", tables: { accounts: rows[0].value, people: rows[1].value } });
  expect(document.querySelector(".shown")!.textContent).toContain("Anna");
  expect(document.querySelector(".shown")!.textContent).toContain("Set apart: nothing to compare by");
  type(rows[0], "who,cn\na,Ana");
  flushSync();
  expect(document.querySelector(".shown")).toBeNull();
  button("Compare two lists")!.click();
  await settle();

  for (const list of ["Only in People", "Different", "The same in both", "Only in Accounts"]) {
    expect(document.querySelector(`[aria-label="${list}"] button.add`)).not.toBeNull();
  }
  document.querySelector<HTMLButtonElement>('[aria-label="Only in Accounts"] button.add')!.click();
  await settle();
  draft.problems = [{ step: "s2", part: "stop", says: "Say when to stop.", stops: [{ of: "turned_off", more_than: 10 }] }];
  pane()!.querySelector<HTMLButtonElement>(".picker li button")!.click();
  await checked();
  // A step after the comparison leaves its rows shown.
  expect(document.querySelector(".shown")!.textContent).toContain("Anna");
  expect(button("Save")!.disabled).toBe(true);
  expect(document.querySelector('[aria-label="Only in Accounts"]')!.textContent).toContain("Say when to stop.");
  button("Set a limit")!.click();
  await settle();
  expect(pane()!.textContent).toContain("Stops above 10 turned off");
  button("Use the suggested limit")!.click();
  flushSync();
  draft.problems = [];
  type(pane()!.querySelector<HTMLInputElement>('[aria-label="How many"]')!, "3");
  await checked();
  button("Save")!.click();
  await settle();
  expect(asked.at(-1)).toMatchObject({ path: "POST /api/own-tasks", body: { id: "t1" } });
  expect((asked.at(-1)!.body as OwnTask).task).toEqual({
    ...task, systems: { s1: { name: "Shop", integration: "" } }, stop_if: [{ of: "turned_off", more_than: 3 }],
    steps: [diff, { key: "s2", each: { step: "s1", list: "only_second", steps: [
      { key: "s3", system: "s1", action: "off", input: { who: { item: "who" } } },
    ] } }],
  });
});
