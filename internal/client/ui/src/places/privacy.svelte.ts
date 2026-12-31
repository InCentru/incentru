// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the AI may see: the choices being edited, the rules that follow from them and the preview
// of what the AI gets. The parts of the Privacy screen read and change this one place.

import { api } from "../lib/api";
import { N_, t } from "../lib/i18n";

export interface Preset { key: string; title: string; help: string; allowed: boolean; rules: Record<string, string> }
export interface Exception { field: string; rule: string; connection: string }
export interface ClassChoice { field: string; class: string; connection: string }
export interface ClassRule { class: string; rule: string; connection: string }
export interface Flow { from: string; to: string; kinds: string[] }
export interface Control { title: string; help?: string; fields: string[]; rules: string[]; default?: string }
export interface Recommended {
  preset: string;
  rules: Record<string, string>;
  why?: Record<string, string>;
  exceptions: { field: string; rule: string }[];
  class_rules: { class: string; rule: string }[];
}
export interface System {
  name: string;
  connector: string;
  connector_name?: string;
  logo?: string;
  recommended?: Recommended;
  controls?: Control[];
  /** It lists people, so its example is one of them. */
  people?: boolean;
}
export interface Evidence { source: string; class: string; why?: string }
export interface FieldRow {
  connection: string;
  field: string;
  class: string;
  source?: string;
  why?: string;
  rule?: string;
  rules?: string[];
  rule_by?: string;
  new?: boolean;
  suggest?: string;
  suggest_why?: string;
  evidence?: Evidence[];
  type?: string;
  description?: string;
  kind?: string;
}
export interface TextField { field: string; in_force: string; choices: Record<string, unknown> }
export interface Masking {
  level: string;
  plain?: string[];
  exceptions?: { field: string; rule: string; connection?: string }[];
  flows?: Flow[];
  classes?: { field: string; class: string; connection?: string }[];
  class_rules?: { class: string; rule: string; connection?: string }[];
  connections?: System[];
  presets?: Preset[];
  class_info?: { class: string; title: string; why: string }[];
  class_names?: string[];
  kinds?: string[];
  text?: string[];
  floor?: string;
  enrolled?: boolean;
  fields?: FieldRow[];
}
export interface LocalModel { set: boolean; url?: string; model?: string; has_key?: boolean; tried?: unknown; sample?: string; took_ms?: number }
export interface Preview {
  example?: Record<string, unknown>;
  masked?: Record<string, unknown>;
  texts?: TextField[];
  fields?: FieldRow[];
}
/** A few records read from a system, or why there are none and what to do about it. */
export interface Sample { system: string; people: boolean; took_ms: number; records: Record<string, unknown>[]; problem?: string; advice?: string; details?: string }

export const RULES: [string, string][] = [
  ["never", N_("Left out")], ["standin", N_("Hidden")], ["hints", N_("Hidden, with hints")],
  ["summary", N_("Summary")], ["record", N_("Names replaced")], ["real", N_("Shown")],
];
export const RULE_RANK: Record<string, number> = { never: 0, standin: 1, hints: 2, summary: 3, record: 4, real: 5 };
export const RULE_HELP: Record<string, string> = {
  never: N_("Left out of what the AI gets."),
  standin: N_("Replaced by a stand-in such as [name 1]."),
  hints: N_("The AI gets a placeholder, facts such as the kind of mail provider or the shape of a login, and possible signs of spam. These signs are not proof."),
  summary: N_("A short summary written on this computer by a local model, names replaced."),
  record: N_("Shown, with the names the record holds replaced by placeholders."),
  real: N_("Shown as it is."),
};
/** The kinds of field a preset decides, strictest first. */
export const RULED = ["personal", "identifier", "text", "organisational"];
export const FLOOR_PRESET: Record<string, string> = { layout: "hide-everything", masked: "hide-people", real: "show-everything" };
export const TEXT_RULES = RULES.filter(([rule]) => rule !== "never" && rule !== "hints");
export const NOTES: Record<string, string> = {
  layout: N_("The AI gets the count and the field names. It can still count, compare and plan, then act through incentru."),
  masked: N_("Long lists are sent compact: the count, the field names and the first 20 rows."),
  real: N_("Every value except secrets goes to the AI tool and to whichever model it uses."),
};
/** Why a field's rule is not the owner's to loosen on one system. */
export const RULE_BY: Record<string, string> = {
  "every-system": N_("set for every system"),
  class: N_("set for this kind of field"),
  floor: N_("this computer’s minimum"),
  credential: N_("passwords and keys are never sent"),
};
const CLASSES: Record<string, string> = {
  credential: N_("Password or key"), personal: N_("About a person"), identifier: N_("Login or id"),
  text: N_("Text people wrote"), organisational: N_("Plain field"),
};
const SOURCES: Record<string, string> = {
  "built-in": N_("Built in"), connector: N_("Connector"), schema: N_("The system’s field list"),
  you: N_("You"), values: N_("Its values"), model: N_("Local model"),
};
export const ruleLabel = (rule: string) => t(Object.fromEntries(RULES)[rule] || rule);
export const className = (cls: string) => t(CLASSES[cls] || cls);
export const sourceName = (src: string) => t(SOURCES[src] || src);
export const loose = (rule: string) => rule === "record" || rule === "real";
export const allClasses = () => Object.keys(CLASSES);

