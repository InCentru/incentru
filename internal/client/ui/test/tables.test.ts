// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { namesFor, readFrom, simple } from "../src/lib/source";
import { app } from "../src/lib/store.svelte";
import type { OwnTable, OwnTaskFile, OwnTaskLook, TableDraft } from "../src/lib/types";
import TaskLook from "../src/parts/TaskLook.svelte";
import OwnTask from "../src/places/OwnTask.svelte";
import { column, give } from "../src/places/lists";
import { givenRows, rowsOf, textOf } from "../src/places/tables";

const people: OwnTable = { key: "people", label: "People", columns: [{ key: "login", label: "Login", required: true }, { key: "team", label: "Team" }] };
/** The same table as a task's form has it. */
const asForm = { columns: people.columns.map((c) => ({ ...c, type: "text" })) };
const draft = (more: Partial<TableDraft>) => ({ draft: "d1", columns: ["User", "Group"], first: [["ana", "Sales"]], count: 1, match: {}, ...more }) as TableDraft;

let page: object | undefined;
afterEach(async () => {
  if (page) await unmount(page);
  page = undefined;
  vi.unstubAllGlobals();
});
const settle = async () => {
  for (let i = 0; i < 4; i++) await new Promise((r) => setTimeout(r, 0));
  flushSync();
};
const button = (words: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === words);
function choose(id: string, value: string) {
  const box = document.getElementById(id) as HTMLSelectElement;
  box.value = value;
  box.dispatchEvent(new Event("change", { bubbles: true }));
}

test("rows are ready once each column that is needed has one", () => {
  let rows = rowsOf("staff.csv", { text: "x" }, draft({ match: { Group: "team" } }));
  expect(givenRows(asForm, undefined)).toBeUndefined();
  expect(givenRows(asForm, rows)).toBeUndefined();
  rows = { ...rows, fills: give(rows.fills, "login", column("User")) };
  expect(givenRows(asForm, rows)).toEqual({ draft: "d1", match: { User: "login", Group: "team" } });
  expect(givenRows(asForm, rowsOf("Pasted rows", { text: "ana" }, draft({ alone: "login", columns: ["login"] })))).toEqual({ draft: "d1", match: {} });
});

test("a text file is read as it was saved", () => {
  const wide = (s: string) => new Uint8Array([0xff, 0xfe, ...[...s].flatMap((c) => [c.charCodeAt(0) & 255, c.charCodeAt(0) >> 8])]);
  expect(textOf(new TextEncoder().encode("Știrbei"))).toBe("Știrbei");
  expect(textOf(wide("Ștefan"))).toBe("Ștefan");
  expect(textOf(new Uint8Array([0x52, 0xe9, 0x6d, 0x69]))).toBe("Rémi");
});

const task = (): OwnTaskFile => ({
  version: 2, name: "Teams", systems: { hr: { integration: "staff", name: "Staff" }, dir: { integration: "directory", name: "Directory" } },
  inputs: [{ key: "office", label: "Which office?", type: "text" }, { key: "note", label: "Note", type: "text" }],
  tables: [{ ...people, from: { system: "hr", action: "people", input: { office: { text: "{ask.office}" } }, list: "people" } }],
  steps: [{ key: "each", each: { table: "people", steps: [{ key: "set", system: "dir", action: "set_team", input: { note: { ask: "note" } } }] } as never }],
});

test("a table read from another place takes what only the old one used out of the task", () => {
  const place = { name: "Directory", integration: "directory", action: "list_users", input: { active: true }, list: "users" };
  const now = readFrom(task(), "people", place, { login: "uid", team: "team" });
  expect(now.tables![0].from).toEqual({ system: "dir", action: "list_users", input: { active: { always: true } }, list: "users" });
  expect(now.tables![0].columns).toEqual([{ key: "login", label: "Login", required: true, name: "uid" }, { key: "team", label: "Team" }]);
  expect(Object.keys(now.systems!)).toEqual(["dir"]);
  expect(now.inputs!.map((i) => i.key)).toEqual(["note"]);
  const added = readFrom(task(), "people", { ...place, name: "Shop", integration: "shop", input: {}, list: "" }, { login: "login" });
  expect(added.systems!.s1).toEqual({ integration: "shop", name: "Shop" });
  expect(added.tables![0].from).toEqual({ system: "s1", action: "list_users" });
  expect(simple(task().tables![0].from)).toBe(false);
  expect(simple(now.tables![0].from)).toBe(true);
  expect(simple({ result: { task: "own:x" } })).toBe(false);
});

