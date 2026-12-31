// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Changing a task: every change is made to the task's file itself, so what the editor shows is what
// is kept. The functions here change the task they are given; History hands them a copy, and keeps
// the one before.

import { paths } from "./formula";
import { filled } from "./picked";
import type {
  OwnTaskAsk, OwnTaskDraft, OwnTaskField, OwnTaskFile, OwnTaskFileStep, OwnTaskIf, OwnTaskListAt, OwnTaskListStep, OwnTaskShape, OwnTaskValue, OwnTaskWhere, TaskForm, TaskInput,
} from "./types";

export const MOST_STEPS = 40;
export const MOST_QUESTIONS = 12;
export const MOST_CONDITIONS = 8;
export const MOST_TABLES = 6;
export const MOST_DEEP = 2;

/** OUTCOMES are the lists a comparison gives that have steps of their own. */
export const OUTCOMES = ["only_first", "different", "only_second", "same"];

export const blank = (): OwnTaskFile => ({ version: 2, name: "", steps: [] });

/** open is the task as the editor works on it: in the newest version, with what an older one leaves unsaid. */
export function open(file: OwnTaskFile): OwnTaskFile {
  const task = structuredClone(file);
  if (task.version !== 2) {
    task.version = 2;
    walk(task, (s) => {
      for (const v of Object.values(s.input || {})) if (v.from) v.from.take ??= "first";
    });
  }
  return task;
}

/** walk visits every step in order, with the steps it is inside, the outermost first. */
export function walk(task: Pick<OwnTaskFile, "steps">, visit: (step: OwnTaskFileStep, over: OwnTaskFileStep[]) => void): void {
  const go = (steps: OwnTaskFileStep[], over: OwnTaskFileStep[]) => {
    for (const s of steps) {
      visit(s, over);
      if (s.each?.steps) go(s.each.steps, [...over, s]);
    }
  };
  go(task.steps, []);
}

/** Spot is where a step stands: its place in the steps around it, and the steps it is inside. */
export interface Spot {
  step: OwnTaskFileStep;
  among: OwnTaskFileStep[];
  at: number;
  over: OwnTaskFileStep[];
}

export function spot(task: OwnTaskFile, key: string): Spot | undefined {
  let found: Spot | undefined;
  walk(task, (step, over) => {
    if (step.key !== key || found) return;
    const among = over.at(-1)?.each?.steps || task.steps;
    found = { step, among, at: among.indexOf(step), over };
  });
  return found;
}

export const stepOf = (task: OwnTaskFile, key: string): OwnTaskFileStep | undefined => spot(task, key)?.step;

/** runs says the step runs something of a system itself. */
export const runs = (s: OwnTaskFileStep): boolean => !!(s.action || s.task || s.recipe || s.every);
/** isBlock says the step goes through a list with steps of its own. */
export const isBlock = (s: OwnTaskFileStep): boolean => !!s.each && !runs(s);

export const count = (task: OwnTaskFile): number => {
  let n = 0;
  walk(task, () => n++);
  return n;
};

function free(letter: string, taken: string[]): string {
  for (let n = 1; ; n++) if (!taken.includes(letter + n)) return letter + n;
}

function newKey(task: OwnTaskFile): string {
  const taken = (task.tables || []).map((x) => x.key);
  walk(task, (s) => taken.push(s.key));
  return free("s", taken);
}

/** keyOf is a key for a column or a table, made of what it is called. */
export function keyOf(name: string, taken: string[]): string {
  const plain = name.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^[^a-z]+|_+$/g, "").slice(0, 28) || "c";
  if (!taken.includes(plain)) return plain;
  for (let n = 2; ; n++) if (!taken.includes(`${plain}_${n}`)) return `${plain}_${n}`;
}

/** slotFor is the key a system has in the task, which it gets when it has none. */
export function slotFor(task: OwnTaskFile, name: string, integration = ""): string {
  const systems = (task.systems ??= {});
  const there = Object.keys(systems).find((k) => systems[k].name === name);
  if (there) return there;
  const slot = free("s", Object.keys(systems));
  systems[slot] = { integration, name };
  return slot;
}

