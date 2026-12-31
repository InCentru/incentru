// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A task in words while it is being changed: the names of its lists and values, and its conditions.

import { ruleWords } from "./brake";
import { atKey, formOf, itemOf, lines, lists, pathOf, runs, stepOf, valueOf, walk } from "./edit";
import type { Editing } from "./editing.svelte";
import { parse, parseText, type Node } from "./formula";
import { N_, t, tn } from "./i18n";
import { filled } from "./picked";
import type { OwnTable, OwnTaskFile, OwnTaskFileStep, OwnTaskIf, OwnTaskListAt, OwnTaskShape, OwnTaskValue, OwnTaskWhere, TaskInput } from "./types";

/** Seen is a task with what is known about it. */
export type Seen = Pick<Editing, "task" | "draft" | "forms">;

export const CONDITIONS: [string, string][] = [
  ["is", N_("is")],
  ["is_not", N_("is not")],
  ["contains", N_("contains")],
  ["contains_not", N_("does not contain")],
  ["starts_with", N_("starts with")],
  ["ends_with", N_("ends with")],
  ["empty", N_("is empty")],
  ["not_empty", N_("is not empty")],
  ["more_than", N_("is more than")],
  ["less_than", N_("is less than")],
  ["newer_than_days", N_("is in the last … days")],
  ["older_than_days", N_("is longer ago than … days")],
  ["looks", N_("looks like")],
  ["mail_domain", N_("is an address at")],
];
export const WORDS: Record<string, [string, string][]> = {
  looks: [["number", N_("a number")], ["random", N_("random letters")], ["word and number", N_("a word and a number")], ["word", N_("a word")], ["promotional word", N_("a promotional word")]],
  mail_domain: [["public", N_("a public mail provider")], ["disposable", N_("a throwaway mail provider")], ["own", N_("a domain of its own")]],
};

/** What a step can do with a list, without a system. */
export const LIST_WORK: [string, string, string][] = [
  ["compare", N_("Compare two lists"), N_("Finds what only one of them has, and what is different")],
  ["filter", N_("Keep some of a list"), N_("Only those that meet every condition")],
  ["lookup", N_("Look up each one in another list"), N_("Puts what it found beside each one")],
  ["sort", N_("Sort a list"), N_("By one of its fields")],
  ["unique", N_("Leave out what is there twice"), N_("By one of its fields")],
  ["group", N_("Put a list into groups"), N_("By one of its fields")],
  ["total", N_("Add up a list"), N_("How many there are, and the sum of a field")],
  ["keep", N_("Keep some fields of a list"), N_("Only what a later step needs")],
];

/** plainName is a field's name when nothing gives it a label. */
export const plainName = (path: string): string => {
  const name = path.slice(path.lastIndexOf(".") + 1).replaceAll("_", " ").trim();
  return name.charAt(0).toUpperCase() + name.slice(1);
};

export function fieldName(shape: OwnTaskShape | undefined, path: string): string {
  if (!path) return "";
  const f = shape?.fields.find((x) => x.path === path);
  if (f) return f.in ? `${f.in} · ${f.label}` : f.label;
  for (const l of shape?.lists || []) if (path === l.path) return l.label;
  // A row that was found in another list, as a whole.
  const inside = shape?.fields.find((x) => x.path.startsWith(path + ".") && x.in);
  return inside?.in || plainName(path);
}

/** short is the start of a long text. */
const short = (text: string): string => {
  const line = text.trim().replace(/\s+/g, " ");
  return line.length > 80 ? line.slice(0, 79).trimEnd() + "…" : line;
};

/** stepName is a step in a few words. */
export function stepName(e: Seen, key: string): string {
  const table = e.task.tables?.find((x) => x.key === key);
  if (table) return table.label;
  const s = stepOf(e.task, key);
  if (!s) return t("a step that is gone");
  if (s.list) return s.list.do === "compare" ? t("the comparison") : listName(e, { step: key, list: "items" });
  if (s.watch) return t("Check your systems");
  if (s.ask_model) return short(s.ask_model.question) || t("Ask a model");
  if (s.each && !runs(s)) return t("each of {list}", { list: listName(e, s.each) });
  return e.draft?.steps[key]?.title || s.action || s.task || s.recipe || s.every || key;
}

/** comesFrom is the list a list was made of, before any step sorted it, kept some of it and so on. */
function comesFrom(e: Seen, at: OwnTaskListAt | undefined): OwnTaskListAt | undefined {
  for (let n = 0; at?.step && n < 50; n++) {
    const l = stepOf(e.task, at.step)?.list;
    if (!l || l.do === "compare") break;
    at = l;
  }
  return at;
}

