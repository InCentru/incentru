// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "vitest";
import { addAsk, addField, addRun, answerKind, answerWith, askFacts, atKey, blank, canMove, History, lists, move, newList, open, outcomes, put, question, remove, run as runForm, sources, spot, tidy, walk, type Forms } from "../src/lib/edit";
import { changes, told, type Seen } from "../src/lib/editwords";
import { parse, parseText, write, writeText } from "../src/lib/formula";
import type { OwnTaskDraft, OwnTaskFile, OwnTaskShape, TaskForm, TaskInput } from "../src/lib/types";

const input = (key: string, more: Partial<TaskInput> = {}): TaskInput => ({ key, label: key, type: "text", required: false, ...more });
const form = (id: string, inputs: TaskInput[], more: Partial<TaskForm> = {}): TaskForm => ({
  id, title: id.split(":")[2], systems: [id.split(":")[1]], changes: true, report: false, steps: 1, inputs, can_schedule: true,
  steps_by_system: [{ system: id.split(":")[1], steps: [] }], ...more,
});
const who = input("who", { type: "person", pick: "person", required: true });
const FORMS: Forms = Object.fromEntries([
  form("action:Staff:search", [input("facts", { type: "list" })], { outputs: [{ path: "rows.off", label: "Off", many: true, list: "rows", field: "off", fact: "facts" }] }),
  form("action:Staff:add", [input("login", { required: true }), input("note")]),
  form("action:Staff:close", [who]),
  form("action:Shop:close", [who]),
].map((f) => [f.id, f]));
const run = (id: string) => FORMS[id]!;

const person: OwnTaskShape = { fields: [{ path: "login", label: "Login" }, { path: "off", label: "Off", yes_no: true }], lists: [] };
const people: OwnTaskShape = { fields: [{ path: "total", label: "Total" }], lists: [{ path: "rows", label: "Rows", item: person }] };
const draft = (gives: Record<string, OwnTaskShape>, items: Record<string, OwnTaskShape> = {}): OwnTaskDraft => ({
  problems: [], tables: { staff: { gives: { fields: [], lists: [{ path: "", label: "Staff", item: person }] } } },
  steps: Object.fromEntries([...new Set([...Object.keys(gives), ...Object.keys(items)])].map((k) => [k, { gives: gives[k], item: items[k] }])),
});

const EXAMPLES = "../../../examples/scripts";
const examples = readdirSync(EXAMPLES).flatMap((name) => {
  try {
    return [[name, JSON.parse(readFileSync(join(EXAMPLES, name, "task.json"), "utf8")) as OwnTaskFile] as const];
  } catch {
    return []; // the scripts no task does the work of
  }
});

test("the example tasks are there", () => expect(examples.length).toBeGreaterThan(6));
test.each(examples)("%s opens and is kept as it is", (_, file) => {
  const task = tidy(open(file));
  expect({ ...task, version: file.version }).toEqual(file.version === 2 ? file : { ...open(file), version: file.version });
  walk(task, (s) => {
    for (const v of Object.values(s.input || {})) {
      if (v.formula) expect(write(parse(v.formula)).replace(/\s/g, "")).toBe(v.formula.replace(/\s/g, ""));
      if (v.text && parseText(v.text)) expect(writeText(parseText(v.text)!)).toBe(v.text);
    }
  });
});

test("a comparison gets steps for each outcome, in their own order, and keeps them when it moves", () => {
  const task = blank();
  const find = addRun(task, run("action:Staff:search"), FORMS);
  const all = lists({ ...task, tables: [{ key: "staff", label: "Staff", columns: [] }] }, draft({ [find]: people }), "");
  expect(all.map((l) => atKey(l.at))).toEqual(["table staff ", `step ${find} rows`]);
  const cmp = put(task, { list: newList("compare", all) });
  expect(spot(task, cmp)!.step.list).toMatchObject({ first: { table: "staff" }, second: { step: find, list: "rows" } });
  const last = addRun(task, run("action:Staff:close"), FORMS);
  addRun(task, run("action:Staff:close"), FORMS, { outcome: { of: cmp, list: "only_second" } }, person);
  const add = addRun(task, run("action:Staff:add"), FORMS, { outcome: { of: cmp, list: "only_first" } }, person);
  expect(outcomes(task, cmp).map((b) => b.each!.list)).toEqual(["only_first", "only_second"]);
  // The value of the same name is taken from the thing the block is at.
  expect(spot(task, add)!.step.input).toEqual({ login: { item: "login" } });

  const blocks = outcomes(task, cmp).map((b) => b.key);
  move(task, cmp, 1);
  expect(task.steps.map((s) => s.key)).toEqual([find, last, cmp, ...blocks]);
  expect(canMove(task, cmp, 1)).toBe(false);
  // An outcome with no steps left goes too.
  remove(task, add);
  expect(outcomes(task, cmp).map((b) => b.each!.list)).toEqual(["only_second"]);
  remove(task, cmp);
  expect(task.steps.map((s) => s.key)).toEqual([find, last]);
});

