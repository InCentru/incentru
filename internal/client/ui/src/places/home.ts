// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What Home shows, worked out from the Client's answers. Nothing here draws or asks for anything.

import { forWhom } from "../lib/approvals";
import { isOwn, type Answers } from "../lib/cache";
import { narrow, type Systems } from "../lib/clients";
import { t, tn } from "../lib/i18n";
import { to } from "../lib/router";
import type { HealthItem, JobOffer } from "../lib/types";
import { jobs, type Job } from "./jobs";
import { homeRows, type SystemRow } from "./systems";

/** Need is one card under "Needs you". */
export interface Need {
  key: string;
  dot: "warn" | "bad";
  title: string;
  lines: string[];
  /** Where its button goes, for the waiting changes and what routines found; a problem brings its own buttons. */
  button?: { label: string; href: string };
  /** A person who left still has access: the button goes straight to taking it away. */
  left?: boolean;
  item?: HealthItem;
  /** The routine run whose findings a "Got it" button marks as seen. */
  seen?: string;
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

export interface HomeView {
  title: string;
  /** Set while this computer has no system: Home then shows how to start instead. */
  empty: boolean;
  needs: Need[];
  offer: Offer | null;
  jobs: Job[];
  systems: SystemRow[];
  /** How many more systems there are than those in systems. */
  more: number;
  today: string;
  /** Set while the first questions are neither answered nor skipped. */
  unfinished: boolean;
}

// These checks are no reason to call the person: an AI tool is optional (also one whose settings
// file incentru can't read), a first system is offered below, and pausing was their own choice,
// shown on every screen. The tray leaves out the same ones (notNeeded in internal/client/app.go)
// and counts what routines found as Home does, so both show the same number.
const NOT_NEEDED = new Set(["ai-none", "ai-unreadable", "system-none", "paused"]);

const SHOWN_CHANGES = 3;
const SHOWN_FINDINGS = 3;
const MANY_SYSTEMS = 12;
const SHOWN_SYSTEMS = 8;

export const problems = (a: Answers): HealthItem[] =>
  (a.health?.areas || []).flatMap((r) => r.items || []).filter((i) => i.problem && i.fix && !i.watched && !NOT_NEEDED.has(i.id));

/** toolName is an AI tool as people know it. The Client answers with these words for one that gave no name. */
export const toolName = (name?: string): string => (!name || name === "your AI tool" ? t("your AI tool") : name);

function waiting(a: Answers): { count: number; need: Need | null } {
  const changes = (a.approvals?.changes || []).filter((c) => c.state === "pending");
  // The overview is the newer answer when it says that nothing waits.
  const count = a.overview?.approvals_pending ? (a.approvals ? changes.length : a.overview.approvals_pending) : 0;
  if (!count) return { count, need: null };
  const lines = changes.slice(0, SHOWN_CHANGES).map((c) => {
    const summary = [c.summary || t("A change in {system}", { system: c.connection || "incentru" }), forWhom(c)].filter(Boolean).join(" · ");
    return t("{summary} · {tool} asked", { summary, tool: c.routine || toolName(c.ai_tool_name || c.ai_tool) });
  });
  if (changes.length > SHOWN_CHANGES) lines.push(tn(changes.length - SHOWN_CHANGES, "and {n} more", "and {n} more"));
  return {
    count,
    need: {
      key: "changes",
      dot: "warn",
      title: tn(count, "{n} change waits for your OK", "{n} changes wait for your OK"),
      lines,
      button: changes.length === 1
        ? { label: t("Review it"), href: to("approvals", changes[0].id) }
        : { label: t("Review them"), href: "#approvals" },
    },
  };
}

/** routineNeeds are what routines found and told of here, one card per routine, until marked as seen. */
function routineNeeds(a: Answers): Need[] {
  return (a.findings || []).map((r) => {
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
  });
}

function greeting(now: Date, n: number | null): string {
  const h = now.getHours();
  if (h >= 4 && h < 12) {
    return n === null ? t("Good morning.")
      : n ? tn(n, "Good morning. {n} thing needs you.", "Good morning. {n} things need you.")
        : t("Good morning. Nothing needs you right now.");
  }
  if (h >= 12 && h < 18) {
    return n === null ? t("Good afternoon.")
      : n ? tn(n, "Good afternoon. {n} thing needs you.", "Good afternoon. {n} things need you.")
        : t("Good afternoon. Nothing needs you right now.");
  }
  return n === null ? t("Good evening.")
    : n ? tn(n, "Good evening. {n} thing needs you.", "Good evening. {n} things need you.")
      : t("Good evening. Nothing needs you right now.");
}

function today(a: Answers): string {
  if (!a.activity) return "";
  const all = a.activity.today.tools || [];
  const tools = all.filter((x) => !isOwn(x.tool));
  const requests = tools.reduce((n, x) => n + x.requests, 0);
  const changes = tools.reduce((n, x) => n + x.changes, 0);
  if (!requests) return all.some((x) => x.changes) ? t("You or a routine made changes today.") : t("Nothing has happened yet today.");
  const made = tn(requests, "Today your AI tools made {n} request.", "Today your AI tools made {n} requests.");
  return changes ? `${made} ${tn(changes, "{n} of them asked for a change.", "{n} of them asked for a change.")}` : made;
}

function offer(a: Answers): Offer | null {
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

/** some are the systems that need the person and a few others, once there are many. */
function some(all: SystemRow[]): SystemRow[] {
  if (all.length <= MANY_SYSTEMS) return all;
  return [...all.filter((s) => s.dot === "bad"), ...all.filter((s) => s.dot !== "bad").slice(0, SHOWN_SYSTEMS)];
}

/** homeView is what Home shows, of every system or only of those in systems. */
export function homeView(every: Answers, now: Date, systems: Systems = null): HomeView {
  const a = narrow(every, systems);
  const { count, need } = waiting(a);
  const found = problems(a);
  const told = routineNeeds(a);
  const o = a.overview;
  const empty = every.connections?.length === 0;
  const rows = homeRows(a);
  const shown = some(rows);
  const needs: Need[] = found.map((i) => ({
    key: `${i.id}/${i.subject || ""}`, dot: i.id.startsWith("system-") ? "bad" : "warn", title: i.text, lines: [], item: i,
  }));
  needs.unshift(...told);
  if (need) needs.unshift(need);
  // Until the checks answer, "nothing needs you" would be a guess.
  const known = !!o && !!a.health && !empty;
  return {
    title: greeting(now, needs.length || known ? count + told.length + found.length : null),
    empty,
    needs,
    offer: empty ? null : offer(a),
    jobs: jobs(a),
    systems: shown,
    more: rows.length - shown.length,
    today: today(a),
    unfinished: !!o && !empty && !o.first_run_closed && !(o.masking_chosen && o.ai_used),
  };
}
