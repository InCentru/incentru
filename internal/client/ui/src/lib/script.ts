// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { t } from "./i18n";

/** at says on which lines of the script something stands: numbers, or a text like "9-12". */
export function at(lines: number[] | string): string {
  const text = typeof lines === "string" ? lines : lines.join(", ");
  return /^\d+$/.test(text) ? t("Line {line}", { line: text }) : t("Lines {lines}", { lines: text });
}

const ADDRESSES = ["uri", "url", "host", "base_url", "address", "server"];

/** addressIn is the setting that says where a system is, among what is known of it, or "". */
export const addressIn = (set: Record<string, unknown>): string => ADDRESSES.find((k) => typeof set[k] === "string" && set[k]) ?? "";

/** linesOf says on which line of the script each setting of its system number i stands. */
export function linesOf(view: ScriptView, i: number): Record<string, number> {
  const lines: Record<string, number> = {};
  for (const [k, v] of Object.entries(view.Settings?.[i] || {})) {
    lines[k] = view.Marks?.find((m) => m.Value === v)?.Lines[0] || view.Systems?.[i]?.Lines[0] || 0;
  }
  return lines;
}

/** whereIs says which server the script names for its system number i and on which line, or only the lines when it names none. */
export function whereIs(view: ScriptView, i: number): string {
  const set = view.Settings?.[i] || {};
  const address = set[addressIn(set)];
  if (!address) return at(view.Systems?.[i]?.Lines || []);
  const line = view.Marks?.find((m) => m.Value && (m.Value === address || (m.Kind === "server" && address.includes(m.Value))))?.Lines[0];
  return line ? t("{address}, on line {line}", { address, line }) : address;
}

/** lineSet are the lines a text like "3, 9-12" names. */
export function lineSet(text: string | undefined): Set<number> {
  const out = new Set<number>();
  for (const part of (text || "").split(",")) {
    const [from, to = from] = part.split("-").map((x) => Number.parseInt(x, 10));
    for (let n = from; n <= to && out.size < 1000; n++) out.add(n);
  }
  return out;
}

/** isScript says a file dropped on the app is one to start from, by its name. */
export const isScript = (name: string): boolean => /\.(ps1|psm1|py|sh|bash|zsh|ksh|bat|cmd|sql|js|mjs|cjs|ts|vbs|pl|rb|php|lua|kts|groovy)$/i.test(name);

export interface Source {
  Name: string;
  Raw: string;
  Show: string[];
  Hide: Record<string, string>;
  Choose: Record<string, string>;
  KeepOriginal: boolean;
}

export interface Mark {
  Token: string;
  Kind: string;
  Value?: string;
  Sure: boolean;
  SignIn: boolean;
  Lines: number[];
}

export interface System {
  Key: string;
  Is: string;
  State: string;
  Name: string;
  Suggest: string;
  Connection: string;
  Lines: number[];
  Choices?: { ID: string; Name: string }[];
}

export interface ScriptView {
  ID: string;
  Name: string;
  Language: string;
  Text: string;
  Off: number[] | null;
  Marks: Mark[] | null;
  Systems: System[] | null;
  Settings: Record<string, Record<string, string>> | null;
  Request: string;
  Task: string;
  Ask: boolean;
}

export function source(name: string, raw: Uint8Array): Source {
  let binary = "";
  for (const byte of raw) binary += String.fromCharCode(byte);
  return { Name: name, Raw: btoa(binary), Show: [], Hide: {}, Choose: {}, KeepOriginal: false };
}

export function correct(src: Source, value: string, kind?: string): Source {
  const Show = src.Show.filter((x) => x !== value);
  const Hide = { ...src.Hide };
  if (kind) Object.defineProperty(Hide, value, { value: kind, enumerable: true });
  else {
    delete Hide[value];
    Show.push(value);
  }
  return { ...src, Show, Hide };
}

export function scriptLines(view: ScriptView) {
  const marks = new Map((view.Marks || []).map((m) => [m.Token, m]));
  const off = new Set(view.Off);
  return view.Text.split("\n").map((line, i) => ({
    off: off.has(i + 1),
    parts: line.split(/(\[[a-z]+ \d+\])/).filter(Boolean).map((text) => ({ text, mark: marks.get(text) })),
  }));
}