/** formOf is the id of the form of what a step runs, or "" when that is not known here. */
export function formOf(task: OwnTaskFile, s: OwnTaskFileStep, draft?: OwnTaskDraft): string {
  if (s.recipe) return "recipe:" + s.recipe;
  if (s.every) return "word:" + [s.every, ...(s.work || [])].join("+");
  if (!runs(s)) return "";
  const name = task.systems?.[s.system || ""]?.name;
  return name ? (s.task ? `task:${name}:${s.task}` : `action:${name}:${s.action}`) : draft?.steps[s.key]?.form || "";
}

/** run has the step run what the form is of. What it was given before stays where the new one takes it. */
export function run(task: OwnTaskFile, s: OwnTaskFileStep, form: TaskForm): void {
  const [kind, ...rest] = form.id.split(":");
  delete s.system;
  delete s.systems;
  delete s.action;
  delete s.task;
  delete s.recipe;
  delete s.every;
  delete s.watch;
  delete s.ask_model;
  delete s.work;
  delete s.choices;
  if (kind === "recipe") s.recipe = rest.join(":");
  else if (kind === "word") {
    const [word, ...work] = rest[0].split("+");
    s.every = word;
    if (work.length) s.work = work;
  } else {
    s.system = slotFor(task, form.steps_by_system[0]?.system || rest[0]);
    s[kind === "task" ? "task" : "action"] = rest.slice(1).join(":");
  }
  for (const k of Object.keys(s.input || {})) if (!form.inputs.some((i) => i.key === k)) delete s.input![k];
  if (s.input && !Object.keys(s.input).length) delete s.input;
}

/** Where a new step goes: after the step with the key, or at the end of a block, or of the task. */
export interface Where {
  after?: string;
  block?: string;
  /** An outcome of the comparison with the key, which has no steps yet. */
  outcome?: { of: string; list: string };
}

/** put puts a step in its place, and gives it its key. */
export function put(task: OwnTaskFile, s: Omit<OwnTaskFileStep, "key">, where: Where = {}): string {
  let into = task.steps;
  let at = into.length;
  if (where.outcome) {
    const c = spot(task, where.outcome.of);
    if (c) {
      const there = outcomes(task, where.outcome.of);
      const rank = OUTCOMES.indexOf(where.outcome.list);
      const before = there.filter((x) => OUTCOMES.indexOf(x.each!.list || "") <= rank).at(-1) || c.step;
      const block: OwnTaskFileStep = { key: newKey(task), each: { step: where.outcome.of, list: where.outcome.list, steps: [] } };
      c.among.splice(c.among.indexOf(before) + 1, 0, block);
      into = block.each!.steps!;
      at = 0;
    }
  } else if (where.block) {
    const b = stepOf(task, where.block);
    if (b?.each) {
      into = stepsOf(task, b);
      at = into.length;
    }
  } else if (where.after) {
    const a = spot(task, where.after);
    if (a) [into, at] = [a.among, a.at + group(task, a.step).length];
  }
  const key = newKey(task);
  into.splice(at, 0, { ...s, key });
  return key;
}

/** stepsOf are the steps of a block. An action that goes through a list becomes the first of them. */
export function stepsOf(task: OwnTaskFile, b: OwnTaskFileStep): OwnTaskFileStep[] {
  const each = b.each!;
  if (each.steps || !runs(b)) return (each.steps ??= []);
  const { system, action, input } = b;
  const inner: OwnTaskFileStep = { key: newKey(task), system, action, ...(input ? { input } : {}) };
  delete b.system;
  delete b.action;
  delete b.input;
  return (each.steps = [inner]);
}

