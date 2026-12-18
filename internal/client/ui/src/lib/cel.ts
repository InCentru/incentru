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
