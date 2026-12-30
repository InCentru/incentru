// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { t } from "./i18n";

/** at says on which lines of the script something stands: numbers, or a text like "9-12". */
export function at(lines: number[] | string): string {
  const text = typeof lines === "string" ? lines : lines.join(", ");
  return /^\d+$/.test(text) ? t("Line {line}", { line: text }) : t("Lines {lines}", { lines: text });
}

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
