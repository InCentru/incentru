// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What a task's plan or an approval would change, line by line, and a report as a spreadsheet file.

import { t, tn } from "../lib/i18n";
import { yours } from "../lib/own";
import type { PreviewRow, TaskShown, TaskSystemView } from "../lib/types";
import { changing } from "./tasks";

export interface ChangeRow {
  system: string;
  /** What the change does and to whom, in one sentence. */
  does: string;
  /** What is known of when or how it is worked out. */
  note?: string;
  /** What undoing the change does, when there is more to say than that incentru can do it. */
  undoHow?: string;
  /** incentru can take the change back. */
  back?: boolean;
  /** Each value it sets. */
  rows: PreviewRow[];
  /** It already is so: nothing is changed. */
  same?: boolean;
  /** A problem with this change, in words. */
  problem?: string;
}

/** changes are what a task will change, one row for each change, system by system. */
export function changes(systems: TaskSystemView[] | null): ChangeRow[] {
  const rows: ChangeRow[] = [];
  for (const sys of systems || []) {
    if (sys.off || sys.left_out || sys.things) continue;
    for (const step of (sys.steps || []).filter(changing)) {
      if (step.later) {
        const wait = step.wait_days ? tn(step.wait_days, "After {n} day", "After {n} days") : "";
        const known = step.does?.length ? step.does : step.names?.length ? step.names.map((n) => `${step.title}: ${n}`) : [];
        const note = [wait, step.own ? yours() : "", ...(sys.details || []), known.length || sys.details?.length ? "" : t("Worked out when it runs")].filter(Boolean).join(" · ");
        for (const does of known.length ? known : [step.title]) rows.push({ system: sys.system, does, rows: [], note: note || undefined });
        continue;
      }
      for (const item of step.items || []) {
        const problem = [step.blocked, ...(item.problems || [])].filter(Boolean).join(" ") || undefined;
        const p = item.preview;
        rows.push({
          system: sys.system, does: p?.does || p?.summary || step.title, rows: p?.rows || [], note: step.own ? yours() : undefined,
          undoHow: item.same ? undefined : p?.undo_how, back: (!item.same && step.undo === "yes") || undefined,
          problem, same: item.same || undefined,
        });
      }
    }
  }
  return rows;
}

/** undoWords say how a change is undone, or that incentru can take it back. */
export const undoWords = (r: ChangeRow): string => (r.undoHow ? `${t("Undo")}: ${r.undoHow}` : r.back ? t("can be taken back") : "");

/** split parts the values incentru read now, where they differ, from the others a change sends. A value that is empty now and stays so says nothing. */
export function split(rows?: PreviewRow[] | null): { read: PreviewRow[]; sent: PreviewRow[] } {
  const read = (rows || []).filter((r) => r.has_before && (r.before || "") !== (r.after || ""));
  return { read, sent: (rows || []).filter((r) => !read.includes(r) && !(r.has_before && !r.before && !r.after)) };
}

/** already says why nothing changes: the values as they are now, such as "Account: not locked". */
export const already = (row: ChangeRow): string => row.rows.map((r) => `${r.field}: ${r.after || t("nothing")}`).join(" · ");

/** MANY is how many sentences stand for a system's changes before the others are counted. */
const MANY = 3;

/**
 * perSystem is one row for each system, those with a problem first: its change, or what its
 * changes are when it has several.
 */
export function perSystem(rows: ChangeRow[]): (ChangeRow & { all: ChangeRow[] })[] {
  const by = new Map<string, ChangeRow[]>();
  for (const r of rows) by.set(r.system, [...(by.get(r.system) || []), r]);
  const out = [...by.entries()].map(([system, all]) => {
    const problem = [...new Set(all.map((r) => r.problem).filter(Boolean))].join(" ") || undefined;
    if (all.length === 1) return { ...all[0], problem, all };
    const undoHow = [...new Set(all.map((r) => r.undoHow).filter(Boolean))].join(" ") || undefined;
    const says = [...new Set(all.map((r) => r.does))];
    const more = says.length - MANY;
    return { system, does: [...says.slice(0, MANY), ...(more > 0 ? [tn(more, "and {n} more", "and {n} more")] : [])].join(" · "), rows: [], problem, undoHow, back: all.every((r) => r.back) || undefined, all };
  });
  return [...out.filter((r) => r.problem), ...out.filter((r) => !r.problem)];
}

/** csv is a report's results as a spreadsheet file reads them, each table with its name above it. */
export function csv(results: TaskShown[]): string {
  const line = (cells: string[]) => cells.map((c) => `"${String(c ?? "").replaceAll('"', '""')}"`).join(",");
  const table = (r: TaskShown): string[] => {
    const lines = [line([r.label])];
    if (r.columns?.length) lines.push(line(r.columns), ...(r.rows || []).map(line));
    else if (r.value || !r.parts?.length) lines.push(line([r.value || ""]));
    return [lines.join("\n"), ...(r.parts || []).flatMap(table)];
  };
  return results.flatMap(table).join("\n\n");
}
