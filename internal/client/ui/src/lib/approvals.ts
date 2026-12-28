// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The changes that wait for a person's OK, and deciding them. Activity, one change in full and an
// AI session all decide through decide, so the words after a decision are the same everywhere.

import { post } from "./api";
import { t, tn } from "./i18n";
import { toast } from "./store.svelte";
import type { OwnTaskLook, Preview, ThingsSum } from "./types";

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
  /** The task it runs, when an AI tool wrote it. */
  written?: { id: string; look: OwnTaskLook; saved?: string };
  reason?: string;
  /** The lists the task goes through. Their things are read only when values_kept. */
  lists?: (ThingsSum & { title: string })[];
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

/** decide approves or declines the changes ids at once, says how it went and returns the results. */
export async function decide(ids: string[], choice: "approve" | "reject", reason = ""): Promise<Decision[]> {
  const out = await post<{ results?: Decision[] }>("/api/approvals/decide", { ids, decision: choice, reason });
  const results = out.results || [];
  const done = results.filter((r) => !r.error).length;
  const failed = results.filter((r) => r.error);
  const byRoutine = results.filter((r) => !r.error).every((r) => r.routine);
  if (done && byRoutine && choice === "approve") {
    toast(done === 1 ? t("Approved. The routine goes ahead now.") : tn(done, "{n} change approved: the routine goes ahead now.", "{n} changes approved: the routines go ahead now."));
  } else if (done) {
    toast(
      choice === "approve"
        ? done === 1
          ? t("Approved: your AI tool can go ahead once.")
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
