// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The first start's choices: what a word stands for, the first tasks that fit what was connected
// and the AI tools to offer. Kept apart from the screens so they can be tested.

import { countText } from "../lib/counts";
import { N_, t } from "../lib/i18n";
import type { Count } from "../lib/systemtypes";
import type { ReadyRoutine, TaskSummary } from "../lib/types";
import type { Pick } from "./systems";
import { overPeriod } from "./tasks";

/** Word is one of the kinds under the field, for whoever has no address at hand. */
export interface Word {
  key: string;
  name: string;
  /** The categories of systems it lists; none lists them all. */
  categories: string[];
}

export const WORDS: Word[] = [
  { key: "site", name: N_("a website"), categories: ["website"] },
  { key: "people", name: N_("a directory of people"), categories: ["directory", "identity"] },
  { key: "help", name: N_("a helpdesk"), categories: ["helpdesk"] },
  { key: "shop", name: N_("a shop"), categories: ["shop"] },
  { key: "data", name: N_("a database"), categories: ["database"] },
  { key: "files", name: N_("a folder of files"), categories: ["documents"] },
  { key: "other", name: N_("something else"), categories: [] },
];

/** fitting are the systems a word stands for. */
export function fitting(all: Pick[], word: string): Pick[] {
  const w = WORDS.find((x) => x.key === word);
  return w?.categories.length ? all.filter((p) => w.categories.includes(p.category)) : all;
}

/** The parts of a guide from GET /api/guides the first start needs. */
export interface Guide {
  title: string;
  url: string;
  /** What it goes with, such as "google" or "help". */
  kinds?: string[];
}

const GUIDE_FOR_KEY: Record<string, string> = { google_workspace: "google", microsoft_365: "microsoft" };
const GUIDE_FOR_CATEGORY: Record<string, string> = { website: "site", shop: "shop", documents: "files", helpdesk: "help", assets: "devices" };

/** guideFor is the step-by-step guide that goes with a system, if there is one. */
export function guideFor(guides: Guide[], key: string, category = ""): Guide | undefined {
  const kind = GUIDE_FOR_KEY[key] || GUIDE_FOR_CATEGORY[category];
  return kind ? guides.find((g) => g.kinds?.includes(kind)) : undefined;
}

/** names joins a few names into one phrase: "A", "A and B", "A, B and C". */
export function names(list: string[]): string {
  if (list.length <= 1) return list[0] || "";
  return t("{list} and {last}", { list: list.slice(0, -1).join(", "), last: list[list.length - 1] });
}

/** holds says what a system's first check counted, such as "12 people, 86 pages", or "" when no count says more than its name. */
export const holds = (counts: Count[] | null | undefined): string =>
  (counts || []).filter((c) => c.n > 1).slice(0, 2).map((c) => `${countText(c)} ${c.label.toLocaleLowerCase()}`).join(", ");

/** Job is an answer to "What should it do first?". It is kept for a reload, so it holds nothing of a script. */
export interface Job {
  kind: "routine" | "task" | "script" | "none";
  /** The ready routine's key or the task's id. */
  id: string;
  title: string;
  line: string;
  /** When it runs by itself. */
  when?: string;
  /** The routine's id, for one that adding a system turned on. */
  has?: string;
}

const MAX_JOBS = 5;

/** SITE_DOWN is the ready routine that adding a website turns on. It only tells. */
const SITE_DOWN = "site_down";

/**
 * jobs are the first tasks that fit what is connected: ready-made routines that need no answers,
 * then tasks that answer at once. Of the routines the person has already, only the one that adding
 * a website turned on is offered: another one may be set not to ask before a change, and the first
 * look changes nothing. Keep room for direct answers even when many routines fit.
 */
export function jobs(ready: ReadyRoutine[], tasks: TaskSummary[], added: string[]): Job[] {
  const routines = ready.filter((r) => r.available && (!r.id || (r.on && r.key === SITE_DOWN)) && r.checks?.length && !(r.inputs || []).some((i) => i.required));
  routines.sort((a, b) => Number(b.on) - Number(a.on) || b.checks!.length - a.checks!.length);
  const direct = nextTasks(tasks, added);
  return [
    ...routines.slice(0, MAX_JOBS - direct.length).map((r): Job => ({ kind: "routine", id: r.key, title: r.name, line: r.checks!.join(", "), when: r.when, has: r.on ? r.id : undefined })),
    ...direct.map((k): Job => ({ kind: "task", id: k.id, title: k.title, line: k.description || (k.systems || []).join(", ") })),
  ];
}

const NEXT_TASKS = 2;

/** nextTasks are a task or two that give an answer at once, on the systems just added. */
export function nextTasks(tasks: TaskSummary[], added: string[]): TaskSummary[] {
  const out: TaskSummary[] = [];
  for (const k of tasks) {
    if (k.changes || overPeriod(k) || k.picks?.length || !(k.systems || []).some((s) => added.includes(s))) continue;
    if (!out.some((x) => x.title === k.title)) out.push(k);
  }
  return out.slice(0, NEXT_TASKS);
}

/** The parts of an AI tool from GET /api/mcp the first start needs. */
export interface Tool {
  id: string;
  name: string;
  installed?: boolean;
  can_write?: boolean;
  configured?: boolean;
}

/** records are invented values, each with the stand-in an AI tool gets for it. */
export const records = (script: boolean): string[][] => script
  ? [["dc01.example.org", "[server 1]"], ["svc-sync", "[login 1]"], ["Winter2019!", "[password 1]"]]
  : [[t("Priya Nair"), "[name 1]"], ["priya.nair@example.org", "[email 1]"], ["active", "[value 1]"]];

export const NO_AI = "none";
export const OTHER_AI = "other";

export interface AIOption {
  id: string;
  name: string;
  hint: string;
}

/** aiOptions are the answers to "Do you use an AI tool?": the tools found here, any other one, and none. */
export function aiOptions(tools: Tool[]): AIOption[] {
  const found = tools.filter((x) => x.installed && x.can_write);
  return [
    ...found.map((x) => ({
      id: x.id, name: x.name, hint: x.configured ? t("already set up") : t("found on this computer"),
    })),
    { id: OTHER_AI, name: found.length ? t("Another one") : t("An AI tool"), hint: t("incentru shows you what to paste") },
    { id: NO_AI, name: t("Not now"), hint: t("you can add one later") },
  ];
}

/** setupTool is the tool to add incentru to when the first start ends, if any. */
export function setupTool(choice: string, tools: Tool[]): Tool | undefined {
  if (choice === NO_AI || choice === OTHER_AI) return undefined;
  return tools.find((x) => x.id === choice && x.installed && x.can_write && !x.configured);
}
