// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The changes that wait for a person's OK, and deciding them. Activity, one change in full and an
// AI session all decide through decide, so the words after a decision are the same everywhere.

import { post } from "./api";
import { t, tn } from "./i18n";
import { kept } from "./own";
import { toast } from "./store.svelte";
import type { Suggestion } from "./suggest";
import type { OwnTaskLook, Preview, StopRule, TaskShown, ThingsSum } from "./types";

/** Approval is one change an AI tool or a routine asked for, as /api/approvals lists it. */
export interface Approval {
  id: string;
  ai_tool: string;
  ai_tool_name?: string;
  tool: string;
  connection?: string;
  action?: string;
  requested: string;
  routine?: string;
  expires: string;
  decided?: string;
  /** The app paired with the server that decided the change, when one did. */
  decided_by?: string;
  /** pending, approved, rejected, used or expired. */
  state: string;
  /** Up to three of the real values the change names. */
  names?: string[];
  summary?: string;
  first?: string;
  undo?: string;
  /** Why the AI tool says the change is needed, with the real values, when it said. */
  why?: string;
  /** The task's or action's name. */
  title?: string;
  /** An action the user added does it, or it asks to add one. */
  own?: boolean;
  /** Why the task stopped before it changed anything: it would change more than it may. */
  stopped?: string;
  /** Whose change it is, whose OK is missing and who gave theirs, under the rules about who may do what. */
  for?: string;
  needs_ok?: string[];
  ok_by?: string[];
  /** This person's yes would not count. With may_refuse they can still say no. */
  not_yours?: boolean;
  may_refuse?: boolean;
  /** summary and first say all it does. */
  simple?: boolean;
  /** The same for changes that can be answered together. */
  kind?: string;
  /** It was answered with words for the AI tool. */
  tell?: boolean;
}

export interface ApprovalList {
  on: boolean;
  changes: Approval[] | null;
}

export interface ApprovalRead {
  connection: string;
  tool: string;
  input?: string;
  texts?: number;
  summaries?: number;
  time: string;
  n?: number;
}

/** Seen is what the AI tool knows of one change, row by row as in its Preview. */
export interface Seen {
  target?: string;
  target_hidden?: boolean;
  rows?: { before?: string; before_hidden?: boolean; after?: string; after_hidden?: boolean }[];
}

/** Part is a piece of a sentence. seen is what the AI tool has in its place, and hidden a value it does not know. */
export interface Part {
  text: string;
  seen?: string;
  hidden?: boolean;
}

export interface StoryStep {
  at: string;
  kind: "read" | "change" | "failed" | "refused" | "asked";
  title?: string;
  connection?: string;
  times: number;
  found?: number;
}

/** Story is what the AI session did before it asked. A step of the kind "asked" is an earlier request. */
export interface Story {
  started: string;
  reads: number;
  changes: number;
  earlier?: number;
  steps: StoryStep[];
}

/** BrakeOver is the rule a run was over: n things of the rule's kind. */
export type BrakeOver = StopRule & { n: number };

/** BrakeRun is one earlier run of a task that stops when it would change too much. */
export interface BrakeRun {
  at: string;
  made: number;
  changed: number;
  turned_off: number;
  removed: number;
  read: number;
  released?: boolean;
  /** A person chose some of its things. */
  picked?: boolean;
  /** Why it stopped before it changed anything. */
  stopped?: BrakeOver;
}

/** ApprovalDetail is one change in full, with the real values filled in. */
export interface ApprovalDetail extends Approval {
  input: string;
  input_ai: string;
  values?: Record<string, unknown>;
  filled: number;
  values_kept: boolean;
  session?: string;
  n?: number;
  read?: ApprovalRead[];
  read_more?: number;
  preview?: Preview;
  task?: string;
  steps?: Preview[];
  comparisons?: TaskShown[];
  /** The task it runs, when an AI tool wrote it. */
  written?: { id: string; look: OwnTaskLook; saved?: string };
  reason?: string;
  /** The lists the task goes through. Their things are read only when values_kept. */
  lists?: (ThingsSum & { title: string })[];
  preview_ai?: Seen;
  steps_ai?: Seen[];
  /** summary, what each step does, why and names, cut into words and values. */
  summary_parts?: Part[];
  step_parts?: Part[][];
  why_parts?: Part[];
  name_parts?: Part[];
  story?: Story;
  /** What came of it once it was used. ok is missing while that isn't known. */
  result?: { ok?: boolean; run?: string; undo_until?: string };
  /** A hidden field the AI session needed. */
  field?: Suggestion;
  routine_id?: string;
  /** The task of that routine that stopped. */
  stopped_task?: string;
  /** This run and the ones before it, the newest first. */
  runs?: BrakeRun[];
}

