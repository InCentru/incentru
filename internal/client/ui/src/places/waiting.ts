// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What Waiting for you, Tasks and Activity say about what waits, was offered and was done today, worked out from the Client's answers. Nothing here draws or asks for anything.

import { isOwn, type Answers } from "../lib/cache";
import { t, tn } from "../lib/i18n";
import { to } from "../lib/router";
import type { HealthItem, JobOffer, RoutineRun } from "../lib/types";

/** Need is one card of Waiting for you that is no change: a problem, or what a routine found. */
export interface Need {
  key: string;
  dot: "warn" | "bad";
  title: string;
  lines: string[];
  /** Where its button goes, for what routines found; a problem brings its own buttons. */
  button?: { label: string; href: string };
  /** A person who left still has access: the button goes straight to taking it away. */
  left?: boolean;
  item?: HealthItem;
  /** The routine run whose findings a "Got it" button marks as seen. */
  seen?: string;
  /** When the routine found it. A problem has no time. */
  at?: string;
}

/** Offer is the card about a job AI tools did several times that incentru can do without AI. */
export interface Offer {
  title: string;
  lines: string[];
  button: string;
  /** Where the button goes; the routine in the offer waits in the editor there. */
  href: string;
  from: JobOffer;
}

// These checks are no reason to call the person: an AI tool is optional (also one whose settings
// file incentru can't read), the first start asks for a system, and pausing was their own choice,
// shown on every screen. The tray leaves out the same ones (notNeeded in internal/client/app.go)
// and counts what routines found as this page does, so both show the same number.
const NOT_NEEDED = new Set(["ai-none", "ai-unreadable", "system-none", "paused"]);

const SHOWN_FINDINGS = 3;

export const problems = (a: Answers): HealthItem[] =>
  (a.health?.areas || []).flatMap((r) => r.items || []).filter((i) => i.problem && i.fix && !i.watched && !NOT_NEEDED.has(i.id));

/** toolName is an AI tool as people know it. The Client answers with these words for one that gave no name. */
export const toolName = (name?: string): string => (!name || name === "your AI tool" ? t("your AI tool") : name);

/** routineNeeds are what routines found and told of here, one card per routine, until marked as seen. */
function routineNeeds(a: Answers): Need[] {
  return (a.findings || []).map((r) => ({ ...routineNeed(r), at: r.finished || r.started }));
}

function routineNeed(r: RoutineRun): Need {
  const found = r.found || [];
  const lines = found.slice(0, SHOWN_FINDINGS).map((f) => f.says);
  if (found.length > SHOWN_FINDINGS) lines.push(tn(found.length - SHOWN_FINDINGS, "and {n} more", "and {n} more"));
  const systems = new Set(found.map((f) => f.system));
  const [system] = systems;
  const review = found.find((f) => f.review)?.review;
  if (review) {
    return {
      key: `routine:${r.id}`, dot: "warn", title: t("An access review is ready"), lines,
      button: { label: t("Go through it"), href: to("review", review) }, seen: r.id,
    };
  }
  const checked = found.filter((f) => f.check_up);
  if (checked.length) {
    return {
      key: `routine:${r.id}`, dot: "warn", title: t("The check-up has news"), lines,
      button: checked.length === 1 ? { label: t("Open the check-up"), href: to("checkup", checked[0].check_up) } : { label: t("Open the check-ups"), href: "#checkups" },
      seen: r.id,
    };
  }
  const left = found.filter((f) => f.topic === "left_with_access");
  if (left.length && left.length === found.length) {
    return {
      key: `routine:${r.id}`,
      dot: "warn",
      title: t("{routine} found something", { routine: r.name }),
      lines,
      button: { label: left.length === 1 && left[0].count === 1 ? t("Take their access away") : t("See who still has access"), href: to("people", "left") },
      left: left.length === 1 && left[0].count === 1,
      seen: r.id,
    };
  }
  return {
    key: `routine:${r.id}`,
    dot: "warn",
    title: t("{routine} found something", { routine: r.name }),
    lines,
    button: systems.size === 1 && system
      ? { label: t("Open {system}", { system }), href: to("connections", system) }
      : { label: t("See the routine"), href: to("routine", r.routine) },
    seen: r.id,
  };
}

/** today says in one line what AI tools did today. */
export function today(a: Answers): string {
  if (!a.activity) return "";
  const all = a.activity.today.tools || [];
  const tools = all.filter((x) => !isOwn(x.tool));
  const requests = tools.reduce((n, x) => n + x.requests, 0);
  const changes = tools.reduce((n, x) => n + x.changes, 0);
  if (!requests) return all.some((x) => x.changes) ? t("You or a routine made changes today.") : t("Nothing has happened yet today.");
  const made = tn(requests, "Today your AI tools made {n} request.", "Today your AI tools made {n} requests.");
  return changes ? `${made} ${tn(changes, "{n} of them asked for a change.", "{n} of them asked for a change.")}` : made;
}

/** offer is the job AI tools repeat, in words. */
export function offer(a: Answers): Offer | null {
  const o = a.offer;
  if (!o) return null;
  const title = tn(o.times, "Your AI did this {n} time in the last 30 days", "Your AI did this {n} times in the last 30 days");
  const what = [o.title, ...o.systems].join(" · ");
  if (o.written) {
    return { title, lines: [what, t("It wrote the steps down. Save them as a task to do this without using AI.")], button: t("See and save the task"), href: to("own-task", o.written), from: o };
  }
  if (o.steps?.length) {
    return { title, lines: [what, t("No task does this yet. Make one of these steps to do it without using AI, or ask your AI tool to write it with all the details.")], button: t("Make a task"), href: to("own-task", "new"), from: o };
  }
  return {
    title,
    lines: [
      [o.title, ...o.systems].join(" · "),
      !o.routine
        ? t("A task can do this without using AI. You choose what it does, and see any change before it's made.")
        : o.task
          ? t("incentru can do it by itself, without using AI.")
          : t("incentru can check this by itself, without using AI, and tell you when it finds something."),
    ],
    button: o.routine ? t("Set up a routine") : t("Open the task"),
    href: o.routine ? to("routine", "new") : to("task", o.task || ""),
    from: o,
  };
}

/** needs are what routines found and the problems the person can fix, in the order they show. */
export const needs = (a: Answers): Need[] => [
  ...routineNeeds(a),
  ...problems(a).map((i): Need => ({
    key: `${i.id}/${i.subject || ""}`, dot: i.id.startsWith("system-") ? "bad" : "warn", title: i.text, lines: [], item: i,
  })),
];

/** unfinished says the first questions are neither answered nor skipped. */
export const unfinished = (a: Answers): boolean => {
  const o = a.overview;
  return !!o && !!a.connections?.length && !o.first_run_closed && !(o.masking_chosen && o.ai_used);
};