test("a new step asks for what it must have, and for the same person once", () => {
  const task = blank();
  addRun(task, run("action:Staff:close"), FORMS);
  addRun(task, run("action:Shop:close"), FORMS);
  expect(task.inputs).toHaveLength(1);
  expect(task.steps.map((s) => s.input)).toEqual([{ who: { ask: "q1" } }, { who: { ask: "q1" } }]);
  remove(task, "s1");
  remove(task, "s2");
  expect(tidy(task)).toEqual({ version: 2, name: "", steps: [] });
});

test("a step can use the thing it is at, earlier steps and answers, and not what comes later", () => {
  const task = blank();
  const find = put(task, { system: "s", action: "search" });
  const loop = put(task, { each: { step: find, list: "rows", steps: [] } });
  const inner = put(task, { system: "s", action: "add" }, { block: loop });
  put(task, { system: "s", action: "search" });
  question(task, "Which team?");
  const d = draft({ [find]: people, s4: people }, { [loop]: person });
  const of = (key: string) => sources(task, d, key).map((s) => s.path);
  expect(of(inner)).toEqual(expect.arrayContaining(["ask.q1", "item.login", `steps.${find}.total`]));
  expect(of(inner).join()).not.toContain("steps.s4");
  expect(of(find)).toEqual(["ask.q1"]);
});

test("using a fact makes the step that gives it ask for it", () => {
  const task = blank();
  const find = addRun(task, run("action:Staff:search"), FORMS);
  const off = put(task, { list: { do: "filter", step: find, list: "rows", where: [{ field: "off", is: "is", value: "yes" }] } });
  put(task, { each: { step: off, list: "items", steps: [{ key: "x", system: "s1", action: "close", input: { who: { item: "login" } } }] } });
  askFacts(task, FORMS);
  const once = structuredClone(task);
  askFacts(task, FORMS);
  expect(task).toEqual(once);
  expect(task.steps[0].input).toEqual({ facts: { always: ["off"] } });
});

test("undo and redo go through every change, and typing is one", () => {
  const h = new History(blank());
  h.change((x) => void (x.name = "O"), "name");
  h.change((x) => void (x.name = "Old"), "name");
  h.change((x) => void put(x, { system: "s", action: "list" }));
  h.change(() => {});
  expect(h.undo().steps).toEqual([]);
  expect(h.undo().name).toBe("");
  expect(h.canUndo).toBe(false);
  h.redo();
  expect(h.redo().steps).toHaveLength(1);
  h.undo();
  h.change((x) => void (x.name = "New"), "name");
  expect(h.canRedo).toBe(false);
  expect(h.undo().name).toBe("Old");
});

const full = (): OwnTaskFile => ({
  version: 2, name: "Tidy up", systems: { s1: { integration: "staff", name: "Staff" } },
  inputs: [{ key: "q1", label: "Team", type: "text", required: true }],
  tables: [{ key: "staff", label: "Staff", id: "login", columns: [{ key: "login", label: "Login" }] }],
  steps: [
    { key: "s1", system: "s1", action: "close", each: { table: "staff", where: [{ field: "login", is: "is", value: "a" }] }, input: { who: { item: "login" } } },
    { key: "s2", system: "s1", action: "add", input: { login: { formula: "lower(ask.q1)" }, note: { from: { step: "s1", value: "x", take: "first" } } } },
    { key: "s3", list: { do: "compare", first: { table: "staff", by: "login" }, second: { step: "s1", list: "rows", by: "login" }, fields: ["login"] } },
  ],
  stop_if: [{ more_than: 5 }], result: { of: ["s2"], columns: [{ name: "Login", value: { formula: "ask.q1" } }] },
});
test.each<[string, (x: OwnTaskFile) => void, string]>([
  ["a formula", (x) => (x.steps[1].input!.login = { formula: "upper(ask.q1)" }), "upper(ask.q1)"],
  ["which one is taken", (x) => (x.steps[1].input!.note.from!.take = "each"), "each"],
  ["a detail that is new", (x) => (x.steps[0].input!.note = { always: "Hello" }), "Hello"],
  ["the things an action is run for", (x) => (x.steps[0].each!.where![0].value = "b"), "b"],
  ["all things and not some", (x) => delete x.steps[0].each!.where, "For each of Staff"],
  ["only what is another than last time", (x) => (x.steps[0].each!.only = "changed"), "changed"],
  ["what a comparison looks at", (x) => (x.steps[2].list!.fields = []), ""],
  ["a step that may be left out", (x) => (x.steps[1].optional = true), "optional"],
  ["a condition", (x) => (x.steps[1].if = [{ ask: "q1", is: "is", value: "b" }]), "b"],
  ["the order", (x) => void x.steps.reverse(), "another order"],
  ["a preset answer", (x) => (x.inputs![0].default = "Research"), "Research"],
  ["the kind of a question", (x) => (x.inputs![0].type = "person"), "person"],
  ["where a list is read", (x) => (x.tables![0].from = { system: "s1", action: "search" }), "another way"],
  ["the column a list is known by", (x) => delete x.tables![0].id, ""],
  ["when it stops", (x) => (x.stop_if![0].more_than = 500), "500"],
  ["no limit", (x) => delete x.stop_if, ""],
  ["a value of the result", (x) => (x.result!.columns[0].value = { formula: "today" }), "today"],
  ["a system", (x) => (x.systems!.s1.name = "Other Staff"), "Other Staff"],
])("what an AI tool changed shows %s", (_, edit, says) => {
  const seen = (task: OwnTaskFile): Seen => ({ task, draft: undefined, forms: FORMS });
  const now = full();
  expect(changes(seen(full()), seen({ ...now, steps: now.steps.map(({ key, ...s }) => ({ ...s, key })) }))).toEqual([]);
  edit(now);
  const got = changes(seen(full()), seen(now));
  expect(got.length).toBeGreaterThan(0);
  expect(got.map((c) => c.now || "").join(" | ")).toContain(says);
});