/** listName is a list in a few words: the list it started as, and what was done with it last. */
export function listName(e: Seen, at: OwnTaskListAt | undefined, deep = 0): string {
  if (!at || (!at.step && !at.table)) return "";
  if (at.table) return e.task.tables?.find((x) => x.key === at.table)?.label || at.table;
  const s = stepOf(e.task, at.step!);
  const l = s?.list;
  if (!s) return t("a list that is gone");
  if (!l || deep > 3) {
    const known = e.draft?.steps[s.key]?.gives?.lists.find((x) => x.path === (at.list || ""));
    return known?.label || (l ? t("List") : stepName(e, s.key));
  }
  if (l.do === "compare") {
    switch (at.list) {
      case "only_first": return t("Only in {list}", { list: listName(e, l.first, deep + 1) });
      case "only_second": return t("Only in {list}", { list: listName(e, l.second, deep + 1) });
      case "same": return t("The same in both");
    }
    return t("Different");
  }
  const list = listName(e, comesFrom(e, l), deep + 1);
  if (l.do === "filter") return t("{list}, filtered", { list });
  if (l.do === "group" || l.do === "total") return l.by ? t("{list} by {field}", { list, field: fieldName(itemOfList(e, l), l.by) }) : list;
  if (l.do === "lookup") return t("{list} with {other}", { list, other: listName(e, comesFrom(e, l.in), deep + 1) });
  if (l.do === "sort") return t("{list}, sorted", { list });
  if (l.do === "unique") return t("{list}, each once", { list });
  return t("{list}, some fields", { list });
}

/** itemOfList is what each thing in a list has. */
export function itemOfList(e: Seen, at: OwnTaskListAt | undefined): OwnTaskShape | undefined {
  if (at?.table) return e.draft?.tables[at.table]?.item || { fields: e.task.tables?.find((x) => x.key === at.table)?.columns.map((c) => ({ path: c.key, label: c.label })) || [], lists: [] };
  return at?.step ? e.draft?.steps[at.step]?.gives?.lists.find((l) => l.path === (at.list || ""))?.item : undefined;
}

export function comparedWith(c: { is: string; value?: unknown }): string {
  const kind = valueOf(c.is);
  if (kind === "none") return "";
  const all = (Array.isArray(c.value) ? c.value : c.value === undefined ? [] : [c.value]).map((x) => {
    const word = WORDS[c.is]?.find(([w]) => w === x);
    return word ? t(word[1]) : x === true || x === "yes" ? t("Yes") : x === false || x === "no" ? t("No") : String(x);
  });
  return all.join(t(" or "));
}

/** isWords is a condition without what it looks at. */
export function isWords(c: { is: string; value?: unknown }): string {
  const words = t(CONDITIONS.find(([is]) => is === c.is)?.[1] || c.is);
  const value = comparedWith(c) || (valueOf(c.is) === "none" ? "" : "…");
  return words.includes("…") ? words.replace("…", value) : value ? `${words} ${value}` : words;
}

export const whereWords = (item: OwnTaskShape | undefined, w: OwnTaskWhere): string => `${fieldName(item, w.field) || "…"} ${isWords(w)}`;

/** valueName is a value by its place in a formula. */
export function valueName(e: Seen, key: string, path: string): string {
  const [kind, first, ...rest] = path.split(".");
  if (kind === "today") return t("Today");
  if (kind === "ask") return e.task.inputs?.find((q) => q.key === first)?.label || first;
  if (kind === "item") return fieldName(itemOf(e.task, e.draft, key), [first, ...rest].filter(Boolean).join("."));
  const gives = e.draft?.steps[first]?.gives;
  const at = rest.join(".");
  const direct = gives?.fields.find((f) => f.path === at);
  if (direct) return direct.in ? `${direct.in} · ${direct.label}` : direct.label;
  for (const l of gives?.lists || []) if (at.startsWith(l.path ? l.path + "." : "")) return fieldName(l.item, at.slice(l.path ? l.path.length + 1 : 0));
  return plainName(at);
}

export const ifWords = (e: Seen, key: string, c: OwnTaskIf): string => `${pathOf(c) ? valueName(e, key, pathOf(c)) : "…"} ${isWords(c)}`;

/** nodeWords is a formula in words, as far as its pieces go. */
function nodeWords(e: Seen, key: string, n: Node): string {
  if (n.is === "list") return n.items.map((x) => nodeWords(e, key, x)).join(", ");
  if (n.is === "map") return n.entries.map((x) => x.name).join(", ");
  return n.parts.map((p) => (p.is === "words" ? p.words : p.is === "value" ? `[${valueName(e, key, p.path)}]` : p.text)).join("");
}

