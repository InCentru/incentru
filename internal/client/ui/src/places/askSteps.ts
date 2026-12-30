// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The changes of one request as its page lists them, and whether the AI tool sees them differently.

import type { ApprovalDetail, Part, Seen } from "../lib/approvals";
import { t } from "../lib/i18n";
import type { Preview, PreviewRow } from "../lib/types";
import { split } from "./changes";

export interface Cell {
  before?: string;
  after: string;
  seen?: NonNullable<Seen["rows"]>[number];
}
export interface AskStep {
  p: Preview;
  seen?: Seen;
  /** What it does, in words and values. */
  does: Part[];
  rows: { field: string; cell: Cell }[];
}

/** changesOf is each change of a request, with the rows that say something. */
export function changesOf(of: ApprovalDetail): AskStep[] {
  const many = !!of.steps?.length;
  const all: Preview[] = many ? of.steps! : of.preview ? [of.preview] : [];
  return all.map((p, i) => {
    const seen = many ? of.steps_ai?.[i] : of.preview_ai;
    const { read, sent } = split(p.rows);
    const shows = new Set<PreviewRow>([...read, ...sent]);
    return {
      p, seen,
      does: (many && of.step_parts?.[i]) || [{ text: p.does || p.summary || p.target || t("Step {n}", { n: i + 1 }), seen: seen?.target, hidden: seen?.target_hidden }],
      rows: (p.rows || []).flatMap((r, at) => (shows.has(r)
        ? [{ field: r.field, cell: { before: r.has_before ? r.before || t("nothing") : undefined, after: r.after || t("nothing"), seen: seen?.rows?.[at] } }]
        : [])),
    };
  });
}

/** isStep tells a change from a sentence about the whole task, such as when it runs. */
export const isStep = ({ p }: Pick<AskStep, "p">): boolean => !!(p.system || p.target || p.rows?.length || p.undo);

/** besidesWho is a step's rows without those that only repeat who or what its sentence is about. */
export const besidesWho = ({ p, does, rows }: AskStep): AskStep["rows"] => {
  const said = new Set([p.target, ...(does.length > 1 ? does.map((d) => d.text) : [])]);
  return rows.filter((r) => r.cell.before !== undefined || !said.has(r.cell.after));
};

/** otherwise says the AI tool has something else in place of a text. seen is undefined when that isn't known. */
export const otherwise = (text: string, seen?: string, hidden?: boolean): boolean => !!hidden || (seen !== undefined && (seen || t("nothing")) !== text);

const swaps = (parts?: Part[]) => !!parts?.some((p) => otherwise(p.text, p.seen, p.hidden));

/** differs says the page would look different the way the AI tool sees it. */
export function differs(of: ApprovalDetail): boolean {
  return swaps(of.summary_parts) || swaps(of.why_parts) || (of.tool === "run_task" && swaps(of.name_parts)) || changesOf(of).some((s) =>
    (!!of.steps?.length && swaps(s.does)) || s.rows.some(({ cell: c }) => !!c.seen
      && ((c.before !== undefined && otherwise(c.before, c.seen.before || "", c.seen.before_hidden)) || otherwise(c.after, c.seen.after || "", c.seen.after_hidden))));
}