test("steps on paired rows leave the choice of either login to the person", () => {
  const task = blank();
  const of = put(task, { list: { do: "compare", first: { table: "people" }, second: { table: "accounts" }, by: "login" } });
  const pair = { fields: ["first.login", "second.login"].map((path) => ({ path, label: "Login" })), lists: [] };
  for (const list of ["different", "same"]) {
    const key = addRun(task, run("action:Staff:add"), FORMS, { outcome: { of, list } }, pair);
    expect(spot(task, key)!.step.input?.login).toBeUndefined();
  }
  const next = put(task, { action: "search" }, { after: of });
  expect(outcomes(task, of).map((b) => b.each?.list)).toEqual(["different", "same"]);
  expect(task.steps.at(-1)?.key).toBe(next);
  expect(tidy(open(task))).toEqual(task);
});

test("a step that checks watches says what it looks for, and can be made another", () => {
  const task: OwnTaskFile = { version: 2, name: "Check", steps: [{ key: "check", watch: ["site_down", "own_topic"] }] };
  const e: Seen = { task, forms: FORMS, draft: { ...draft({}), steps: { check: { watch: ["When a website stops answering", "Own topic"] } } } };
  expect(told(e, task.steps[0])).toBe("Check your systems: When a website stops answering, Own topic");
  expect(told({ task, forms: FORMS, draft: undefined }, task.steps[0])).toBe("Check your systems: Site down, Own topic");
  runForm(task, task.steps[0], run("action:Staff:close"));
  expect(task.steps[0].watch).toBeUndefined();
  expect(task.steps[0].action).toBe("close");
});

test("a step can ask a model, answer in another way, and be made another", () => {
  const task = blank();
  const find = addRun(task, run("action:Staff:search"), FORMS);
  const key = addAsk(task, "Local model", "llm", { after: find });
  const ask = () => spot(task, key)!.step.ask_model!;
  ask().question = "Is this account still used?";
  ask().look_at = [{ name: "Off", value: { from: { step: find, value: "rows.off", take: "first" } } }, { name: "Note", value: { text: "{ask.q1}" } }];
  question(task, "Note");
  task.most_questions = 20;
  expect(told({ task, forms: FORMS, draft: undefined }, spot(task, key)!.step)).toBe("Ask Local model: Is this account still used?");

  // What it looks at counts as used: the fact is asked for, and the question and the system stay.
  askFacts(task, FORMS);
  expect(spot(task, find)!.step.input?.facts).toEqual({ always: ["off"] });
  const kept = tidy(task);
  expect([kept.inputs?.length, Object.values(kept.systems!).map((s) => s.name), kept.most_questions]).toEqual([1, ["Staff", "Local model"], 20]);

  expect(answerKind(ask())).toBe("choose");
  answerWith(ask(), "fields");
  addField(ask());
  expect(ask()).toMatchObject({ fields: [{ key: "f1", kind: "text" }, { key: "f2", kind: "text" }] });
  expect(ask().choose).toBeUndefined();
  answerWith(ask(), "write");
  expect([ask().write, ask().fields]).toEqual([{}, undefined]);

  runForm(task, spot(task, key)!.step, run("action:Staff:close"));
  expect(ask()).toBeUndefined();
  expect(tidy(task).most_questions).toBeUndefined();
});

test("what an AI tool changed in a question to a model is told", () => {
  const seen = (question: string, value: string): Seen => ({ draft: undefined, forms: {}, task: { version: 2, name: "Sort", systems: { m: { integration: "llm", name: "Local model" } },
    steps: [{ key: "a", system: "m", ask_model: { question, look_at: [{ name: "Subject", value: { ask: "q1" } }], choose: [{ value }, { value: "other" }] } }] } });
  expect(changes(seen("What is it?", "access"), seen("What is it?", "access"))).toEqual([]);
  expect(changes(seen("What is it?", "access"), seen("What is it?", "device")).map((c) => c.now).join()).toContain("device");
  const both = changes(seen("What is it?", "access"), seen("Which is it?", "device")).map((c) => c.now).join();
  expect(both).toContain("Which is it?");
  expect(both).toContain("device");
});
