// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Values written as CEL, the expression language a routine's inputs and conditions use.

/** quote is a CEL string literal: in single quotes, with \ and ' escaped. */
export const quote = (s: string): string => "'" + s.replaceAll("\\", "\\\\").replaceAll("'", "\\'").replaceAll("\n", "\\n") + "'";

/** literal writes a value as CEL: a string, a number, yes or no, a list or a map. */
export function literal(v: unknown): string {
  if (v === null || v === undefined) return "null";
  if (typeof v === "string") return quote(v);
  if (typeof v === "number") return Number.isFinite(v) ? String(v) : "0";
  if (typeof v === "boolean") return v ? "true" : "false";
  if (Array.isArray(v)) return "[" + v.map(literal).join(", ") + "]";
  if (typeof v === "object") {
    return "{" + Object.entries(v as Record<string, unknown>).map(([k, x]) => `${quote(k)}: ${literal(x)}`).join(", ") + "}";
  }
  return quote(String(v));
}

/** unquote reads a CEL string literal back, or gives undefined when s is not one. */
export function unquote(s: string): string | undefined {
  const m = /^'((?:[^'\\]|\\.)*)'$/.exec(s.trim()) || /^"((?:[^"\\]|\\.)*)"$/.exec(s.trim());
  if (!m) return undefined;
  return m[1].replace(/\\(.)/g, (_, c: string) => (c === "n" ? "\n" : c));
}

/** readList reads back a list of strings as literal writes it, or gives undefined for anything else. */
export function readList(s: string): string[] | undefined {
  const t = s.trim();
  if (!t.startsWith("[") || !t.endsWith("]")) return undefined;
  const item = /\s*('(?:[^'\\]|\\.)*')\s*(,|$)/y;
  const body = t.slice(1, -1);
  const out: string[] = [];
  while (item.lastIndex < body.length) {
    const m = item.exec(body);
    if (!m) return undefined;
    out.push(unquote(m[1])!);
  }
  return out;
}

/** readMap reads back a map of strings as literal writes it, or gives undefined for anything else. */
export function readMap(s: string): Record<string, string> | undefined {
  const t = s.trim();
  if (!t.startsWith("{") || !t.endsWith("}")) return undefined;
  const pair = /\s*('(?:[^'\\]|\\.)*')\s*:\s*('(?:[^'\\]|\\.)*')\s*(,|$)/y;
  const body = t.slice(1, -1);
  const out: Record<string, string> = {};
  pair.lastIndex = 0;
  while (pair.lastIndex < body.length) {
    const m = pair.exec(body);
    if (!m) return undefined;
    out[unquote(m[1])!] = unquote(m[2])!;
  }
  return out;
}