/** question adds a question and gives its key. */
export function question(task: OwnTaskFile, label: string, type = "text", required = true): string {
  const inputs = (task.inputs ??= []);
  const key = free("q", inputs.map((q) => q.key));
  inputs.push({ key, label, type, ...(required ? { required } : {}) });
  return key;
}

const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);

/** suiting are the questions already asked whose answer a detail can take too. */
export function suiting(task: OwnTaskFile, forms: Forms, key: string, i: TaskInput, draft?: OwnTaskDraft): NonNullable<OwnTaskFile["inputs"]> {
  const values = (x: TaskInput) => (x.options || []).map((o) => o.value);
  const here = stepOf(task, key);
  return (task.inputs || []).filter((q) => {
    if (q.type !== i.type) return false;
    let fits = true;
    walk(task, (s) => {
      for (const [k, v] of Object.entries(s.input || {})) {
        if (v.ask !== q.key || (s === here && k === i.key)) continue;
        const u = forms[formOf(task, s, draft)]?.inputs.find((x) => x.key === k);
        fits &&= !!u && !!u.many === !!i.many && same(u.kinds, i.kinds) && same(values(u), values(i)) && (!i.pick || i.pick === "person" || s.system === here?.system);
      }
    });
    return fits;
  });
}

/** Forms are the forms of what steps run, by id; undefined for one that is not here. */
export type Forms = Record<string, TaskForm | undefined>;

/**
 * addRun adds a step that runs what the form is of. In a block, what it needs is taken from the
 * thing the block is at when that has a value of the same name; outside of one the person is asked,
 * and asked for the same person only once.
 */
export function addRun(task: OwnTaskFile, form: TaskForm, forms: Forms, where: Where = {}, item?: OwnTaskShape): string {
  const key = put(task, {}, where);
  const { step, over } = spot(task, key)!;
  run(task, step, form);
  for (const i of form.inputs) {
    if (!i.required || filled(i.default)) continue;
    const last = (f: OwnTaskField) => f.path.slice(f.path.lastIndexOf(".") + 1);
    // When both rows have a field of this name, let the person choose which one to use.
    const matches = item?.fields.filter((x) => last(x) === i.key && !x.whole);
    const f = over.length ? item?.fields.find((x) => x.path === i.key) || (matches?.length === 1 ? matches[0] : undefined) : undefined;
    if (f && i.type !== "password") (step.input ??= {})[i.key] = { item: f.path };
    if (over.length) continue;
    const again = i.pick === "person" ? suiting(task, { ...forms, [form.id]: form }, key, i)[0]?.key : undefined;
    (step.input ??= {})[i.key] = { ask: again || question(task, i.label, i.type) };
  }
  return key;
}

/** What a question to a model can have. */
export const ASK = { values: 10, choices: 30, fields: 10, words: 1500, longest: 5000, questions: 100, most: 1000 };

export type AnswerKind = "choose" | "fields" | "write";
export const answerKind = (m: OwnTaskAsk): AnswerKind => (m.write ? "write" : m.fields ? "fields" : "choose");

/** answerWith has the model answer in another way. The choices or fields it had are gone, and undo brings them back. */
export function answerWith(m: OwnTaskAsk, kind: AnswerKind): void {
  if (kind === answerKind(m)) return;
  delete m.choose;
  delete m.fields;
  delete m.write;
  if (kind === "write") m.write = {};
  else if (kind === "fields") addField(m);
  else m.choose = [{ value: "" }, { value: "" }];
}

/** addField adds a field with a key of its own, which stays when the person gives it another name. */
export function addField(m: OwnTaskAsk): void {
  const fields = (m.fields ??= []);
  fields.push({ key: free("f", fields.map((f) => f.key)), label: "", kind: "text" });
}

/** addAsk adds a step that asks the model on the connection with the name. */
export function addAsk(task: OwnTaskFile, name: string, integration: string, where: Where = {}): string {
  return put(task, { system: slotFor(task, name, integration), ask_model: { question: "", look_at: [], choose: [{ value: "" }, { value: "" }] } }, where);
}

