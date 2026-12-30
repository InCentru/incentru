// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A formula of a task as pieces a person can choose: words, values, and what is done to them. The
// formula's text is what runs. What has no piece stays as the text it is, so nothing is lost by
// opening a formula and changing another part of it.

import { quote, unquote } from "./cel";

/** Op is something done to a text. */
export type Op = { do: "lower" | "upper" | "capital" | "plain" | "trim" } | { do: "first"; n: number } | { do: "date"; as: string };

export type Piece =
  | { is: "words"; words: string }
  /** The place of a value, as item.name, ask.key, steps.key.name or today. */
  | { is: "value"; path: string; ops: Op[] }
  /** Text of a formula that has no pieces of its own. */
  | { is: "other"; text: string };

export type Node =
  /** Pieces one after another, and what is done to all of them together. */
  | { is: "join"; parts: Piece[]; ops: Op[] }
  | { is: "list"; items: Node[] }
  | { is: "map"; entries: { name: string; value: Node }[] };

export const join = (...parts: Piece[]): Node => ({ is: "join", parts, ops: [] });

const NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;
const SIMPLE = ["lower", "upper", "capital", "plain", "trim"];
const CLOSES: Record<string, string> = { "(": ")", "[": "]", "{": "}" };

/** cut splits a formula at a mark that stands outside its texts and brackets; undefined when those do not end. */
function cut(text: string, mark: string): string[] | undefined {
  const out: string[] = [];
  const open: string[] = [];
  let from = 0;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (c === "'" || c === '"') {
      for (i++; i < text.length && text[i] !== c; i++) if (text[i] === "\\") i++;
      if (i >= text.length) return undefined;
    } else if (CLOSES[c]) open.push(CLOSES[c]);
    else if (c === ")" || c === "]" || c === "}") {
      if (open.pop() !== c) return undefined;
    } else if (!open.length && c === mark) {
      out.push(text.slice(from, i));
      from = i + 1;
    }
  }
  if (open.length) return undefined;
  out.push(text.slice(from));
  return out;
}

/** hasSign says something other than a joining + stands outside the texts and brackets. */
const hasSign = (text: string): boolean => [..."?:<>=!&|*/%-"].some((c) => cut(text, c)?.length !== 1) || / in /.test(outside(text));