test("columns are found by their name, whatever its letters", () => {
  expect(namesFor(people, ["Echipă", "TEAM", "log-in"])).toEqual({ login: "log-in", team: "TEAM" });
});

test("a task's page has its table read from a system, and saves only that", async () => {
  const own = { ...task(), systems: { dir: task().systems!.dir }, inputs: [task().inputs![1]], tables: [people] };
  const look = { task: own, systems: [], questions: [{ label: "Note", type: "text" }], steps: [], tables: [{ label: "People", columns: ["Login", "Team"] }] } as unknown as OwnTaskLook;
  const asked: { path: string; body?: Record<string, unknown> }[] = [];
  const action = (key: string, more = {}) => ({ id: "action:Staff:" + key, key, title: key, system: "Staff", connector: "staff", changes: false, ...more });
  const gives: Record<string, unknown> = {
    "/api/own-tasks/t1": { id: "t1", task: own, forms: [], look },
    "/api/own-tasks/draft": { problems: [], steps: {}, tables: {} },
    "/api/own-tasks": { id: "t1", task: own, forms: [] },
    "/api/actions": [action("people"), action("remove", { changes: true }), action("secret", { blocked: true })],
    "/api/tasks/action:Staff:people": { id: "action:Staff:people", title: "people", inputs: [{ key: "office", label: "Office", type: "text", required: false }], steps_by_system: [] },
    "/api/tables/read": { lists: [{ list: "offices", columns: ["city"], first: [], count: 2 }, { list: "people", columns: ["user", "team"], first: [["ana", "Sales"]], count: 40, more: true }] },
  };
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push({ path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return new Response(JSON.stringify(gives[decodeURIComponent(path)]), { headers: { "Content-Type": "application/json" } });
  });
  app.route = { ...app.route, arg: "t1" };
  page = mount(OwnTask, { target: document.body });
  await settle();
  expect(button("Save")!.disabled).toBe(true);
  document.querySelector<HTMLElement>('[data-step="people"] .hole')!.click();
  await settle();
  button("Choose where it is read")!.click();
  await settle();
  const offered = [...document.querySelectorAll("#source-people-action option")].map((o) => o.textContent);
  expect(offered).toEqual(["Choose…", "people"]);
  choose("source-people-action", "action:Staff:people");
  await settle();
  button("Read it")!.click();
  await settle();
  expect(asked.at(-1)).toEqual({ path: "/api/tables/read", body: { system: "Staff", action: "people", input: {} } });
  expect((document.getElementById("source-people-list") as HTMLSelectElement).value).toBe("people");
  expect(button("Use this list")!.disabled).toBe(true);
  choose("source-people-login", "user");
  await settle();
  expect(document.body.textContent).toContain("For example: ana");
  button("Use this list")!.click();
  await settle();
  expect(document.body.textContent).toContain("people in Staff");
  await vi.waitFor(() => expect(button("Save")!.disabled).toBe(false));
  button("Save")!.click();
  await settle();
  const sent = asked.filter((a) => a.path === "/api/own-tasks").at(-1)!.body!.task as OwnTaskFile;
  expect(sent.tables![0].from).toEqual({ system: "s1", action: "people", list: "people" });
  expect(sent.tables![0].columns[0]).toEqual({ key: "login", label: "Login", required: true, name: "user" });
  expect(sent.steps).toEqual(own.steps);
});

test("a task's file says what it reads, when it stops and what its table has", () => {
  const look = { task: { name: "Teams", steps: [] }, systems: [], questions: [], steps: [],
    tables: [{ label: "People", columns: ["Login", "Team"] }, { label: "Teams", from: "List teams in Directory", columns: [] }],
    stops: ["It would remove more than 5"], result: ["Login", "Outcome"] } as unknown as OwnTaskLook;
  page = mount(TaskLook, { target: document.body, props: { look } });
  flushSync();
  for (const words of ["You give its rows", "List teams in Directory", "Columns: Login, Team", "It would remove more than 5", "Login, Outcome"]) expect(document.body.textContent).toContain(words);
});