/** given are all the values a step is given: its details, and what a model looks at. */
export const given = (s: OwnTaskFileStep): OwnTaskValue[] => [...Object.values(s.input || {}), ...(s.ask_model?.look_at || []).map((l) => l.value)];

/** outcomes are the blocks right after a comparison that go through what it found. */
export function outcomes(task: OwnTaskFile, key: string): OwnTaskFileStep[] {
  const c = spot(task, key);
  const out: OwnTaskFileStep[] = [];
  if (!c || c.step.list?.do !== "compare") return out;
  for (const s of c.among.slice(c.at + 1)) {
    if (!isBlock(s) || s.each!.step !== key || !OUTCOMES.includes(s.each!.list || "") || s.if?.length || s.each!.where?.length) break;
    if (out.some((x) => x.each!.list === s.each!.list)) break;
    out.push(s);
  }
  return out;
}

/** group is the step with what always stays right after it: the outcomes of a comparison. */
const group = (task: OwnTaskFile, s: OwnTaskFileStep): OwnTaskFileStep[] => [s, ...outcomes(task, s.key)];

/** groups are the steps around a step, each with what stays with it. */
function groups(task: OwnTaskFile, among: OwnTaskFileStep[]): OwnTaskFileStep[][] {
  const out: OwnTaskFileStep[][] = [];
  for (let n = 0; n < among.length; n += out.at(-1)!.length) out.push(group(task, among[n]));
  return out;
}

/** canMove says there is a step before (-1) or after (1) this one to change places with. */
export function canMove(task: OwnTaskFile, key: string, by: -1 | 1): boolean {
  const s = spot(task, key);
  if (!s) return false;
  const all = groups(task, s.among);
  const at = all.findIndex((g) => g[0] === s.step);
  return at >= 0 && !!all[at + by];
}

export function move(task: OwnTaskFile, key: string, by: -1 | 1): void {
  if (!canMove(task, key, by)) return;
  const s = spot(task, key)!;
  const all = groups(task, s.among);
  const at = all.findIndex((g) => g[0] === s.step);
  [all[at], all[at + by]] = [all[at + by], all[at]];
  s.among.splice(0, s.among.length, ...all.flat());
}

/** remove takes out a step, with the outcomes of a comparison, and an outcome that has no steps left. */
export function remove(task: OwnTaskFile, key: string): void {
  const s = spot(task, key);
  if (!s) return;
  s.among.splice(s.at, group(task, s.step).length);
  const block = s.over.at(-1);
  if (!block || s.among.length) return;
  const b = spot(task, block.key)!;
  if (OUTCOMES.includes(block.each?.list || "") && stepOf(task, block.each?.step || "")?.list?.do === "compare") b.among.splice(b.at, 1);
}

/** At is a list a step can work on or go through. */
export interface At {
  at: OwnTaskListAt;
  /** The list's own name, or "" when the step gives just the one. */
  label: string;
  /** The step or table it is from. */
  from: string;
  item: OwnTaskShape;
}

export const atKey = (x: OwnTaskListAt | undefined): string => (x ? `${x.table ? "table" : "step"} ${x.table || x.step || ""} ${x.list || ""}` : "");

/** before are the steps that have run when the step does, the nearest last. */
export function before(task: OwnTaskFile, key: string): OwnTaskFileStep[] {
  const s = spot(task, key);
  if (!s) return task.steps;
  const out: OwnTaskFileStep[] = [];
  let among = task.steps;
  for (const o of s.over) {
    out.push(...among.slice(0, among.indexOf(o)));
    among = o.each!.steps!;
  }
  return [...out, ...among.slice(0, s.at)];
}