const shown = (v: unknown): string => {
  if (Array.isArray(v)) return v.map(shown).join(", ");
  if (v && typeof v === "object") return String((v as Record<string, unknown>).title ?? JSON.stringify(v));
  return v === true ? t("Yes") : v === false ? t("No") : lines(v);
};

/** usual is what a detail gets when it is left out, in words, or "". */
export const usual = (i: TaskInput | undefined): string => {
  const v = i?.default;
  if (v === undefined || v === null || v === "" || (Array.isArray(v) && !v.length)) return "";
  return i?.options?.find((o) => o.value === String(v))?.label || shown(v);
};

/** detailWords is where a detail comes from, in a few words. */
export function detailWords(e: Seen, key: string, v: OwnTaskValue | undefined, i?: TaskInput): string {
  if (!v) return usual(i) || (i?.required ? t("Choose…") : t("Leave empty"));
  if (v.always !== undefined) return shown(v.always);
  if (v.ask) return t("Your answer to “{question}”", { question: valueName(e, key, "ask." + v.ask) });
  if (v.item) return t("{value} from the list", { value: valueName(e, key, "item." + v.item) });
  if (v.from) return t("{value} from “{step}”", { value: valueName(e, key, pathOf(v)), step: stepName(e, v.from.step) });
  if (v.days_ago !== undefined) return v.days_ago ? tn(v.days_ago, "{n} day before it runs", "{n} days before it runs") : t("The day it runs");
  const n = v.text !== undefined ? parseText(v.text) : parse(v.formula || "");
  return (n && nodeWords(e, key, n)) || t("Nothing yet");
}

/** Word is a piece of a sentence: words as they are, or a part a person can choose. */
export interface Word {
  words: string;
  part?: string;
}

/** sentence is what a step does, for the page to fill in the parts: the key of a text, and its parts. */
export function sentence(e: Seen, s: OwnTaskFileStep): { text: string; parts: Record<string, Word> } {
  const hole = (part: string, words: string): Word => ({ part, words: words || t("Choose…") });
  const l = s.list;
  if (l) {
    const item = itemOfList(e, l);
    const by = hole("list.by", fieldName(item, l.by || ""));
    const list = hole("list.of", listName(e, l));
    const names = (all: string[] | undefined) => hole("list.fields", (all || []).map((f) => fieldName(item, f)).join(", "));
    switch (l.do) {
      case "compare": {
        const match = (side: "first" | "second") => l[side]?.formula ? t("a formula") : fieldName(itemOfList(e, l[side]), l[side]?.by || l.by || "");
        const first = match("first"), second = match("second");
        const field = first === second ? first : [first || t("Choose…"), second || t("Choose…")].join(" ↔ ");
        return { text: N_("Compare {first} with {second} by {field}"), parts: { first: hole("list.first", listName(e, l.first)), second: hole("list.second", listName(e, l.second)), field: hole("list.by", field) } };
      }
      case "filter": return { text: N_("Keep those of {list} where {condition}"), parts: { list, condition: hole("list.where", (l.where || []).filter((w) => w.field).map((w) => whereWords(item, w)).join(t(" and "))) } };
      case "lookup": return { text: N_("Look up each of {list} in {other} by {field}"), parts: { list, other: hole("list.in", listName(e, l.in)), field: by } };
      case "sort": return { text: l.down ? N_("Sort {list} by {field}, the last first") : N_("Sort {list} by {field}"), parts: { list, field: by } };
      case "unique": return { text: N_("Keep each {field} of {list} once"), parts: { list, field: by } };
      case "group": return { text: N_("Put {list} into groups by {field}"), parts: { list, field: by } };
      case "total": return l.by ? { text: N_("Add up {fields} of {list} by {field}"), parts: { list, fields: names(l.add), field: by } } : { text: N_("Add up {fields} of {list}"), parts: { list, fields: names(l.add) } };
    }
    return { text: N_("Keep only {fields} of {list}"), parts: { list, fields: names((l.fields || []).map((f) => (typeof f === "string" ? f : f.first))) } };
  }
  if (s.watch) {
    const topics = e.draft?.steps[s.key]?.watch || s.watch.map(plainName);
    return { text: N_("Check your systems: {topics}"), parts: { topics: hole("run", topics.join(", ")) } };
  }
  if (s.ask_model) {
    const name = e.task.systems?.[s.system || ""]?.name || e.draft?.steps[s.key]?.system || "";
    return { text: N_("Ask {model}: {question}"), parts: { model: hole("ask_model", name), question: hole("ask_model", short(s.ask_model.question)) } };
  }
  if (s.each && !runs(s)) return eachSentence(e, s);
  const place = e.draft?.steps[s.key];
  const title = place?.title || (s.recipe || s.every ? e.forms[formOf(e.task, s)]?.title : undefined) || stepName(e, s.key);
  if (s.every) {
    const action = hole("run", title);
    if (s.systems?.length) {
      const names = s.systems.map((k) => e.task.systems?.[k]?.name || k);
      return { text: N_("{action} in {system}"), parts: { action, system: hole("run", names.join(", ")) } };
    }
    return { text: N_("On every system that can: {action}"), parts: { action } };
  }
  if (s.recipe) return { text: "{action}", parts: { action: hole("run", title) } };
  return { text: N_("{action} in {system}"), parts: { action: hole("run", title), system: hole("system", place?.system || e.task.systems?.[s.system || ""]?.name || "") } };
}

