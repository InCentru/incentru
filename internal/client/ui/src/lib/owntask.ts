// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A task a person makes, as its editor shows it, and back. Nothing the editor can't show is lost:
// a step that cannot run here is kept as it is written.

import { filled, sent } from "./picked";
import type { FindItem, OwnTask, OwnTaskFile, OwnTaskFileStep, OwnTaskValue, TaskForm, TaskInput, TaskOutput } from "./types";

/** What the editor and the file hold at most. */
export const MOST_STEPS = 12;
export const MOST_QUESTIONS = 12;

/** Something the task asks for each time. */
export interface Question {
  key: string;
  label: string;
  type: string;
  required: boolean;
  preset?: unknown;
}

/** Where a detail of a step comes from. */
export type Detail =
  | { kind: "always"; value: unknown }
  | { kind: "ask"; question: string }
  /** step is "" and value "" until one is chosen. */
  | { kind: "from"; step: string; value: string; all: boolean };

export interface Step {
  key: string;
  /** The form of what it runs; none when that cannot run here. */
  form?: TaskForm;
  optional: boolean;
  off: boolean;
  /** Whether it runs on each system, for a step that can run on several. */
  systems: Record<string, boolean>;
  /** The step's own optional steps, by the ids its form gives them. */
  choices: Record<string, boolean>;
  details: Record<string, Detail>;
  /** The step as it was written. */
  base?: OwnTaskFileStep;
}

export interface Model {
  name: string;
  description: string;
  questions: Question[];
  steps: Step[];
  base?: OwnTaskFile;
}

export const blank = (): Model => ({ name: "", description: "", questions: [], steps: [] });

/** free is the first of s1, s2, ... that is not taken. */
function free(letter: string, taken: string[]): string {
  for (let n = 1; ; n++) if (!taken.includes(letter + n)) return letter + n;
}

const systemsOf = (f?: TaskForm): string[] => [...new Set((f?.steps_by_system || []).map((s) => s.system))];
const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);

/** toItem turns a picked person or thing, as a task keeps it, into what the picker shows. */
function toItem(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(toItem);
  if (!v || typeof v !== "object") return v;
  const m = v as Record<string, unknown>;
  const text = (x: unknown) => (x === undefined ? "" : String(x));
  const id = text(m.person ?? m.id);
  const item: FindItem = { kind: m.person !== undefined ? "person" : text(m.kind), id, title: text(m.title) || id };
  if (m.system) item.system = text(m.system);
  if (Array.isArray(m.accounts)) item.accounts = m.accounts.map(text);
  return item;
}

/** toField turns a kept value into what the detail's field shows. */
function toField(i: TaskInput, v: unknown): unknown {
  if (i.pick) return toItem(v);
  if (i.type === "list" && Array.isArray(v)) return v.join("\n");
  return v;
}

/** toValue turns what a detail's field holds into the value kept. */
function toValue(i: TaskInput, v: unknown): unknown {
  if (!filled(v)) return undefined;
  if (i.pick) return typeof v === "object" ? sent(i, v) : v;
  if (i.type === "number") return Number(String(v).replace(",", "."));
  if (i.type === "list" && typeof v === "string") return v.split("\n").map((x) => x.trim()).filter(Boolean);
  return v;
}

/** toModel reads a task for the editor. forms are the forms of what its steps run, by id. */
export function toModel(own: OwnTask, forms: Record<string, TaskForm | undefined>): Model {
  const t = own.task;
  const conn = (slot: string) => t.systems?.[slot]?.name || "";
  return {
    name: t.name,
    description: t.description || "",
    questions: (t.inputs || []).map((q) => ({ key: q.key, label: q.label, type: q.type, required: !!q.required, preset: q.default })),
    steps: t.steps.map((s, n) => {
      const form = forms[own.forms[n]];
      const step: Step = { key: s.key, form, optional: !!(s.optional || s.off), off: !!s.off, systems: {}, choices: {}, details: {}, base: s };
      for (const name of systemsOf(form)) step.systems[name] = !s.systems?.length || s.systems.some((slot) => conn(slot) === name);
      for (const st of (form?.steps_by_system || []).flatMap((x) => x.steps)) if (st.optional) step.choices[st.id] = st.on;
      for (const [k, on] of Object.entries(s.choices || {})) {
        const at = k.indexOf("/");
        step.choices[conn(k.slice(0, at)) + k.slice(at)] = on;
      }
      for (const [k, v] of Object.entries(s.input || {})) {
        const i = form?.inputs.find((x) => x.key === k);
        if (v.ask) step.details[k] = { kind: "ask", question: v.ask };
        else if (v.from) step.details[k] = { kind: "from", step: v.from.step, value: v.from.value, all: v.from.take === "all" };
        else step.details[k] = { kind: "always", value: i ? toField(i, v.always) : v.always };
      }
      return step;
    }),
    base: t,
  };
}

