// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The rows a person gives for a table of a task: from a file or pasted, and which column is which.

import type { TableDraft, TaskInput, TaskTable } from "../lib/types";
import { column, columnOf, type Fill, matchOf } from "./lists";

/** From is what the person gave: a spreadsheet as base64 with its name, or rows as text. */
export type From = { name: string; data: string } | { text: string };

/** Rows are the rows given for a table, with the column that fills in each of the table's own. */
export interface Rows {
  /** What to call them: the file's name, or that they were pasted. */
  name: string;
  from: From;
  draft: TableDraft;
  fills: Record<string, Fill>;
}

/** GivenRows are the rows of a table as a check takes them. */
export type GivenRows = { draft: string; match: Record<string, string> };

/** targets are the columns a table needs, as inputs: the same helpers match both. */
export const targets = (table: Pick<TaskTable, "columns">): TaskInput[] =>
  table.columns.map((c) => ({ key: c.key, label: c.label, type: "text", required: !!c.required }) as TaskInput);

/** rowsOf are the rows that were read, matched as well as their columns' names allow. */
export const rowsOf = (name: string, from: From, draft: TableDraft): Rows =>
  ({ name, from, draft, fills: Object.fromEntries(Object.entries(draft.match || {}).filter(([, to]) => to).map(([c, to]) => [to, column(c)])) });

/** givenRows are the rows for the check, or undefined until every column that is needed has one. */
export function givenRows(table: Pick<TaskTable, "columns">, r: Rows | undefined): GivenRows | undefined {
  if (!r) return undefined;
  if (r.draft.alone) return { draft: r.draft.draft, match: {} };
  if (table.columns.some((c) => c.required && columnOf(r.fills[c.key]) === undefined)) return undefined;
  return { draft: r.draft.draft, match: matchOf(r.draft.columns, r.fills) };
}

/** textOf reads a text file as people save them: UTF-8, UTF-16 with its mark, or the old Windows letters. */
export function textOf(b: Uint8Array): string {
  if (b[0] === 0xff && b[1] === 0xfe) return new TextDecoder("utf-16le").decode(b);
  if (b[0] === 0xfe && b[1] === 0xff) return new TextDecoder("utf-16be").decode(b);
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(b);
  } catch {
    return new TextDecoder("windows-1252").decode(b);
  }
}