/** lists are the lists the step can use, those of tables first. */
export function lists(task: OwnTaskFile, draft: OwnTaskDraft | undefined, key: string): At[] {
  const out: At[] = [];
  for (const x of task.tables || []) {
    const item = draft?.tables[x.key]?.item;
    out.push({ at: { table: x.key }, label: "", from: x.key, item: item || { fields: x.columns.map((c) => ({ path: c.key, label: c.label })), lists: [] } });
  }
  for (const s of before(task, key)) {
    for (const l of draft?.steps[s.key]?.gives?.lists || []) out.push({ at: { step: s.key, ...(l.path ? { list: l.path } : {}) }, label: l.label, from: s.key, item: l.item });
  }
  return out;
}

/** Source is a value a detail, a condition or a formula of a step can use. */
export interface Source {
  /** Its place in a formula: item.name, ask.key, steps.key.name or today. */
  path: string;
  label: string;
  /** The step it is from; "" for the thing the step runs for, and "?" for an answer. */
  from: string;
  field: OwnTaskField;
  /** There can be several, and only a detail that says so takes them all. */
  many?: boolean;
}

/** itemOf is what each thing has that the step runs for. */
export function itemOf(task: OwnTaskFile, draft: OwnTaskDraft | undefined, key: string): OwnTaskShape | undefined {
  const s = spot(task, key);
  if (!s) return undefined;
  const block = runs(s.step) && s.step.each ? s.step : s.over.at(-1);
  if (!block) return undefined;
  return draft?.steps[block.key]?.item || lists(task, draft, block.key).find((l) => atKey(l.at) === atKey(block.each))?.item;
}

/** sources are the values the step can use: of its thing, from earlier steps, and the person's answers. */
export function sources(task: OwnTaskFile, draft: OwnTaskDraft | undefined, key: string): Source[] {
  const out: Source[] = [];
  const add = (shape: OwnTaskShape | undefined, from: string, prefix: string, many: boolean, deep: number) => {
    for (const f of shape?.fields || []) out.push({ path: prefix + f.path, label: f.in ? `${f.in} · ${f.label}` : f.label, from, field: f, many });
    if (deep) for (const l of shape?.lists || []) add(l.item, from, prefix + (l.path ? l.path + "." : ""), true, deep - 1);
  };
  add(itemOf(task, draft, key), "", "item.", false, 1);
  for (const s of before(task, key).reverse()) if (!s.each) add(draft?.steps[s.key]?.gives, s.key, `steps.${s.key}.`, false, 1);
  for (const q of task.inputs || []) {
    if (q.type !== "password") out.push({ path: "ask." + q.key, label: q.label, from: "?", field: { path: q.key, label: q.label, number: q.type === "number", yes_no: q.type === "yes_no" } });
  }
  return out;
}

/** pathOf is the place of a value in a formula, or "" for one that is worked out or always the same. */
export function pathOf(v: Pick<OwnTaskValue, "ask" | "from" | "item"> | undefined): string {
  if (v?.ask) return "ask." + v.ask;
  if (v?.from) return `steps.${v.from.step}.${v.from.value}`;
  return v?.item ? "item." + v.item : "";
}

/** valueAt is a detail or a condition's value from its place in a formula. */
export function valueAt(path: string): Pick<OwnTaskValue, "ask" | "from" | "item"> {
  const [kind, first, ...rest] = path.split(".");
  if (kind === "ask") return { ask: first };
  if (kind === "steps") return { from: { step: first, value: rest.join(".") } };
  return { item: [first, ...rest].join(".") };
}

/** reads are the places of the values that a detail uses. */
export const reads = (v: OwnTaskValue): string[] => (v.text !== undefined || v.formula !== undefined ? paths(v) : [pathOf(v)].filter(Boolean));

/**
 * askFacts has earlier steps ask for the facts that later ones use: an action gives a fact only when
 * its input names it.
 */