/** toTask writes the task as it is kept. A system is given by its name; one a step that cannot run here needs stays as it was. */
export function toTask(m: Model): OwnTaskFile {
  const systems: NonNullable<OwnTaskFile["systems"]> = {};
  const before = m.base?.systems || {};
  const keep = (slot: string) => {
    systems[slot] = before[slot];
    return slot;
  };
  for (const s of m.steps) if (!s.form) for (const slot of [s.base?.system, ...(s.base?.systems || [])]) if (slot) keep(slot);
  const slotFor = (name: string): string => {
    const there = Object.keys(systems).find((k) => systems[k].name === name);
    if (there) return there;
    const known = Object.keys(before).find((k) => before[k].name === name);
    const slot = known || free("s", [...Object.keys(systems), ...Object.keys(before)]);
    systems[slot] = { integration: known ? before[known].integration : "", name };
    return slot;
  };
  const asked = new Set<string>();
  const must = new Set<string>();
  const steps = m.steps.map((s): OwnTaskFileStep => {
    const out: OwnTaskFileStep = { key: s.key };
    if (!s.form) {
      Object.assign(out, s.base);
      for (const v of Object.values(s.base?.input || {})) if (v.ask) asked.add(v.ask);
    } else {
      const [kind, ...rest] = s.form.id.split(":");
      const names = systemsOf(s.form);
      const on = names.filter((n) => s.systems[n] !== false);
      if (kind === "recipe") {
        out.recipe = rest.join(":");
        // Every system that can, unless the person chose among them.
        if (s.base?.systems?.length || on.length < names.length) out.systems = on.map(slotFor);
      } else {
        out.system = slotFor(names[0]);
        out[kind === "task" ? "task" : "action"] = rest.slice(1).join(":");
      }
      for (const sys of s.form.steps_by_system) {
        if (!on.includes(sys.system)) continue;
        for (const st of sys.steps) {
          const chosen = s.choices[st.id];
          if (!st.optional || chosen === undefined || chosen === st.on || (st.admin && chosen)) continue;
          out.systems = out.recipe && !out.systems ? on.map(slotFor) : out.systems;
          (out.choices ??= {})[slotFor(sys.system) + st.id.slice(st.id.lastIndexOf("/"))] = chosen;
        }
      }
      for (const i of s.form.inputs) {
        const d = s.details[i.key];
        let v: OwnTaskValue | undefined;
        if (d?.kind === "ask") {
          v = { ask: d.question };
          asked.add(d.question);
          if (i.required) must.add(d.question);
        } else if (d?.kind === "from") {
          v = { from: { step: d.step, value: d.value, ...(d.all ? { take: "all" } : {}) } };
        } else if (d) {
          const value = toValue(i, d.value);
          if (value !== undefined) v = { always: value };
        }
        if (v) (out.input ??= {})[i.key] = v;
      }
    }
    delete out.optional;
    delete out.off;
    if (s.optional) out[s.off ? "off" : "optional"] = true;
    return out;
  });
  const inputs = m.questions
    .filter((q) => asked.has(q.key))
    .map((q) => ({
      key: q.key,
      label: q.label.trim(),
      type: q.type,
      ...(q.required || must.has(q.key) ? { required: true } : {}),
      ...(filled(q.preset) ? { default: q.preset } : {}),
    }));
  return {
    name: m.name.trim(),
    ...(m.description.trim() ? { description: m.description.trim() } : {}),
    systems,
    ...(inputs.length ? { inputs } : {}),
    steps,
  };
}

/** One value an earlier step gives. */
export interface Source {
  step: string;
  /** The step's place, from 1. */
  n: number;
  title: string;
  output: TaskOutput;
}

/** onOne is the one system the step runs on, or "". */
const onOne = (s: Step): string => {
  const names = systemsOf(s.form);
  return names.length === 1 ? names[0] : "";
};

/**
 * sources are the values of earlier steps a detail of step n can take. Something picked is known
 * by an id that means something else in another system, so only a person's email address goes
 * from one to another.
 */
export function sources(m: Model, n: number, i: TaskInput): Source[] {
  if (i.type === "period" || i.type === "password") return [];
  const here = onOne(m.steps[n]);
  return m.steps.slice(0, n).flatMap((s, at) => {
    const there = here && onOne(s) === here;
    return (s.form?.outputs || [])
      .filter((o) => !i.pick || there || (i.pick === "person" && /mail/i.test(o.path.slice(o.path.lastIndexOf(".") + 1))))
      .map((output) => ({ step: s.key, n: at + 1, title: s.form!.title, output }));
  });
}

