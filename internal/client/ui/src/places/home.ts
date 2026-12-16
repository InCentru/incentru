// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What Home shows, worked out from the Client's answers. Nothing here draws or asks for anything.

import { OWN, type Answers } from "../lib/cache";
import { t, tn } from "../lib/i18n";
import { to } from "../lib/router";
import type { HealthItem } from "../lib/types";
import { jobs, type Job } from "./jobs";

/** Need is one card under "Needs you". */
export interface Need {
  key: string;
  dot: "warn" | "bad";
  title: string;
  lines: string[];
  /** Where its button goes, for the waiting changes; a problem brings its own buttons. */
  button?: { label: string; href: string };
  item?: HealthItem;
}

export interface SystemRow {
  name: string;
  logo?: string;
  connector: string;
  dot: "ok" | "bad" | "none";
  words: string;
}

export interface HomeView {
  title: string;
  /** Set while this computer has no system: Home then shows how to start instead. */
  empty: boolean;
  needs: Need[];
  jobs: Job[];
  systems: SystemRow[];
  today: string;
  /** Set while the first questions are neither answered nor skipped. */
  unfinished: boolean;
}

// These checks are no reason to call the person: an AI tool is optional, a first system is offered
// below, and pausing was their own choice, shown on every screen. The tray leaves out the same
// ones (notNeeded in internal/client/app.go), so both show the same number.
const NOT_NEEDED = new Set(["ai-none", "system-none", "paused"]);

const SHOWN_CHANGES = 3;

const problems = (a: Answers): HealthItem[] =>
  (a.health?.areas || []).flatMap((r) => r.items || []).filter((i) => i.problem && i.fix && !NOT_NEEDED.has(i.id));

/** toolName is an AI tool as people know it. The Client answers with these words for one that gave no name. */
export const toolName = (name?: string): string => (!name || name === "your AI tool" ? t("your AI tool") : name);

function waiting(a: Answers): { count: number; need: Need | null } {
  const changes = (a.approvals?.changes || []).filter((c) => c.state === "pending");
  // The overview is the newer answer when it says that nothing waits.
  const count = a.overview?.approvals_pending ? (a.approvals ? changes.length : a.overview.approvals_pending) : 0;
  if (!count) return { count, need: null };
  const lines = changes.slice(0, SHOWN_CHANGES).map((c) => {
    const summary = c.summary || t("A change in {system}", { system: c.connection || "incentru" });
    return t("{summary} · {tool} asked", { summary, tool: toolName(c.ai_tool_name || c.ai_tool) });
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

function trouble(id: string): string {
  switch (id) {
    case "system-signin": return t("Needs you: sign in again");
    case "system-unreachable": return t("Needs you: it can't be reached");
    case "system-certificate": return t("Needs you: this computer doesn't trust it");
    default: return t("Needs you: it didn't answer as expected");
  }
}

function systems(a: Answers): SystemRow[] {
  const said = new Map((a.health?.areas || []).find((r) => r.id === "systems")?.items?.map((i) => [i.subject, i]));
  const lists = new Map((a.index?.systems || []).map((s) => [s.system, s]));
  return (a.connections || []).map((c) => {
    const row = { name: c.name, logo: c.logo, connector: c.connector };
    const item = said.get(c.name);
    if (item?.problem) return { ...row, dot: "bad", words: trouble(item.id) };
    if (!a.health || item?.id === "system-unchecked") return { ...row, dot: "none", words: t("Not checked yet") };
    const { people = 0, things = 0 } = lists.get(c.name) || {};
    const words = people ? tn(people, "Working · {n} person", "Working · {n} people")
      : things ? tn(things, "Working · {n} item", "Working · {n} items")
        : t("Working");
    return { ...row, dot: "ok", words };
  });
}

function today(a: Answers): string {
  if (!a.activity) return "";
  const tools = (a.activity.today.tools || []).filter((x) => x.tool !== OWN);
  const requests = tools.reduce((n, x) => n + x.requests, 0);
  const changes = tools.reduce((n, x) => n + x.changes, 0);
  if (!requests) return t("Nothing has happened yet today.");
  const made = tn(requests, "Today your AI tools made {n} request.", "Today your AI tools made {n} requests.");
  return changes ? `${made} ${tn(changes, "{n} of them asked for a change.", "{n} of them asked for a change.")}` : made;
}

export function homeView(a: Answers, now: Date): HomeView {
  const { count, need } = waiting(a);
  const found = problems(a);
  const o = a.overview;
  const empty = a.connections?.length === 0;
  const needs: Need[] = found.map((i) => ({
    key: `${i.id}/${i.subject || ""}`, dot: i.id.startsWith("system-") ? "bad" : "warn", title: i.text, lines: [], item: i,
  }));
  if (need) needs.unshift(need);
  // Until the checks answer, "nothing needs you" would be a guess.
  const known = !!o && !!a.health && !empty;
  return {
    title: greeting(now, needs.length || known ? count + found.length : null),
    empty,
    needs,
    jobs: jobs(a),
    systems: systems(a),
    today: today(a),
    unfinished: !!o && !empty && !o.first_run_closed && !(o.masking_chosen && o.ai_used),
  };
}