/** outside is the formula without its texts. */
const outside = (text: string): string => text.replace(/'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"/g, "''");

function readPath(text: string): string | undefined {
  if (text === "today") return text;
  const names: string[] = [];
  const next = /\s*(?:\.?([A-Za-z_]\w*)|\[('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")\])\s*/y;
  while (next.lastIndex < text.length) {
    const at = next.lastIndex;
    const m = next.exec(text);
    if (!m || (at === 0) !== (!!m[1] && !m[0].trim().startsWith("."))) return undefined;
    const name = m[1] ?? unquote(m[2]);
    if (!name || name.includes(".")) return undefined;
    names.push(name);
  }
  return ["item", "ask", "steps"].includes(names[0]) && (names.length > 1 || names[0] === "item") ? names.join(".") : undefined;
}

const writePath = (path: string): string => path.split(".").map((x, i) => (i === 0 ? x : NAME.test(x) ? "." + x : `[${quote(x)}]`)).join("");

const other = (text: string): Node => join({ is: "other", text });
const single = (n: Node): Piece | undefined => (n.is === "join" && n.parts.length === 1 && !n.ops.length ? n.parts[0] : undefined);

/** parse reads a formula as pieces. A part it has none for is an "other" piece. */
export function parse(formula: string): Node {
  const text = formula.trim();
  if (!text) return join();
  if (cut(text, "\0") === undefined || hasSign(text)) return other(text);
  const parts = cut(text, "+")!;
  if (parts.length > 1) {
    const out: Piece[] = [];
    for (const p of parts) {
      const n = parse(p);
      // Adding lists together, or a part with something done to all of it, has no pieces.
      if (!p.trim() || n.is !== "join" || (n.ops.length && n.parts.length > 1)) return other(text);
      const one = n.parts[0];
      // Numbers are added up, not joined, unless a text is among them.
      if (one?.is === "other" && /^[\d.]+$/.test(one.text)) return other(text);
      out.push(...n.parts);
    }
    return { is: "join", parts: out, ops: [] };
  }
  const words = /^(['"])/.test(text) && !/\\[^n\\'"]/.test(text) ? unquote(text) : undefined;
  if (words !== undefined) return join({ is: "words", words });
  const inner = text.slice(1, -1);
  if (text[0] === "(" && text.endsWith(")") && cut(inner, "\0")) {
    const n = parse(inner);
    return single(n)?.is === "other" ? other(text) : n;
  }
  if (text[0] === "[" && text.endsWith("]") && cut(inner, "\0")) {
    return { is: "list", items: inner.trim() ? cut(inner, ",")!.map(parse) : [] };
  }
  if (text[0] === "{" && text.endsWith("}") && cut(inner, "\0")) {
    const entries = [];
    for (const e of inner.trim() ? cut(inner, ",")! : []) {
      const [k, ...v] = cut(e, ":")!;
      const name = unquote(k);
      if (name === undefined || v.length !== 1) return other(text);
      entries.push({ name, value: parse(v[0]) });
    }
    return { is: "map", entries };
  }
  const call = /^([a-z]+)\((.*)\)$/s.exec(text);
  if (call && cut(call[2], "\0")) {
    const args = cut(call[2], ",")!;
    let op: Op | undefined;
    if (SIMPLE.includes(call[1]) && args.length === 1) op = { do: call[1] } as Op;
    else if (call[1] === "first" && args.length === 2 && /^\s*\d{1,4}\s*$/.test(args[1])) op = { do: "first", n: Number(args[1]) };
    else if (call[1] === "date" && args.length === 2 && unquote(args[1]) !== undefined) op = { do: "date", as: unquote(args[1])! };
    const n = op && parse(args[0]);
    if (!op || !n || n.is !== "join" || !n.parts.length) return other(text);
    const one = single(n);
    if (one?.is === "other" || one?.is === "words") return other(text);
    if (one) return join({ ...one, ops: [...one.ops, op] });
    return { ...n, ops: [...n.ops, op] };
  }
  const path = readPath(text);
  return path ? join({ is: "value", path, ops: [] }) : other(text);
}

const wrap = (text: string, ops: Op[]): string =>
  ops.reduce((x, op) => (op.do === "first" ? `first(${x}, ${op.n})` : op.do === "date" ? `date(${x}, ${quote(op.as)})` : `${op.do}(${x})`), text);

const writePiece = (p: Piece, among: boolean): string =>
  p.is === "words" ? quote(p.words) : p.is === "value" ? wrap(writePath(p.path), p.ops) : among && hasSign(p.text) ? `(${p.text})` : p.text;

/** write is the formula of the pieces. */
export function write(n: Node): string {
  if (n.is === "list") return `[${n.items.map(write).join(", ")}]`;
  if (n.is === "map") return `{${n.entries.map((e) => `${quote(e.name)}: ${write(e.value)}`).join(", ")}}`;
  return wrap(n.parts.map((p) => writePiece(p, n.parts.length > 1)).join(" + ") || "''", n.ops);
}

/** parseText reads a text with values in braces as pieces; undefined when a brace has no pair. */
export function parseText(text: string): Node | undefined {
  const parts: Piece[] = [];
  let words = "";
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if ((c === "{" || c === "}") && text[i + 1] === c) {
      words += c;
      i++;
    } else if (c === "{") {
      const end = text.indexOf("}", i);
      if (end < 0) return undefined;
      if (words) parts.push({ is: "words", words });
      words = "";
      parts.push({ is: "value", path: text.slice(i + 1, end).trim(), ops: [] });
      i = end;
    } else if (c === "}") return undefined;
    else words += c;
  }
  if (words) parts.push({ is: "words", words });
  return { is: "join", parts, ops: [] };
}

/** writeText is the pieces as a text with values in braces; undefined when something is done to one of them. */
export function writeText(n: Node): string | undefined {
  if (n.is !== "join" || n.ops.length || n.parts.some((p) => p.is === "other" || (p.is === "value" && p.ops.length))) return undefined;
  return n.parts.map((p) => (p.is === "words" ? p.words.replaceAll("{", "{{").replaceAll("}", "}}") : p.is === "value" ? `{${p.path}}` : "")).join("");
}

/** paths are the values a formula or a text with braces reads. */
export function paths(v: { text?: string; formula?: string }): string[] {
  if (v.text !== undefined) {
    const n = parseText(v.text);
    return n?.is === "join" ? n.parts.flatMap((p) => (p.is === "value" ? [p.path] : [])) : [];
  }
  const text = (v.formula || "").replace(/\[\s*(['"])([^'"\\]+)\1\s*\]/g, ".$2");
  return [...outside(text).matchAll(/(?<![\w.$@-])(?:today|item|ask|steps)(?:\.[\w$@-]+)*/g)].map((m) => m[0]);
}
