// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// An AI session as plain-language entries with the real values, built from the calls the AI tool
// made and the answers it got. Each real value carries the placeholder the AI tool saw in its
// place. The request and the answer themselves appear only under Details.

import { humanize } from "./approvals";
import { N_, t, tn, tx, locale } from "./i18n";
import type { SessionPurpose, SessionStep } from "../places/sessionSteps";

// ---- what the Client answers

export interface SessionSummary {
  id: string;
  ai_tool: string;
  started: string;
  last: string;
  calls: number;
  connections: string[];
  /** When the AI tool closed it. */
  ended?: string;
  /** What it was for, in the AI tool's words, oldest first. */
  purposes?: SessionPurpose[];
  /** There is a record of its steps. */
  recorded: boolean;
  /** Its calls are still kept with the real values. */
  values: boolean;
  /** Steps after those the record tells one by one. */
  more?: number;
}

export interface Summary {
  original: string;
  summary: { intent?: string; facts?: string[]; concerns?: string[] };
}

/** Call is one call of the session, or a text the AI tool asked to show, with real values filled in. */
export interface Call {
  n: number;
  time: string;
  /** "call" or "shown". */
  kind: string;
  tool: string;
  connection?: string;
  action?: string;
  change: boolean;
  dry_run: boolean;
  ok: boolean;
  title?: string;
  input?: string;
  output?: string;
  detail?: string;
  input_ai?: string;
  output_ai?: string;
  detail_ai?: string;
  values?: Record<string, unknown>;
  refused?: boolean;
  /** "requested" when the call was held for approval, "approved" when it ran under one. */
  approval?: string;
  approval_id?: string;
  /** pending, approved, rejected, used or expired. */
  decision?: string;
  decided_at?: string;
  summaries?: Summary[];
}

/** SessionOrg is what an organisation that collects records has of a session. */
export interface SessionOrg {
  name: string;
  /** "not" is a session that is not collected, though others are. */
  state: "has" | "waits" | "not";
  sent?: string;
  purposes?: SessionPurpose[];
  steps?: SessionStep[];
  more?: number;
  /** Steps left out in the middle. */
  cut?: number;
  looks: { name: string; why: string; at: string; values: number }[];
}

/** Cleared says what became of the sessions somebody deleted. */
export interface Cleared {
  /** Records that stay until org has them. Their details are gone. */
  stay?: number;
  org?: string;
}

/** clearedWords says it, or done when nothing stayed. */
export const clearedWords = (c: Cleared, done: string): string =>
  c.stay ? tn(c.stay, "The details are deleted. The record of {n} session stays until {org} has received it. Then you can delete it.", "The details are deleted. The records of {n} sessions stay until {org} has received them. Then you can delete them.", { org: c.org || "" }) : done;

export interface SessionDetail extends SessionSummary {
  steps?: SessionStep[];
  org?: SessionOrg;
  /** How many real values the calls show. */
  shown: number;
  lines: Call[];
  /** Set when less text reached the AI tool than its calls read. */
  text?: SessionText;
}

/** SessionText counts characters, each text once. sent holds start, incentru's instructions and tool list. */
export interface SessionText {
  read: number;
  sent: number;
  start: number;
}

export interface ChatSource {
  key: string;
  name: string;
  on: boolean;
  where?: string;
}

export interface ChatMessage {
  /** user, assistant, call or tool. */
  kind: string;
  time: string;
  text?: string;
  values?: Record<string, unknown>;
  n?: number;
  name?: string;
  failed?: boolean;
  outside?: boolean;
  file: number;
}

export interface SessionChat {
  source: ChatSource;
  /** unsupported, off, none, ambiguous or matched. */
  status: string;
  files: string[];
  messages: ChatMessage[] | null;
  values: number;
}

export interface Choice {
  ok: boolean;
  why?: string;
}

export interface SessionField {
  field: string;
  description?: string;
  class?: string;
  shown: number;
  hidden: number;
  left_out: number;
  names_hidden: number;
  summarised: number;
  now: string;
  hide: Choice;
  share: Choice;
  hide_everywhere: Choice;
  share_everywhere: Choice;
}

export interface SystemFields {
  connection: string;
  name: string;
  fields: SessionField[];
}

export interface FieldSuggestion {
  connection: string;
  system: string;
  field: string;
  do: "hide" | "share";
  why: string;
}

export interface SessionFields {
  shown: number;
  hidden: number;
  left_out: number;
  systems: SystemFields[];
  suggestions: FieldSuggestion[] | null;
}

export interface RevealedText {
  text: string;
  filled: number;
  unknown: string[] | null;
}

// ---- values

// The calls' JSON has no fixed shape: it is read defensively, as loose values.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;

/** A Piece is a part of a line of text: plain words or a value with its own look. */
export type Piece =
  | string
  | { k: "real"; text: string; title?: string; ph: string }
  | { k: "faint" | "mute" | "strong"; text: string }
  | { k: "held"; title: string; kids: Piece[] }
  | { k: "date"; text: string; title: string };

/** A Block is a part of a call's body. */
export type Block =
  | { k: "text"; pieces: Piece[]; tone?: "faint" | "mute" | "strong" | "small" }
  | { k: "table"; cols: string[]; rows: Piece[][][]; more: number }
  | { k: "list"; items: Block[] }
  | { k: "kv"; rows: { label: string; nested: boolean; value: Block }[] }
  | { k: "change"; hasBefore: boolean; rows: ChangeRow[] }
  | { k: "status"; text: string; tone: "" | "ok" | "bad"; problems: string[] }
  | { k: "stack"; kids: Block[] };