/** takesAll says a detail can take every value found, not only the first. */
export const takesAll = (i: TaskInput): boolean => !!i.many || i.type === "list";

/** uses are the details a question fills in. */
function uses(m: Model, question: string): { step: Step; input: TaskInput }[] {
  return m.steps.flatMap((step) =>
    (step.form?.inputs || [])
      .filter((i) => {
        const d = step.details[i.key];
        return d?.kind === "ask" && d.question === question;
      })
      .map((input) => ({ step, input })),
  );
}

/** suiting are the questions already asked whose answer a detail of step n can take too. */
export function suiting(m: Model, n: number, i: TaskInput): Question[] {
  const values = (x: TaskInput) => (x.options || []).map((o) => o.value);
  return m.questions.filter((q) => {
    if (q.type !== i.type) return false;
    const others = uses(m, q.key).filter((u) => u.step !== m.steps[n] || u.input.key !== i.key);
    return others.length > 0 && others.every((u) =>
      !!u.input.many === !!i.many && same(u.input.kinds, i.kinds) && same(values(u.input), values(i)) &&
      (!i.pick || i.pick === "person" || same(systemsOf(u.step.form), systemsOf(m.steps[n].form))));
  });
}

/** newQuestion adds a question for the detail and returns its key. */
export function newQuestion(m: Model, i: TaskInput): string {
  const key = free("q", m.questions.map((q) => q.key));
  m.questions.push({ key, label: i.label, type: i.type, required: i.required });
  return key;
}

/** addStep adds a step that runs what the form is of. What it must have is asked for; the same person is asked for once. */
export function addStep(m: Model, form: TaskForm): void {
  const step: Step = { key: free("s", m.steps.map((s) => s.key)), form, optional: false, off: false, systems: {}, choices: {}, details: {} };
  for (const name of systemsOf(form)) step.systems[name] = true;
  for (const st of form.steps_by_system.flatMap((s) => s.steps)) if (st.optional) step.choices[st.id] = st.on;
  m.steps.push(step);
  const n = m.steps.length - 1;
  for (const i of form.inputs) {
    if (!i.required || filled(i.default)) continue;
    const again = i.pick === "person" ? suiting(m, n, i)[0]?.key : undefined;
    m.steps[n].details[i.key] = { kind: "ask", question: again || newQuestion(m, i) };
  }
}

/** Something a step no longer has, because the step it came from is not before it any more. */
export interface Lost {
  step: string;
  label: string;
}

/** settle clears each detail that comes from a step that is not before it, and says which. */
function settle(m: Model): Lost[] {
  const lost: Lost[] = [];
  m.steps.forEach((s, n) => {
    const before = m.steps.slice(0, n).map((x) => x.key);
    for (const [k, d] of Object.entries(s.details)) {
      if (d.kind !== "from" || !d.step || before.includes(d.step)) continue;
      const i = s.form?.inputs.find((x) => x.key === k);
      s.details[k] = { kind: "from", step: "", value: "", all: false };
      lost.push({ step: s.form?.title || s.key, label: i?.label || k });
    }
  });
  return lost;
}

export function move(m: Model, n: number, by: number): Lost[] {
  const to = n + by;
  if (to < 0 || to >= m.steps.length) return [];
  [m.steps[n], m.steps[to]] = [m.steps[to], m.steps[n]];
  return settle(m);
}

export function remove(m: Model, n: number): Lost[] {
  m.steps.splice(n, 1);
  return settle(m);
}

/** Why a task cannot be saved yet; step is its place, from 1. */
export type Missing =
  | { what: "name" | "steps" | "questions" }
  | { what: "label" }
  | { what: "gone" | "systems"; step: number }
  | { what: "detail"; step: number; label: string };

/** missing is the first thing left to fill in, or nothing. */
export function missing(m: Model): Missing | undefined {
  if (!m.name.trim()) return { what: "name" };
  if (!m.steps.length) return { what: "steps" };
  for (const [at, s] of m.steps.entries()) {
    const step = at + 1;
    if (!s.form) return { what: "gone", step };
    if (!Object.values(s.systems).some(Boolean)) return { what: "systems", step };
    for (const i of s.form.inputs) {
      const d = s.details[i.key];
      const empty = !d || (d.kind === "always" ? !filled(d.value) : d.kind === "from" && !d.value);
      if (empty && (d?.kind === "from" || (i.required && !filled(i.default)))) return { what: "detail", step, label: i.label };
    }
  }
  const asked = m.questions.filter((q) => uses(m, q.key).length);
  if (asked.some((q) => !q.label.trim())) return { what: "label" };
  if (asked.length > MOST_QUESTIONS) return { what: "questions" };
  return undefined;
}