export function askFacts(task: OwnTaskFile, forms: Forms, draft?: OwnTaskDraft): void {
  const use = (key: string, path: string, deep = 0): void => {
    const s = stepOf(task, key);
    if (!s || deep > MOST_STEPS) return;
    if (s.list) {
      const l = s.list;
      const [head, ...rest] = path.split(".");
      const has = (x: OwnTaskListAt | undefined, field: string[]) => {
        if (x?.step && field.length) use(x.step, [x.list, ...field].filter(Boolean).join("."), deep + 1);
      };
      if (l.do !== "compare") {
        if (rest[0] === (l.as || "match") && l.in) has(l.in, rest.slice(1));
        else has(l, rest);
      } else if (head === "only_first") has(l.first, rest);
      else if (head === "only_second") has(l.second, rest);
      else if (rest[0] === "first" || rest[0] === "second") has(l[rest[0]], rest.slice(1));
      return;
    }
    const fact = s.each ? undefined : forms[formOf(task, s, draft)]?.outputs?.find((x) => x.path === path)?.fact;
    if (!fact) return;
    const now = s.input?.[fact];
    if (now && now.always === undefined) return; // an answer or an earlier step says which
    const names = Array.isArray(now?.always) ? now.always : [];
    const name = path.slice(path.lastIndexOf(".") + 1);
    if (!names.includes(name)) (s.input ??= {})[fact] = { always: [...names, name] };
  };
  const at = (x: OwnTaskListAt | undefined, field: string | undefined) => {
    if (x?.step && field) use(x.step, [x.list, field].filter(Boolean).join("."));
  };
  walk(task, (s, over) => {
    const block = s.each && runs(s) ? s : over.at(-1);
    const read = (path: string, item: OwnTaskListAt | undefined) => {
      const [kind, ...rest] = path.split(".");
      if (kind === "item") at(item, rest.join("."));
      else if (kind === "steps") use(rest[0], rest.slice(1).join("."));
    };
    for (const v of given(s)) for (const p of reads(v)) read(p, block?.each);
    for (const c of s.if || []) read(pathOf(c), over.at(-1)?.each);
    for (const w of s.each?.where || []) at(s.each, w.field);
    const l = s.list;
    if (!l) return;
    if (l.do === "compare") {
      for (const side of ["first", "second"] as const) {
        const x = l[side];
        if (x?.formula) for (const p of paths(x)) read(p, x);
        else at(x, x?.by || l.by);
        for (const f of l.fields || []) at(x, typeof f === "string" ? f : f[side]);
      }
      return;
    }
    for (const w of l.where || []) at(l, w.field);
    for (const f of [l.by, ...(l.add || []), ...(l.fields || []).map((x) => (typeof x === "string" ? x : x.first))]) at(l, f);
    at(l.in, l.in?.by);
  });
}

/** tidy is the task as it is kept: without the systems and questions nothing uses, and what was left empty. */
export function tidy(from: OwnTaskFile): OwnTaskFile {
  const task = structuredClone(from);
  const asked = new Set<string>();
  const systems = new Set<string>();
  let asks = false;
  const ask = (v: OwnTaskValue) => reads(v).forEach((p) => p.startsWith("ask.") && asked.add(p.split(".")[1]));
  walk(task, (s) => {
    for (const k of [s.system, ...(s.systems || []), ...Object.keys(s.choices || {}).map((c) => c.slice(0, c.indexOf("/")))]) if (k) systems.add(k);
    given(s).forEach(ask);
    asks ||= !!s.ask_model;
    s.if?.forEach(ask);
    for (const side of [s.list?.first, s.list?.second]) if (side?.formula) ask({ formula: side.formula });
    if (s.if && !s.if.length) delete s.if;
    if (s.each?.where && !s.each.where.length) delete s.each.where;
    if (s.input && !Object.keys(s.input).length) delete s.input;
  });
  for (const x of task.tables || []) {
    if (x.from?.system) systems.add(x.from.system);
    Object.values(x.from?.input || {}).forEach(ask);
  }
  task.result?.columns.forEach((c) => ask(c.value));
  task.name = task.name.trim();
  task.description = task.description?.trim() || undefined;
  task.systems = Object.fromEntries(Object.entries(task.systems || {}).filter(([k]) => systems.has(k)));
  task.inputs = task.inputs?.filter((q) => asked.has(q.key));
  if (!Object.keys(task.systems).length) delete task.systems;
  if (!task.description) delete task.description;
  if (!task.inputs?.length) delete task.inputs;
  if (!task.tables?.length) delete task.tables;
  if (!task.stop_if?.length) delete task.stop_if;
  if (!asks) delete task.most_questions;
  if (!task.result?.columns.length) delete task.result;
  return task;
}