/** eachSentence is what a step goes through. */
export function eachSentence(e: Seen, s: OwnTaskFileStep): { text: string; parts: Record<string, Word> } {
  const list: Word = { part: "each", words: listName(e, s.each) || t("Choose…") };
  const where = (s.each?.where || []).filter((w) => w.field).map((w) => whereWords(itemOf(e.task, e.draft, s.key) || itemOfList(e, s.each), w)).join(t(" and "));
  if (where) return { text: N_("For each of {list} where {condition}"), parts: { list, condition: { part: "each.where", words: where } } };
  return { text: N_("For each of {list}"), parts: { list } };
}

/** known says a list is one the step can use. */
export const known = (e: Seen, key: string, at: OwnTaskListAt | undefined): boolean => lists(e.task, e.draft, key).some((l) => atKey(l.at) === atKey(at));

/** Change is a part of a task that is another than it was. Without was it is new, and without now it is gone. */
export interface Change {
  step: string;
  part: string;
  was?: string;
  now?: string;
}

/** told is what a step does as a line of text, with its conditions. */
export function told(e: Seen, s: OwnTaskFileStep): string {
  const { text, parts } = sentence(e, s);
  const line = t(text, Object.fromEntries(Object.entries(parts).map(([k, w]) => [k, w.words])));
  return s.if?.length ? t("Only if {condition}", { condition: s.if.map((c) => ifWords(e, s.key, c)).join(t(" and ")) }) + ": " + line : line;
}

/** differs are the parts of two things that are not the same, as they stand in the file. */
function differs(a: object | undefined, b: object | undefined, keys?: string[]): [string | undefined, string | undefined] {
  const [x, y] = [a, b].map((v) => (v || {}) as Record<string, unknown>);
  const all = (keys || [...new Set([...Object.keys(x), ...Object.keys(y)])]).filter((k) => !same(x[k], y[k]));
  const text = (v: Record<string, unknown>) => all.filter((k) => v[k] !== undefined).map((k) => `${k}: ${raw(v[k])}`).join(", ") || undefined;
  return [text(x), text(y)];
}
/** raw is a value as the file has it, without what says nothing: the order of its parts, and those that are off or empty. */
function raw(v: unknown): string | undefined {
  return JSON.stringify(v, (_, x) => (x && typeof x === "object" && !Array.isArray(x)
    ? Object.fromEntries(Object.entries(x).filter(([k, y]) => ["always", "default", "value"].includes(k) || (y !== false && !(Array.isArray(y) && !y.length))).sort(([a], [b]) => (a < b ? -1 : 1)))
    : x));
}
const same = (a: unknown, b: unknown): boolean => raw(a) === raw(b);

/**
 * changes are what two versions of a task do not share, told as a person reads them. The person
 * decides by this list, so nothing is left out: what the words do not show stands as it is in the file.
 */
