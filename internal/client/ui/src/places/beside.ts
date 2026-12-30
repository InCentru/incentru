// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What a comparison of a task with the script it replaces says, in words.

import { t, tn } from "../lib/i18n";
import type { Beside, BesideCounts, BesideGroup, BesideKinds, BesideVerdict, TaskForm } from "../lib/types";

/** ENOUGH comparisons that agree, one after another, are a good time to turn the script off. */
export const ENOUGH = 3;

/** working says a comparison goes on in the background, so it is asked for again. */
export const working = (b: Pick<Beside, "state">): boolean => b.state === "reading" || b.state === "checking";

export function verdictWords(v: BesideVerdict | undefined): string {
  switch (v) {
    case "same": return t("The script and the task agree");
    case "different": return t("The script and the task differ");
    case "nothing": return t("There was nothing to compare");
  }
  return t("incentru can't say whether the script and the task agree");
}

export const verdictDot = (v: BesideVerdict | undefined): "ok" | "warn" | "bad" | "none" =>
  v === "same" ? "ok" : v === "different" ? "bad" : v === "nothing" ? "none" : "warn";

/** countWords are how many there are of each sort, without those there are none of. */
export function countWords(c: BesideCounts, kind: Beside["kind"]): string[] {
  const file = kind === "file";
  return [
    c.same - c.fine > 0 && tn(c.same - c.fine, "{n} the same", "{n} the same"),
    c.fine && tn(c.fine, "{n} different, and that's fine", "{n} different, and that's fine"),
    c.different && tn(c.different, "{n} different", "{n} different"),
    c.only_script && (file ? tn(c.only_script, "{n} only in the script's file", "{n} only in the script's file") : tn(c.only_script, "{n} only the script changed", "{n} only the script changed")),
    c.only_task && (file ? tn(c.only_task, "{n} only in the task's table", "{n} only in the task's table") : tn(c.only_task, "{n} only the task would change", "{n} only the task would change")),
    c.unseen && tn(c.unseen, "{n} that incentru can't see", "{n} that incentru can't see"),
    c.apart && tn(c.apart, "{n} left out, without a name of its own", "{n} left out, without a name of their own"),
    c.idle && tn(c.idle, "{n} that neither changes", "{n} that neither changes"),
  ].filter((x): x is string => !!x);
}

/** kindWords count what the script changed, or what the task would. */
export function kindWords(k: BesideKinds): string {
  const out = [
    k.made && tn(k.made, "{n} made", "{n} made"),
    k.changed && tn(k.changed, "{n} changed", "{n} changed"),
    k.turned_off && tn(k.turned_off, "{n} turned off", "{n} turned off"),
    k.removed && tn(k.removed, "{n} removed", "{n} removed"),
  ].filter(Boolean);
  return out.length ? out.join(", ") : t("nothing");
}

/** groupTitle is what the differences of a group are about. */
export const groupTitle = (g: Pick<BesideGroup, "system" | "field" | "what">): string => [g.system, g.field || g.what].filter(Boolean).join(" · ");

export function groupWords(g: Pick<BesideGroup, "state">, kind: Beside["kind"]): string {
  switch (g.state) {
    case "only_script": return kind === "file" ? t("Only in the script's file") : t("Only the script, or somebody else meanwhile");
    case "only_task": return kind === "file" ? t("Only in the task's table") : t("Only the task");
    case "unseen": return t("incentru can't see whether the script did this");
  }
  return t("Different");
}

/** toFix says there is a difference nobody called fine. */
export const toFix = (b: Pick<Beside, "groups">): boolean => b.groups.some((g) => g.state !== "unseen" && g.choice !== "fine");

/**
 * chosenColumns is the task's column for each of the script's, from the script's column for each of the
 * task's. A proposal the person took away goes as "". A column that was never matched is left out, so
 * that incentru can say when it had nothing to compare.
 */
export function chosenColumns(b: Pick<Beside, "columns" | "script_columns">, pairs: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const c of b.script_columns || []) {
    const to = Object.keys(pairs).find((x) => pairs[x] === c);
    if (to) out[c] = to;
    else if (b.columns && c in b.columns) out[c] = "";
  }
  return out;
}

/** givenTables are those the person gives the task rows of a table each time. */
export const givenTables = (form: Pick<TaskForm, "tables">) => (form.tables || []).filter((x) => x.given);

/** forAITool asks the AI tool to correct the task. It names nothing the comparison read. */
export const forAITool = (script: string): string =>
  script
    ? t("Call incentru's tasks tool again with my script {script}. It shows the task as it is saved and how it differs from the script. Correct the task so that the two agree, and give me the new one to save.", { script })
    : t("Call incentru's tasks tool again with my script. It shows the task as it is saved and how it differs from the script. Correct the task so that the two agree, and give me the new one to save.");

/**
 * differing are the stretches of a comparison's marks where the two differ, as percentages of the
 * row. A mark is one letter for one thing, with a number after it when several in a row have the
 * same one. Stretches too close to tell apart are one, so a long row stays cheap to draw.
 */
export function differing(marks: string): { left: number; width: number }[] {
  const runs = [...marks.matchAll(/([a-zA-Z])(\d*)/g)].map((m) => ({ letter: m[1], n: Number(m[2] || 1) }));
  const all = runs.reduce((sum, r) => sum + r.n, 0);
  const out: { left: number; width: number }[] = [];
  let at = 0;
  for (const { letter, n } of runs) {
    const left = (100 * at) / all;
    const width = (100 * n) / all;
    at += n;
    if (!"dSTu".includes(letter)) continue;
    const last = out[out.length - 1];
    if (last && left - (last.left + last.width) < 0.2) last.width = left + width - last.left;
    else out.push({ left, width });
  }
  return out;
}