/** What a condition compares with: nothing, one number, or one or more texts. */
export const valueOf = (is: string): "none" | "number" | "days" | "texts" =>
  is === "empty" || is === "not_empty" ? "none" : is === "more_than" || is === "less_than" ? "number" : /_than_days$/.test(is) ? "days" : "texts";

/** lines are the values of a condition, one on each line. */
export const lines = (v: unknown): string => (Array.isArray(v) ? v : v === undefined ? [] : [v]).map(String).join("\n");

/** setValue keeps what a person wrote for a condition; nothing written is no value. */
export function setValue(c: OwnTaskWhere | OwnTaskIf, text: string): void {
  if (valueOf(c.is) === "texts") {
    const all = text.split("\n").map((x) => x.trim()).filter(Boolean);
    c.value = all.length > 1 ? all : all[0];
  } else {
    const n = text.trim() ? Number(text.replace(",", ".")) : NaN;
    c.value = Number.isNaN(n) ? undefined : n;
  }
  if (c.value === undefined) delete c.value;
}

/** newList is a step that works on a list, with nothing chosen but what it does. */
export function newList(what: string, all: At[]): OwnTaskListStep {
  if (what === "compare") return { do: what, first: { ...all[0]?.at }, second: { ...all[1]?.at }, fields: [] };
  const out: OwnTaskListStep = { ...all[0]?.at, do: what };
  if (what === "filter") out.where = [{ field: "", is: "is" }];
  if (what === "keep") out.fields = [];
  if (what === "total") out.add = [];
  if (what === "lookup") out.in = { ...all[1]?.at, by: "" };
  return out;
}

/** History is a task with the ones before each change, to go back to. */
export class History {
  private past: { task: OwnTaskFile; what: string }[] = [];
  private next: OwnTaskFile[] = [];

  constructor(public task: OwnTaskFile) {}

  /** change makes a change to a copy. Changes to the same thing one after another, as when a person types, are one. */
  change(edit: (task: OwnTaskFile) => void, what = ""): OwnTaskFile {
    const task = structuredClone(this.task);
    edit(task);
    if (same(task, this.task)) return this.task;
    if (!what || this.past.at(-1)?.what !== what || this.next.length) this.past.push({ task: this.task, what });
    if (this.past.length > 200) this.past.shift();
    this.next = [];
    return (this.task = task);
  }
  /** settle says the next change is one of its own. */
  settle(): void {
    const last = this.past.at(-1);
    if (last) last.what = "";
  }
  get canUndo(): boolean {
    return this.past.length > 0;
  }
  get canRedo(): boolean {
    return this.next.length > 0;
  }
  undo(): OwnTaskFile {
    const was = this.past.pop();
    if (was) {
      this.next.push(this.task);
      this.task = was.task;
      this.settle();
    }
    return this.task;
  }
  redo(): OwnTaskFile {
    const then = this.next.pop();
    if (then) {
      this.past.push({ task: this.task, what: "" });
      this.task = then;
    }
    return this.task;
  }
}

/** groupsOf are the values by where they are from, each place once and each value in it once. */
export function groupsOf(all: Source[]): { from: string; list: Source[] }[] {
  const out = new Map<string, Source[]>();
  const seen = new Set<string>();
  for (const s of all) {
    if (seen.has(s.path)) continue;
    seen.add(s.path);
    out.set(s.from, [...(out.get(s.from) || []), s]);
  }
  return [...out].map(([from, list]) => ({ from, list }));
}