export interface ChangeRow {
  field: string;
  op?: string;
  before: { value: unknown; time?: string } | null;
  after: unknown;
}

/** A line of table rows shown before "Show all". */
export const MAX_ROWS = 25;
const MAX_COLS = 8;

const INVISIBLE = /[\p{Cf}\u{FE00}-\u{FE0F}\u{E0100}-\u{E01EF}]/gu;
/** showInvisible writes out the characters that change how text reads without showing, as ⟨U+XXXX⟩. */
export const showInvisible = (text: string): string =>
  text.replace(INVISIBLE, (c) => "⟨U+" + c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0") + "⟩");

const TOKEN = /\[(?:email|phone|name|group|id|value|text|password|key|server|login|file|folder|mail|person|number) \d+(?: part \d+)?\]/g;

// Friendly names for common directory attributes; anything else goes through humanize.
const LABELS: Record<string, string> = {
  cn: N_("Name"), displayname: N_("Name"), sn: N_("Surname"), givenname: N_("First name"), mail: N_("Email"),
  departmentnumber: N_("Department"), department: N_("Department"), title: N_("Title"), telephonenumber: N_("Phone"),
  mobile: N_("Mobile"), manager: N_("Manager"), uid: N_("User name"), samaccountname: N_("User name"),
  userprincipalname: N_("Sign-in name"), member: N_("Members"), memberof: N_("Groups"), ou: N_("Unit"),
  o: N_("Organisation"), l: N_("City"), description: N_("Description"), employeeid: N_("Employee ID"),
  employeetype: N_("Employee type"), objectclass: N_("Kind"), dn: N_("Entry"),
};
const label = (k: string): string => {
  const known = LABELS[String(k).toLowerCase()];
  return known ? t(known) : humanize(k);
};
const lower = (k: string) => label(k).toLowerCase().replace(/\bid\b/, "ID");

const isObj = (v: unknown): v is Record<string, Any> => v !== null && typeof v === "object" && !Array.isArray(v);
const isScalar = (v: unknown) => v === null || typeof v !== "object";
const isHeld = (v: unknown): v is { text: string; characters: number } =>
  isObj(v) && typeof v.text === "string" && typeof v.characters === "number";
/** unescaped is the value of a directory name's part as people write it: a comma has no backslash. */
const unescaped = (v: string) => v.replace(/\\([^0-9a-f])/gi, "$1");
const looksDN = (s: unknown) => typeof s === "string" && /^[a-z][\w-]*=(?:\\.|[^,\\])+,[a-z][\w-]*=/i.test(s);
const ISO = /^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d(\.\d+)?)?(Z|[+-]\d\d:?\d\d)?$/;

/** clock is the time of day of a timestamp. */
export function clock(ts?: string): string {
  const d = new Date(ts || "");
  return isNaN(d.getTime()) ? "" : d.toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit" });
}

/** dayLabel names a day the way chat apps do: Today, Yesterday, else the date. */
export function dayLabel(ts: string): string {
  const d = new Date(ts);
  if (isNaN(d.getTime())) return "";
  const today = new Date();
  const y = new Date(today);
  y.setDate(today.getDate() - 1);
  if (d.toDateString() === today.toDateString()) return t("Today");
  if (d.toDateString() === y.toDateString()) return t("Yesterday");
  return d.toLocaleDateString(locale(), { weekday: "long", day: "numeric", month: "long" });
}

function parse(text?: string): Any {
  const s = String(text || "").trim();
  if (!s || (s[0] !== "{" && s[0] !== "[")) return undefined;
  try {
    return JSON.parse(s);
  } catch {
    return undefined;
  }
}

/** pretty is a JSON text laid out for reading; any other text as it is. */
export function pretty(text?: string): string {
  const v = parse(text);
  return v === undefined ? String(text || "") : JSON.stringify(v, null, 2);
}

/** tokens lists the placeholders in a text, each once. */
export const tokens = (text: string): string[] => Array.from(new Set(String(text || "").match(TOKEN) || []));

/** sawLine says in a few words what the AI tool saw instead of the values. */
export function sawLine(l: Call): string {
  const toks = tokens([l.input_ai, l.output_ai, l.detail_ai].join("\n"));
  const texts = toks.filter((k) => k.startsWith("[text ")).length;
  const vals = toks.length - texts;
  const parts: string[] = [];
  if (vals) parts.push(tn(vals, "The AI saw {n} value as a placeholder", "The AI saw {n} values as placeholders"));
  if (texts) parts.push(tn(texts, "{n} free text held back", "{n} free texts held back"));
  return parts.join(" · ");
}

/** Values holds what every entry of one AI session shares: the real values, the names of the
 * directory entries it read, and the records it read, for the values before a change. */
export class Values {
  values: Record<string, unknown> = {};
  private names = new Map<string, string>();
  reads: { n: number; time: string; conn?: string; key: string; rec: Record<string, Any> }[] = [];

  constructor(lines: Call[] = []) {
    for (const l of lines) Object.assign(this.values, l.values || {});
    for (const l of lines) this.index(l);
  }

  real(tok: string): unknown {
    return Object.prototype.hasOwnProperty.call(this.values, tok) ? this.values[tok] : undefined;
  }