export const p = $state({
  m: null as Masking | null,
  lm: { set: false } as LocalModel,
  level: "",
  plain: [] as string[],
  exceptions: [] as Exception[],
  flows: [] as Flow[],
  classes: [] as ClassChoice[],
  classRules: [] as ClassRule[],
  systems: [] as System[],
  fields: [] as FieldRow[],
  sel: "",
  dirty: false,
  preview: null as Preview | null,
  previewError: "",
  sample: null as Sample | null,
  recordIdx: 0,
  /** The example is shown as the AI gets it, and not as it is on this computer. */
  ai: false,
});

/** load takes the saved choices from the answer of the Client. */
export function load(v: Masking) {
  p.m = v;
  p.systems = v.connections || [];
  p.fields = v.fields || [];
  p.level = v.level;
  p.plain = (v.plain || []).slice();
  p.exceptions = (v.exceptions || []).map((e) => ({ field: e.field, rule: e.rule, connection: e.connection || "" }));
  p.flows = (v.flows || []).map((f) => ({ from: f.from, to: f.to, kinds: (f.kinds || []).slice() }));
  p.classes = (v.classes || []).map((c) => ({ field: c.field, class: c.class, connection: c.connection || "" }));
  p.classRules = (v.class_rules || []).map((r) => ({ class: r.class, rule: r.rule, connection: r.connection || "" }));
}

export const presets = () => p.m?.presets || [];
export const presetTitle = (key: string) => presets().find((x) => x.key === key)?.title || key;
export const names = () => p.systems.map((c) => c.name);
export const body = () => ({ level: p.level, plain: p.plain, exceptions: p.exceptions, flows: p.flows, classes: p.classes, class_rules: p.classRules });

/** levelRule is the rule a field of class cls gets from the level alone. */
export const levelRule = (cls: string) =>
  cls === "credential" ? "never" : p.level === "real" || (p.level === "masked" && cls === "organisational") ? "real" : "standin";

/** classRuleOn is the rule a field of class cls gets on system conn ("" for every system) before its own exceptions. */
export function classRuleOn(cls: string, conn: string): string {
  if (cls === "credential") return "never";
  const own = conn && p.classRules.find((r) => r.class === cls && r.connection === conn);
  if (own) return own.rule;
  const every = p.classRules.find((r) => r.class === cls && !r.connection);
  return every ? every.rule : levelRule(cls);
}

/** presetOf is the preset system conn follows, or the nearest one, and whether it follows it exactly. */
export function presetOf(conn: string): [string, boolean] {
  let best: Preset | null = null;
  let bestN = RULED.length + 1;
  for (const x of presets()) {
    const n = RULED.filter((c) => classRuleOn(c, conn) !== x.rules[c]).length;
    if (n < bestN) { best = x; bestN = n; }
  }
  return [best ? best.key : "", bestN === 0];
}