export function changes(was: Seen, now: Seen): Change[] {
  const out: Change[] = [];
  const add = (step: string, part: string, a: string | undefined, b: string | undefined): boolean => {
    if (a !== b) out.push({ step, part, ...(a ? { was: a } : {}), ...(b ? { now: b } : {}) });
    return a !== b;
  };
  const keys = (a: { key: string }[] | undefined, b: { key: string }[] | undefined) => [...new Set([...(a || []), ...(b || [])].map((x) => x.key))];
  add("", t("Name"), was.task.name, now.task.name);
  add("", t("Description"), was.task.description, now.task.description);

  for (const k of keys(was.task.inputs, now.task.inputs)) {
    const [a, b] = [was, now].map((e) => e.task.inputs?.find((q) => q.key === k));
    if (same(a, b)) continue;
    const text = (q: typeof a) => q && [q.label, ...(q.required ? [] : [t("optional")]), ...(filled(q.default) ? [shown(q.default)] : [])].join(", ");
    if (!add("", t("Question"), text(a), text(b))) add("", t("Question"), ...differs(a, b));
  }
  const table = (x: OwnTable | undefined) => x && `${x.label}: ${x.columns.map((c) => c.label).join(", ")}`;
  for (const k of keys(was.task.tables, now.task.tables)) {
    const [a, b] = [was, now].map((e) => e.task.tables?.find((x) => x.key === k));
    if (same(a, b)) continue;
    const told = add(k, t("List"), table(a), table(b));
    if (!a || !b) continue;
    if (!same(a.from, b.from)) out.push({ step: k, part: b.label, now: t("It is read another way") });
    else if (!told) add(k, t("List"), ...differs(a, b));
  }

  const steps = (task: OwnTaskFile) => {
    const all = new Map<string, { step: OwnTaskFileStep; place: string }>();
    walk(task, (s, over) => all.set(s.key, { step: s, place: over.map((o) => o.key).join(" ") }));
    return all;
  };
  const [before, after] = [steps(was.task), steps(now.task)];
  for (const [k, { step: s, place }] of after) {
    const old = before.get(k)?.step;
    const inputs = () => {
      const label = (key: string) => now.forms[formOf(now.task, s, now.draft)]?.inputs.find((i) => i.key === key)?.label || key;
      for (const i of new Set([...Object.keys(old?.input || {}), ...Object.keys(s.input || {})])) {
        const [a, b] = [old?.input?.[i], s.input?.[i]];
        if (same(a, b)) continue;
        const text = (e: Seen, v: OwnTaskValue | undefined) => v?.formula || (v && detailWords(e, k, v));
        if (!add(k, label(i), text(was, a), text(now, b))) add(k, label(i), raw(a), raw(b));
      }
    };
    const each = (e: Seen, x: OwnTaskFileStep | undefined) => {
      if (!x?.each || !runs(x)) return undefined;
      const { text, parts } = eachSentence(e, x);
      return t(text, Object.fromEntries(Object.entries(parts).map(([key, w]) => [key, w.words])));
    };
    if (!old) {
      add(k, t("New step"), undefined, told(now, s));
      if (s.ask_model) add(k, t("Step"), ...differs(undefined, s.ask_model));
      add(k, t("Goes through"), undefined, each(now, s));
      inputs();
      continue;
    }
    let seen = add(k, t("Step"), told(was, old), told(now, s));
    seen = add(k, t("Goes through"), each(was, old), each(now, s)) || seen;
    inputs();
    const through = (x: OwnTaskFileStep) => ({ ...x.each, steps: undefined });
    if (!seen) {
      add(k, t("Step"), ...differs(old, s, ["system", "systems", "action", "task", "recipe", "every", "work", "watch", "if", "list", "ask_model"]));
      add(k, t("Goes through"), ...differs(through(old), through(s)));
    } else {
      if (s.list?.do === "compare") add(k, t("Step"), ...differs(old.list, s.list));
      if (s.ask_model || old.ask_model) add(k, t("Step"), ...differs(old.ask_model, s.ask_model));
      add(k, t("Goes through"), ...differs(old.each, s.each, ["only"]));
    }
    add(k, t("Step"), ...differs(old, s, ["optional", "off", "choices"]));
    if (before.get(k)!.place !== place) out.push({ step: k, part: t("Moved"), now: told(now, s) });
  }
  for (const [k, { step }] of before) if (!after.has(k)) add(k, t("Taken out"), told(was, step), undefined);
  const order = (all: typeof before, other: typeof before) => [...all.keys()].filter((k) => other.has(k));
  if (!same(order(before, after), order(after, before)) && !out.some((c) => c.part === t("Moved"))) out.push({ step: "", part: t("Moved"), now: t("The steps run in another order") });

  const stops = (e: Seen) => (e.task.stop_if || []).map(ruleWords).join(", ") || undefined;
  add("", t("When it is too much"), stops(was), stops(now));
  add("", t("Most questions to a model"), was.task.most_questions?.toString(), now.task.most_questions?.toString());
  const [a, b] = [was.task.result, now.task.result];
  add("", t("Result"), a?.columns.map((c) => c.name).join(", "), b?.columns.map((c) => c.name).join(", "));
  if (a && b) {
    add("", t("Result"), ...differs(a, b, ["of"]));
    for (const c of b.columns) {
      const old = a.columns.find((x) => x.name === c.name);
      if (old && !same(old.value, c.value)) add("", `${t("Result")}, ${c.name}`, raw(old.value), raw(c.value));
    }
  }
  return out;
}