  /** fill is text with the real values in place of the placeholders. */
  fill(text: unknown): string {
    return String(text === undefined || text === null ? "" : text).replace(TOKEN, (tok) => {
      const v = this.real(tok);
      return v === undefined ? tok : showInvisible(String(v));
    });
  }

  /** name is how a directory entry reads: its name when the session read one, else its first part. */
  name(dn: string): string {
    const d = String(dn);
    const known = this.names.get(d.toLowerCase());
    if (known) return this.fill(known);
    const m = /^[^=]+=((?:\\.|[^,\\])+)/.exec(d);
    return m ? unescaped(m[1]!) : d;
  }

  /** headingName is the name of an entry as the AI tool knows it: what the directory gave it, a stand-in
   * included, or what the request itself says. */
  headingName(dn: string): string {
    // A name supplied in the request can also occur masked in a search result.
    const supplied = looksDN(dn) ? /^cn=((?:\\.|[^,\\])+)/i.exec(dn)?.[1] : undefined;
    if (supplied) return unescaped(supplied);
    const known = this.names.get(this.fill(dn).toLowerCase());
    return known || (looksDN(dn) ? this.name(dn) : dn);
  }

  private index(l: Call) {
    if (l.kind !== "call" || !l.ok) return;
    const out = parse(l.output_ai);
    if (!isObj(out)) return;
    const rec = (key: string, r: Record<string, Any>) => this.reads.push({ n: l.n, time: l.time, conn: l.connection, key: String(key), rec: r });
    const rows = directoryRows(out);
    if (rows) {
      for (const r of rows) {
        if (!isObj(r) || !r.dn) continue;
        const dn = this.fill(r.dn);
        const cn = r.cn || r.displayName;
        if (typeof cn === "string") this.names.set(dn.toLowerCase(), cn);
        rec(dn.toLowerCase(), r);
      }
    }
    const body = out.json;
    const keep = (r: Any) => {
      if (isObj(r) && r.id !== undefined) rec(this.fill(r.id), r);
    };
    if (Array.isArray(body)) body.forEach(keep);
    else if (isObj(body)) {
      keep(body);
      for (const v of Object.values(body)) if (Array.isArray(v)) v.forEach(keep);
    }
  }

  /** before is the last value of field read for key on conn before call n. */
  before(conn: string | undefined, key: string, field: string, n: number): { value: unknown; time: string } | null {
    const f = String(field).toLowerCase();
    for (let i = this.reads.length - 1; i >= 0; i--) {
      const r = this.reads[i]!;
      if (r.n >= n || r.conn !== conn || r.key !== String(key)) continue;
      const k = Object.keys(r.rec).find((x) => x.toLowerCase() === f);
      if (k !== undefined) return { value: r.rec[k], time: r.time };
    }
    return null;
  }
}

/** Lookup is what turns a placeholder into its real value. */
export interface Lookup {
  real(tok: string): unknown;
  name(dn: string): string;
}

/** only looks values up in one message's own values, naming directory entries as the session does. */
export const only = (s: Values, values?: Record<string, unknown>): Lookup => ({
  real: (tok) => (values && Object.prototype.hasOwnProperty.call(values, tok) ? values[tok] : undefined),
  name: (dn) => s.name(dn),
});

/** rich is text with each placeholder replaced by its real value, followed by the placeholder. */
export function rich(s: Lookup, text: unknown): Piece[] {
  const str = String(text);
  const out: Piece[] = [];
  let at = 0;
  for (const m of str.matchAll(TOKEN)) {
    if (m.index > at) out.push(str.slice(at, m.index));
    const v = s.real(m[0]);
    if (v === undefined) {
      out.push(m[0]);
    } else {
      const real = showInvisible(String(v));
      const shown = looksDN(real) ? s.name(real) : real;
      out.push({ k: "real", text: shown, title: shown !== real ? real : undefined, ph: m[0] });
    }
    at = m.index + m[0].length;
  }
  if (at < str.length) out.push(str.slice(at));
  return out;
}

const dash = (): Piece => ({ k: "faint", text: "—" });