export interface Decision {
  id: string;
  state?: string;
  error?: string;
  routine?: string;
}

/** who is who asked for the change, in words. */
export const who = (c: Pick<Approval, "routine" | "ai_tool_name" | "ai_tool">): string =>
  c.routine || c.ai_tool_name || c.ai_tool || t("Your AI tool");

/** humanize turns an action's key into words: set_password → "Set password". */
export function humanize(key?: string): string {
  const s = String(key || "")
    .replace(/[_.-]+/g, " ")
    .replace(/([a-z])([A-Z])/g, "$1 $2")
    .trim()
    .toLowerCase();
  return s ? s.charAt(0).toUpperCase() + s.slice(1) : "";
}

/** sentence is what the change does, in one line. */
export function sentence(c: Pick<Approval, "summary" | "action" | "connection">): string {
  if (c.summary) return c.summary;
  const what = humanize(c.action) || t("A change");
  return c.connection ? t("{what} in {system}", { what, system: c.connection }) : what;
}

/** forWhom says who or what a task was asked for, with the real values its request names: its sentence only counts changes. */
export function forWhom(c: { tool?: string; names?: string[] }): string {
  return c.tool === "run_task" && c.names?.length ? t("For {names}", { names: c.names.join(", ") }) : "";
}

/** minutesLeft is how many whole minutes a waiting change can still be decided, 0 once it can't. */
export const minutesLeft = (expires: string, now = Date.now()): number =>
  Math.max(0, Math.ceil((new Date(expires).getTime() - now) / 60000));

/** timeLeft says minutes in words, in hours when there are many. */
export const timeLeft = (minutes: number): string =>
  minutes > 90 ? tn(Math.round(minutes / 60), "{n} hour left", "{n} hours left") : tn(minutes, "{n} minute left", "{n} minutes left");

/** AT_ONCE is how many changes one request may answer. */
const AT_ONCE = 50;

/**
 * decide approves or declines the changes ids at once, says how it went and returns the results.
 * With quiet, the page says it. With tell, reason is an answer for the AI tool, which may ask again.
 */
export async function decide(ids: string[], choice: "approve" | "reject", reason = "", { quiet = false, tell = false } = {}): Promise<Decision[]> {
  const results: Decision[] = [];
  for (let i = 0; i < ids.length; i += AT_ONCE) {
    const part = ids.slice(i, i + AT_ONCE);
    try {
      const out = await post<{ results?: Decision[] }>("/api/approvals/decide", { ids: part, decision: choice, reason, tell: tell || undefined });
      results.push(...(out.results || []));
    } catch (e) {
      // What was sent before is answered, and must be told as such.
      if (!i) throw e;
      results.push(...ids.slice(i).map((id) => ({ id, error: (e as Error).message })));
      break;
    }
  }
  if (quiet) return results;
  const done = results.filter((r) => !r.error).length;
  const failed = results.filter((r) => r.error);
  const byRoutine = results.filter((r) => !r.error).every((r) => r.routine);
  if (done && byRoutine && choice === "approve") {
    toast(done === 1 ? t("Approved. The routine goes ahead now.") : tn(done, "{n} change approved: the routine goes ahead now.", "{n} changes approved: the routines go ahead now."));
  } else if (done) {
    toast(
      choice === "approve"
        ? done === 1
          ? results.some((r) => r.state === "used") ? kept() : t("Approved: your AI tool can go ahead once.")
          : tn(done, "{n} change approved: your AI tool can go ahead once with each.", "{n} changes approved: your AI tool can go ahead once with each.")
        : done === 1
          ? t("Declined: nothing was changed.")
          : tn(done, "{n} change declined: nothing was changed.", "{n} changes declined: nothing was changed."),
    );
  }
  if (failed.length) {
    toast(
      failed.length === 1
        ? t("One change was not decided: {error}", { error: failed[0].error || "" })
        : tn(failed.length, "{n} change was not decided: {error}", "{n} changes were not decided: {error}", { error: failed[0].error || "" }),
      true,
    );
  }
  return results;
}