/** floorRule is the loosest rule this computer's minimum allows for class cls. */
export const floorRule = (cls: string) => {
  const floor = p.m?.floor;
  return !floor || floor === "real" ? "real" : floor === "masked" && cls === "organisational" ? "real" : "standin";
};

let timer: ReturnType<typeof setTimeout> | undefined;
let seq = 0;

export const shownRecord = () => (p.sample && p.sample.system === p.sel && p.sample.records.length ? p.sample.records[p.recordIdx] : null);

/** runPreview asks what the AI would get under the choices as they are now. */
export async function runPreview() {
  const mine = ++seq;
  try {
    const rec = shownRecord();
    const got = await api<Preview>("POST", "/api/masking/preview", Object.assign(body(), { connection: p.sel }, rec ? { record: rec } : {}));
    if (mine !== seq) return;
    p.preview = got;
    p.previewError = "";
    if (got.fields) p.fields = got.fields;
  } catch (e) {
    if (mine === seq) p.previewError = (e as Error).message;
  }
}
export function schedulePreview() {
  clearTimeout(timer);
  timer = setTimeout(runPreview, 250);
}
export function stopPreview() {
  clearTimeout(timer);
  seq++;
}

/** changed marks the choices as not saved and shows what the AI gets under them. */
export function changed() {
  p.dirty = true;
  p.ai = true;
  schedulePreview();
}

/** setRule gives field one rule on system conn; a rule its kind of field already gives removes the exception. */
export function setRule(field: string, conn: string, rule: string, byLevel: string) {
  p.exceptions = p.exceptions.filter((e) => e.field !== field || e.connection !== conn);
  if (rule !== byLevel) p.exceptions.push({ field, rule, connection: conn });
  changed();
}

export const choiceFor = (field: string, conn: string) => p.classes.find((c) => c.field === field && c.connection === conn);
export function choose(field: string, conn: string, cls: string) {
  p.classes = p.classes.filter((c) => c.field !== field || c.connection !== conn);
  if (cls) p.classes.push({ field, class: cls, connection: conn });
  changed();
}
/** waits tells whether a field waits for a review: it is new or its values suggest a looser kind, and nobody chose yet. */
export const waits = (r: FieldRow) => (r.new || r.suggest) && !choiceFor(r.field, r.connection);
export const reviewCount = (conn: string) => p.fields.filter((r) => r.connection === conn && waits(r)).length;

export async function save() {
  await api("PUT", "/api/masking", body());
  p.dirty = false;
}

/** moveToEach gives every system the settings that applied to all of them. */
export async function moveToEach() {
  const v = await api<Masking>("POST", "/api/masking/each-system");
  load(v);
  p.dirty = false;
  schedulePreview();
}

/** What the current choices, including unsaved edits, show on one system. */
export function visibility(conn: string): string {
  const limits = new Map<string, string>();
  for (const e of p.exceptions) {
    if (e.connection && e.connection !== conn) continue;
    if (RULE_RANK[e.rule] < RULE_RANK[limits.get(e.field) || "real"] || !limits.has(e.field)) limits.set(e.field, e.rule);
  }
  const visible = RULED.filter((c) => RULE_RANK[classRuleOn(c, conn)] > RULE_RANK.standin);
  const fields: string[] = [];
  for (const [field, rule] of limits) {
    const cls = p.fields.find((r) => r.connection === conn && r.field === field)?.class || "";
    if (classRuleOn(cls, conn) === rule && cls) continue;
    fields.push(rule === "real" ? field : field + " (" + ruleLabel(rule) + ")");
  }
  if (!visible.length && [...limits.values()].every((rule) => rule === "real")) {
    return fields.length ? t("Nothing but {fields}", { fields: fields.join(", ") }) : t("Nothing");
  }
  const line = visible.length === 1 && visible[0] === "organisational"
    ? t("Plain fields such as status and dates")
    : visible.map((c) => className(c) + " (" + ruleLabel(classRuleOn(c, conn)) + ")").join(", ");
  return [line || t("Nothing"), ...fields].join(" · ");
}