/** val is a value inline: text, a number, a held-back text, or a short list. */
function val(s: Values, v: Any): Piece[] {
  if (v === null || v === undefined || v === "") return [dash()];
  if (typeof v === "string") {
    if (ISO.test(v)) {
      const d = new Date(v);
      if (!isNaN(d.getTime()))
        return [{ k: "date", title: v, text: d.toLocaleString(locale(), { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" }) }];
    }
    return rich(s, v);
  }
  if (typeof v === "boolean") return [v ? t("yes") : t("no")];
  if (typeof v === "number") return [String(v)];
  if (isHeld(v)) {
    return [{
      k: "held",
      title: tn(v.characters, "Held back from the AI tool: it saw {text} and that the text has {n} character.", "Held back from the AI tool: it saw {text} and that the text has {n} characters.", { text: v.text }),
      kids: rich(s, v.text),
    }];
  }
  if (Array.isArray(v)) {
    if (!v.length) return [{ k: "faint", text: t("none") }];
    if (v.every((x) => isScalar(x) || isHeld(x))) {
      const out: Piece[] = [];
      v.forEach((x, i) => {
        if (i) out.push(", ");
        out.push(...val(s, x));
      });
      return out;
    }
    return [tn(v.length, "{n} item", "{n} items")];
  }
  const keys = Object.keys(v);
  const out: Piece[] = [];
  keys.slice(0, 4).forEach((k, i) => {
    if (i) out.push("; ");
    const x = v[k];
    const inner: string | Piece[] = isObj(x) && !isHeld(x) ? tn(Object.keys(x).length, "{n} field", "{n} fields") : val(s, x);
    out.push(...tx<string | Piece[]>("{field}: {value}", { field: label(k), value: inner }).flat());
  });
  if (keys.length > 4) out.push("; …");
  return out;
}

const text = (pieces: Piece[], tone?: "faint" | "mute" | "strong" | "small"): Block => ({ k: "text", pieces, tone });
const faintLine = (words: string): Block => text([words], "faint");

/** block is a value as a block: a table, a list or a list of fields, never JSON. */
function block(s: Values, v: Any, depth = 0): Block {
  if (Array.isArray(v)) {
    if (!v.length) return faintLine(t("Nothing."));
    if (v.every((x) => isObj(x) && !isHeld(x))) return table(s, v);
    return { k: "list", items: v.map((x) => (isObj(x) && !isHeld(x) && depth < 2 ? block(s, x, depth + 1) : text(val(s, x)))) };
  }
  if (isObj(v) && !isHeld(v)) {
    const keys = Object.keys(v);
    if (!keys.length) return faintLine(t("Nothing."));
    return {
      k: "kv",
      rows: keys.map((k) => {
        const x = v[k];
        const nested = (isObj(x) && !isHeld(x)) || (Array.isArray(x) && x.some((y) => isObj(y) && !isHeld(y)));
        return { label: label(k), nested, value: nested && depth < 2 ? block(s, x, depth + 1) : text(val(s, x)) };
      }),
    };
  }
  return text(val(s, v));
}

function table(s: Values, rows: Record<string, Any>[]): Block {
  const keys: string[] = [];
  for (const r of rows) for (const k of Object.keys(r)) if (!keys.includes(k)) keys.push(k);
  const rank = (k: string) => (/^id$/i.test(k) ? 0 : /^(cn|name|displayname|title|subject|summary)$/i.test(k) ? 1 : 2);
  const shown = (keys.length > 1 ? keys.filter((k) => k !== "dn") : keys)
    .map((k, i) => [k, i] as const)
    .sort((a, b) => rank(a[0]) - rank(b[0]) || a[1] - b[1])
    .map((x) => x[0]);
  const cols = shown.slice(0, MAX_COLS);
  return { k: "table", cols: cols.map(label), more: shown.length - cols.length, rows: rows.map((r) => cols.map((c) => val(s, r[c]))) };
}

// ---- LDAP filters in words

type Filter = { op: string; kids: Filter[]; attr?: undefined; cmp?: undefined; value?: undefined } | { op?: undefined; attr: string; cmp: string; value: string };

function parseFilter(f: string): Filter {
  let i = 0;
  const node = (): Filter => {
    if (f[i] !== "(") throw new Error("filter");
    i++;
    const c = f[i]!;
    if (c === "&" || c === "|" || c === "!") {
      i++;
      const kids: Filter[] = [];
      while (f[i] === "(") kids.push(node());
      if (f[i] !== ")") throw new Error("filter");
      i++;
      return { op: c, kids };
    }
    const end = f.indexOf(")", i);
    if (end < 0) throw new Error("filter");
    const item = f.slice(i, end);
    i = end + 1;
    const m = /^([\w.-]+)(~=|>=|<=|=)(.*)$/.exec(item);
    if (!m) throw new Error("filter");
    return { attr: m[1]!, cmp: m[2]!, value: m[3]! };
  };
  const n = node();
  if (i !== f.length) throw new Error("filter");
  return n;
}

const joinAnd = (parts: string[]) => parts.reduce((a, b) => t("{a} and {b}", { a, b }));
const joinOr = (parts: string[]) => parts.reduce((a, b) => t("{a} or {b}", { a, b }));

function describe(n: Filter): string {
  if (n.op === "&") {
    const parts = n.kids.filter((k) => k.attr === undefined || k.attr.toLowerCase() !== "objectclass").map((k) => describe(k));
    return parts.length ? joinAnd(parts) : "";
  }
  if (n.op === "|") return "(" + joinOr(n.kids.map((k) => describe(k))) + ")";
  if (n.op === "!") {
    const k = n.kids[0];
    if (k && k.cmp === "=" && k.value === "*") return t("no {what}", { what: lower(k.attr) });
    return t("not {what}", { what: k ? describe(k) : "" });
  }
  const what = lower(n.attr!);
  const v = n.value!;
  if (n.cmp === ">=") return t("{what} at least “{value}”", { what, value: v });
  if (n.cmp === "<=") return t("{what} at most “{value}”", { what, value: v });
  if (n.cmp === "~=") return t("{what} like “{value}”", { what, value: v });
  if (v === "*") return t("a {what}", { what });
  const start = v.startsWith("*");
  const end = v.endsWith("*");
  const core = v.replace(/^\*|\*$/g, "");
  if (start && end) return t("{what} containing “{value}”", { what, value: core });
  if (end) return t("{what} starting with “{value}”", { what, value: core });
  if (start) return t("{what} ending with “{value}”", { what, value: core });
  return t("{what} “{value}”", { what, value: v });
}

/** filterKind says what a directory search looks for: a person, a group or any entry. */
function filterKind(filter: unknown): "person" | "group" | "entry" {
  const f = String(filter || "");
  if (/objectclass=(inetorgperson|person|user|organizationalperson)\)/i.test(f)) return "person";
  if (/objectclass=(group|groupofnames|groupofuniquenames|posixgroup)\)/i.test(f)) return "group";
  return "entry";
}

function lookedFor(s: Values, filter: unknown): Block | null {
  if (!filter) return null;
  try {
    const tree = parseFilter(String(filter));
    if (tree.attr && tree.attr.toLowerCase() === "objectclass") return null;
    const d = describe(tree);
    return d ? text(rich(s, t("Looked for: {what}", { what: d.replace(/^\((.*)\)$/, "$1") })), "faint") : null;
  } catch {
    return null;
  }
}

// ---- what a call did

function singular(word: string): string {
  const w = String(word);
  if (/people$/i.test(w)) return w.replace(/people$/i, "person");
  if (/ies$/i.test(w)) return w.replace(/ies$/i, "y");
  if (/(ss|sh|ch|x)es$/i.test(w)) return w.replace(/es$/i, "");
  if (/s$/i.test(w) && !/ss$/i.test(w)) return w.slice(0, -1);
  return w;
}

/** resource reads an HTTP path: the kind of record, and the record's id when the path ends in one. */
function resource(path: unknown): { noun: string; nouns: string; id?: string } {
  const segs = String(path || "").split("?")[0]!.split("/").filter(Boolean);
  if (!segs.length) return { noun: t("record"), nouns: t("records") };
  const last = segs[segs.length - 1]!;
  const isId = /^\d[\w.-]*$|^[0-9a-f-]{8,}$/i.test(last) || tokens(last).length > 0;
  if (isId && segs.length > 1) {
    const base = segs[segs.length - 2]!.replace(/[_-]+/g, " ");
    return { noun: singular(base), nouns: base, id: last };
  }
  const base = last.replace(/[_-]+/g, " ");
  return { noun: singular(base), nouns: base };
}

function queryWords(q: unknown): string {
  if (!isObj(q)) return "";
  const parts = Object.keys(q).map((k) => t("{field} is {value}", { field: lower(k), value: Array.isArray(q[k]) ? joinOr(q[k]) : String(q[k] ?? "") }));
  return parts.length ? joinAnd(parts) : "";
}

/** mainList finds the list a JSON answer is about, and what its items are called. */
function mainList(json: Any, fallback?: string): { list: Any[]; nouns: string; rest?: Record<string, Any>; key?: string } | null {
  if (Array.isArray(json)) return { list: json, nouns: fallback || "" };
  if (!isObj(json)) return null;
  const keys = Object.keys(json).filter((k) => Array.isArray(json[k]));
  if (keys.length === 1) return { list: json[keys[0]!], nouns: keys[0]!.replace(/[_-]+/g, " "), rest: json, key: keys[0] };
  return null;
}

interface Made {
  head: string;
  body: (Block | null)[];
}

const flatAttrs = (a: Record<string, Any> | undefined) => {
  const o: Record<string, Any> = {};
  for (const [k, v] of Object.entries(a || {})) o[k] = Array.isArray(v) && v.length === 1 ? v[0] : v;
  return o;
};

function directoryRows(out: Any): Record<string, Any>[] | undefined {
  if (Array.isArray(out.rows)) return out.rows;
  if (Array.isArray(out.entries) && out.entries.every((e: Any) => isObj(e) && e.dn !== undefined))
    return out.entries.map((e: Any) => ({ dn: e.dn, ...flatAttrs(e.attributes) }));
}

function directoryRead(s: Values, l: Call, input: Any, out: Any, rows: Record<string, Any>[]): Made {
  const kind = filterKind(input && input.filter);
  const n = typeof out.count === "number" ? out.count : rows.length;
  const system = l.connection || "";
  let head: string;
  if (kind === "person") head = n === 0 ? t("Found no people in {system}", { system }) : tn(n, "Found {n} person in {system}", "Found {n} people in {system}", { system });
  else if (kind === "group") head = n === 0 ? t("Found no groups in {system}", { system }) : tn(n, "Found {n} group in {system}", "Found {n} groups in {system}", { system });
  else head = n === 0 ? t("Found no entries in {system}", { system }) : tn(n, "Found {n} entry in {system}", "Found {n} entries in {system}", { system });
  return { head, body: [rows.length ? table(s, rows) : null, lookedFor(s, input && input.filter)] };
}

function httpRead(s: Values, input: Any, out: Any): Made {
  const res = resource(input.path);
  const json = out.json;
  if (json !== undefined) {
    const ml = mainList(json, res.nouns);
    if (ml) {
      const n = ml.list.length;
      const nouns = ml.nouns || res.nouns;
      const word = n === 1 ? singular(nouns) : nouns;
      const where = queryWords(input.query);
      const head = where ? t("Read {n} {things} where {conditions}", { n, things: word, conditions: where }) : t("Read {n} {things}", { n, things: word });
      const rest = { ...(ml.rest || {}) };
      if (ml.key) delete rest[ml.key];
      return { head, body: [block(s, ml.list), Object.keys(rest).length ? block(s, rest) : null] };
    }
    if (isObj(json)) {
      const id = json.id !== undefined ? json.id : res.id;
      return { head: t("Read {thing}", { thing: res.noun + (id !== undefined ? " " + id : "") }), body: [block(s, json)] };
    }
    return { head: t("Read {thing}", { thing: res.nouns }), body: [block(s, json)] };
  }
  if (out.body !== undefined && out.body !== "") {
    return { head: t("Read {thing}", { thing: res.id ? res.noun + " " + res.id : res.nouns }), body: [text(val(s, out.body))] };
  }
  return { head: t("Read {thing}", { thing: res.nouns }), body: [faintLine(t("The answer had no content."))] };
}

interface Change {
  verb: string;
  what: string;
  rows: ChangeRow[];
}

/** A change: what it targets, and one row per field with the value before and after. */
function ldapChange(s: Values, l: Call, input: Any, out: Any): Change {
  const dn = input.dn || input.group_dn;
  const target = dn ? s.headingName(dn) : l.connection || "";
  const action = l.action || "";
  const rows: ChangeRow[] = [];
  if (input.changes && isObj(input.changes)) {
    for (const [attr, spec] of Object.entries<Any>(input.changes)) {
      const op = isObj(spec) ? spec.op : "replace";
      const values = isObj(spec) ? spec.values : spec;
      let before: ChangeRow["before"] = null;
      const kept = isObj(out) && isObj(out.before) ? Object.keys(out.before).find((k) => k.toLowerCase() === String(attr).toLowerCase()) : undefined;
      if (kept !== undefined) before = { value: out.before[kept] };
      else if (dn) before = s.before(l.connection, s.fill(dn).toLowerCase(), attr, l.n);
      const ops: Record<string, string> = { replace: t("set to"), add: t("add"), delete: (values || []).length ? t("remove") : t("remove all") };
      rows.push({ field: label(attr), op: ops[op] || op, before, after: values });
    }
    const what = rows.length === 1 ? t("{target}’s {field}", { target, field: rows[0]!.field.toLowerCase() }) : tn(rows.length, "{n} field of {target}", "{n} fields of {target}", { target });
    return { verb: "change", what, rows };
  }
  if (action === "add") {
    for (const [k, v] of Object.entries(input.attributes || {})) rows.push({ field: label(k), before: null, after: v });
    return { verb: "add", what: target, rows };
  }
  if (action === "delete") return { verb: "delete", what: target, rows };
  const other = { ...input };
  delete other.dn;
  for (const [k, v] of Object.entries(other)) rows.push({ field: label(k), before: null, after: v });
  return { verb: "do", what: t("{action} for {target}", { action: humanize(action).toLowerCase(), target }), rows };
}

function httpChange(s: Values, l: Call, input: Any): Change {
  const method = String(input.method || "POST").toUpperCase();
  const res = resource(input.path);
  const target = res.noun + (res.id !== undefined ? " " + res.id : "");
  const rows: ChangeRow[] = [];
  const body = input.json !== undefined ? input.json : input.body;
  if (isObj(body)) {
    for (const [k, v] of Object.entries(body)) {
      const before = res.id !== undefined ? s.before(l.connection, s.fill(res.id), k, l.n) : null;
      rows.push({ field: label(k), before, after: v });
    }
  } else if (body !== undefined && body !== "") {
    rows.push({ field: t("Content"), before: null, after: body });
  }
  const verb = ({ PATCH: "change", PUT: "replace", POST: "create", DELETE: "delete" } as Record<string, string>)[method] || "send";
  let what = target;
  if (method === "PATCH" && rows.length === 1) what = t("{target}’s {field}", { target, field: rows[0]!.field.toLowerCase() });
  else if (method === "PATCH" && rows.length > 1) what = tn(rows.length, "{n} field of {target}", "{n} fields of {target}", { target });
  else if (method === "POST") what = t("a {thing}", { thing: res.noun });
  return { verb, what, rows };
}

// The sentence for each kind of change in each state; {what} is the thing changed.
const HEADS: Record<string, Record<"done" | "asked" | "checked" | "refused" | "failed", string>> = {
  change: { done: N_("Changed {what}"), asked: N_("Asked to change {what}"), checked: N_("Checked: change {what}"), refused: N_("Refused: change {what}"), failed: N_("Could not change {what}") },
  replace: { done: N_("Replaced {what}"), asked: N_("Asked to replace {what}"), checked: N_("Checked: replace {what}"), refused: N_("Refused: replace {what}"), failed: N_("Could not replace {what}") },
  create: { done: N_("Created {what}"), asked: N_("Asked to create {what}"), checked: N_("Checked: create {what}"), refused: N_("Refused: create {what}"), failed: N_("Could not create {what}") },
  add: { done: N_("Added {what}"), asked: N_("Asked to add {what}"), checked: N_("Checked: add {what}"), refused: N_("Refused: add {what}"), failed: N_("Could not add {what}") },
  delete: { done: N_("Deleted {what}"), asked: N_("Asked to delete {what}"), checked: N_("Checked: delete {what}"), refused: N_("Refused: delete {what}"), failed: N_("Could not delete {what}") },
  send: { done: N_("Sent {what}"), asked: N_("Asked to send {what}"), checked: N_("Checked: send {what}"), refused: N_("Refused: send {what}"), failed: N_("Could not send {what}") },
  do: { done: N_("Did {what}"), asked: N_("Asked to do {what}"), checked: N_("Checked: do {what}"), refused: N_("Refused: do {what}"), failed: N_("Could not do {what}") },
};

function changeHead(c: Change, l: Call): string {
  const h = HEADS[c.verb] || HEADS.do!;
  const key = l.dry_run ? h.checked : l.approval === "requested" ? h.asked : l.refused ? h.refused : !l.ok ? h.failed : h.done;
  return t(key, { what: c.what });
}

function changeBlock(rows: ChangeRow[]): Block | null {
  if (!rows.length) return null;
  return { k: "change", hasBefore: rows.some((r) => r.before !== null && r.before !== undefined), rows };
}

function changeStatus(l: Call, problems?: string[]): Block | null {
  const time = l.decided_at ? clock(l.decided_at) : "";
  let words: string;
  let tone: "" | "ok" | "bad" = "";
  if (l.dry_run) {
    words = problems && problems.length ? t("Checked, not run. The check found:") : t("Checked, not run.");
  } else if (l.approval === "requested") {
    switch (l.decision) {
      case "approved":
        words = time ? t("You approved this at {time}. The AI tool can now run it once.", { time }) : t("You approved this. The AI tool can now run it once.");
        tone = "ok";
        break;
      case "used":
        words = time ? t("You approved this at {time}, and the AI tool ran it.", { time }) : t("You approved this, and the AI tool ran it.");
        tone = "ok";
        break;
      case "rejected":
        words = time ? t("You rejected this at {time}. Nothing was changed.", { time }) : t("You rejected this. Nothing was changed.");
        tone = "bad";
        break;
      case "expired":
        words = t("The request expired. Nothing was changed.");
        break;
      default:
        words = t("Waiting for your approval.");
    }
  } else if (l.refused) {
    words = t("Refused. Nothing was changed.");
    tone = "bad";
  } else if (!l.ok) {
    return null;
  } else {
    words = l.approval === "approved" ? t("Done, after your approval.") : t("Done.");
    tone = "ok";
  }
  return { k: "status", text: words, tone, problems: problems || [] };
}

/** failureLine says what a system's refusal to do something means, by the number it answered with. */
function failureLine(system: string, status: number): string {
  if (status === 401 || status === 403) return t("{system} did not allow this.", { system });
  if (status === 404 || status === 410) return t("{system} could not find it.", { system });
  if (status === 429) return t("{system} said there were too many requests. Try again in a little while.", { system });
  if (status >= 500) return t("{system} had a problem on its side.", { system });
  return t("{system} could not do this.", { system });
}

function errorBody(s: Values, l: Call, out: Any): Block {
  const who = l.connection || t("The system");
  let line: string | null = null;
  let msg: Block | null = null;
  if (isObj(out) && typeof out.status === "number" && out.status >= 400) {
    line = failureLine(who, out.status);
    const j = isObj(out.json) ? out.json : {};
    const m = j.message || j.error || j.title || j.detail || (typeof out.body === "string" ? out.body : null);
    if (m) msg = isObj(m) || Array.isArray(m) ? block(s, m) : text(val(s, m));
  }
  const kids: Block[] = [];
  if (line) kids.push(text([line], "strong"));
  if (msg) kids.push(msg);
  if (!line && l.output_ai && out === undefined) kids.push(text(rich(s, l.output_ai)));
  else if (!line && isObj(out)) kids.push(block(s, out));
  if (l.detail_ai) {
    kids.push(text([t("The system’s own message, which the AI tool did not get:")], "faint"), text(rich(s, l.detail_ai)));
  }
  return { k: "stack", kids };
}

/** headFor is the title of a call: how is done, failed or refused. */
function headFor(l: Call, how: "done" | "failed" | "refused" = "done"): string {
  const system = l.connection || t("a system");
  const named = (
    {
      connections: { done: N_("Looked up the systems"), failed: N_("Could not look up the systems"), refused: N_("Refused: look up the systems") },
      test_connection: { done: N_("Tested {system}"), failed: N_("Could not test {system}"), refused: N_("Refused: test {system}") },
      discover: { done: N_("Looked at what {system} holds"), failed: N_("Could not look at what {system} holds"), refused: N_("Refused: look at what {system} holds") },
      search: { done: N_("Searched {system}"), failed: N_("Could not search {system}"), refused: N_("Refused: search {system}") },
      run_workflow: { done: N_("Ran a series of steps"), failed: N_("Could not run a series of steps"), refused: N_("Refused: run a series of steps") },
    } as Record<string, Record<string, string>>
  )[l.tool];
  if (named) return t(named[how]!, { system });
  const action = humanize(l.action || l.tool || t("request"));
  if (how === "done") return l.connection ? t("{action} on {system}", { action, system: l.connection }) : action;
  const low = action.toLowerCase();
  if (how === "failed") return l.connection ? t("Could not {action} on {system}", { action: low, system: l.connection }) : t("Could not {action}", { action: low });
  return l.connection ? t("Refused: {action} on {system}", { action: low, system: l.connection }) : t("Refused: {action}", { action: low });
}

function connectionsBody(out: Any): Block | null {
  const list = isObj(out) && Array.isArray(out.connections) ? out.connections : null;
  if (!list) return null;
  return {
    k: "list",
    items: list.map((c: Any): Block => {
      const acts: Any[] = Array.isArray(c.actions) ? c.actions : [];
      const reads = acts.filter((a) => a.read_only).map((a) => a.key);
      const changes = acts.filter((a) => !a.read_only).map((a) => a.key);
      const pieces: Piece[] = [{ k: "strong", text: c.name }];
      if (c.connector) pieces.push({ k: "mute", text: " (" + c.connector + ")" });
      if (reads.length) pieces.push({ k: "mute", text: " · " + t("reads: {list}", { list: reads.join(", ") }) });
      if (changes.length) pieces.push({ k: "mute", text: " · " + t("changes: {list}", { list: changes.join(", ") }) });
      return text(pieces, "small");
    }),
  };
}

/** change reads a change from a call's input, or a dry run's would_invoke. */
function change(s: Values, l: Call, input: Any, out: Any): Change {
  const isHTTP = isObj(input) && (input.method !== undefined || input.path !== undefined);
  const isLDAP = isObj(input) && (input.dn !== undefined || input.group_dn !== undefined);
  if (isHTTP) return httpChange(s, l, input);
  if (isLDAP) return ldapChange(s, l, input, out);
  const action = humanize(l.action || l.tool || t("change")).toLowerCase();
  const what = l.connection ? t("{action} on {system}", { action, system: l.connection }) : action;
  return { verb: "do", what, rows: isObj(input) ? Object.entries(input).map(([k, v]) => ({ field: label(k), before: null, after: v })) : [] };
}

export interface CallView {
  head: Piece[];
  body: Block[];
}

/** callView is a call in words: a line saying what it did, and the records, the change or the error. */
export function callView(s: Values, l: Call): CallView {
  const made = callParts(s, l);
  return { head: rich(s, made.head), body: made.body.filter((b): b is Block => b !== null) };
}

function callParts(s: Values, l: Call): Made {
  const input = parse(l.input_ai);
  const out = parse(l.output_ai);
  if (l.change && l.tool !== "test_connection") {
    const would = isObj(out) && isObj(out.would_invoke) ? out.would_invoke : null;
    const c = change(s, l, input, out);
    const body: (Block | null)[] = [changeBlock(c.rows)];
    if (!l.ok && !l.refused && l.approval !== "requested") body.push(errorBody(s, l, out));
    if (l.refused && l.output_ai) body.push(text(rich(s, l.output_ai), "mute"));
    body.push(changeStatus(l, would ? out.problems : undefined));
    return { head: changeHead(c, l), body };
  }
  if (l.refused) return { head: headFor(l, "refused"), body: [text(rich(s, l.output_ai || ""))] };
  const failed = !l.ok || (isObj(out) && typeof out.status === "number" && out.status >= 400);
  if (failed) {
    let head = headFor(l, "failed");
    if (isObj(input) && input.path !== undefined) {
      const r = resource(input.path);
      head = t("Could not read {thing}", { thing: r.id !== undefined ? r.noun + " " + r.id : r.nouns });
    }
    return { head, body: [errorBody(s, l, out)] };
  }
  if (l.tool === "connections") return { head: headFor(l), body: [connectionsBody(out) || block(s, out)] };
  const rows = isObj(out) ? directoryRows(out) : undefined;
  if (rows) return directoryRead(s, l, input, out, rows);
  if (isObj(out) && typeof out.status === "number" && (out.json !== undefined || out.body !== undefined)) {
    return httpRead(s, isObj(input) ? input : {}, out);
  }
  if (out === undefined) return { head: headFor(l), body: [l.output_ai ? text(rich(s, l.output_ai)) : null] };
  const ml = mainList(out);
  if (ml && ml.list.length && ml.list.every(isObj)) {
    const things = ml.list.length === 1 ? singular(ml.nouns) : ml.nouns;
    return { head: t("{head}: {n} {things}", { head: headFor(l), n: ml.list.length, things }), body: [block(s, out)] };
  }
  return { head: headFor(l), body: [block(s, out)] };
}

/** summaryPieces is the summary of a free text the AI tool got, ready to show. */
export function summaryView(s: Values, p: Summary) {
  const sum = p.summary || {};
  return {
    intent: sum.intent ? rich(s, sum.intent) : null,
    facts: (sum.facts || []).map((f) => rich(s, f)),
    concerns: (sum.concerns || []).length ? t("About: {list}", { list: (sum.concerns || []).join(", ") }) : "",
  };
}

/** callState is how a call stands, for the dot and for opening it. */
export function callState(l: Call) {
  const pending = l.approval === "requested" && (!l.decision || l.decision === "pending");
  const bad = !!l.refused || !l.ok || l.decision === "rejected";
  const dot = pending ? "warn" : bad ? "bad" : l.change && !l.dry_run ? "ok" : "none";
  const kind = l.change ? (l.dry_run ? t("Checked change") : t("Change")) : t("Read");
  return { pending, bad, dot: dot as "ok" | "warn" | "bad" | "none", kind };
}

/** toolName is an AI tool's name as people know it, from its key. */
export function toolName(key?: string): string {
  if (!key) return t("AI tool");
  return key
    .split(/[-_]/)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(" ");
}

/** fillWith is text with the real values in place of the placeholders, without the placeholders. */
export const fillWith = (look: Lookup, text: string): string =>
  String(text).replace(TOKEN, (tok) => {
    const v = look.real(tok);
    return v === undefined ? tok : showInvisible(String(v));
  });

/** valuePieces is one value of a call as a line of text: words, a number, a date or a short list. */
export const valuePieces = (s: Values, v: unknown): Piece[] => val(s, v);
