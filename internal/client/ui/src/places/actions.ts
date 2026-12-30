// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Everything the systems can do, put in groups for a system's page and searched for Find.

import { t } from "../lib/i18n";
import type { ActionSummary, KindCount, TaskSummary } from "../lib/types";

export interface ActionGroup {
  key: string;
  title: string;
  look: ActionSummary[];
  change: ActionSummary[];
}

/** plain is text without capitals and accents, so "sterge" finds "Șterge". */
export const plain = (s: string): string => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

const words = (s: string): string[] => plain(s).split(/[^\p{L}\p{N}]+/u).filter(Boolean);

/** says tells whether every word of q starts a word of text. */
export function says(text: string, q: string): boolean {
  const there = words(text);
  return words(q).every((w) => there.some((x) => x.startsWith(w)));
}

// Words that say nothing about what is looked for, in English and Romanian.
const SMALL = new Set(["a", "an", "the", "of", "to", "un", "o", "de", "la", "al", "ale", "cu", "in", "din", "pe", "si"]);

/**
 * withoutTasks leaves out the actions a task with the same title offers on the same system: the
 * task is the same thing with a better form.
 */
export function withoutTasks(actions: ActionSummary[], tasks: TaskSummary[]): ActionSummary[] {
  const taken = new Set(tasks.flatMap((k) => (k.systems || []).map((s) => s + "\n" + plain(k.title))));
  return actions.filter((a) => !taken.has(a.system + "\n" + plain(a.title)));
}

/**
 * grouped puts actions under what they are about: first the kinds the system lists, in the order
 * its page shows them, then the others, and last those that say nothing about it.
 */
export function grouped(actions: ActionSummary[], kinds: KindCount[] = []): ActionGroup[] {
  const groups = new Map<string, ActionGroup & { at: number }>();
  for (const a of actions) {
    const { key, kind, label } = a.about;
    let g = groups.get(key);
    if (!g) {
      const at = kinds.findIndex((k) => k.kind === kind && k.label === label);
      g = { key: key || "other-things", title: label || t("Other"), look: [], change: [], at: !label ? Infinity : at < 0 ? kinds.length : at };
      groups.set(key, g);
    }
    (a.changes ? g.change : g.look).push(a);
  }
  // Two places without a number between them compare as equal, and keep the order they came in.
  return [...groups.values()].sort((a, b) => a.at - b.at || 0).map(({ at: _, ...g }) => g);
}

/** Match is a task or an action that a search found. */
export interface Match {
  id: string;
  title: string;
  systems: string[];
  changes: boolean;
  expert: boolean;
  blocked: boolean;
  /** The user added it. */
  own?: boolean;
}

const task = (k: TaskSummary): Match => ({ id: k.id, title: k.title, systems: k.systems || [], changes: k.changes, expert: false, blocked: false });
export const action = (a: ActionSummary): Match => ({ id: a.id, title: a.title, systems: [a.system], changes: a.changes, expert: !!a.expert, blocked: !!a.blocked, own: a.own });

/**
 * matching are the tasks and actions a search finds. Every word of it must start a word of the
 * title, the key, the description, what it is about or the system's name. Those with every word
 * in the title come first, then in the key, and those for specialists last. titled says how many
 * have every word in the title.
 */
export function matching(tasks: TaskSummary[], actions: ActionSummary[], q: string): { found: Match[]; titled: number } {
  const all = words(q);
  const big = all.filter((w) => !SMALL.has(w));
  const asked = big.length ? big : all;
  if (asked.join("").length < 2) return { found: [], titled: 0 };
  const has = (text: string) => {
    const there = words(text);
    return asked.every((w) => there.some((x) => x.startsWith(w)));
  };
  const rank = (title: string, key: string, rest: string) => (has(title) ? 0 : has(key) ? 1 : has([title, key, rest].join(" ")) ? 2 : -1);
  const found: { rank: number; match: Match }[] = [];
  for (const k of tasks) {
    const r = rank(k.title, k.id.split(":").pop() || "", [k.description, ...(k.systems || [])].join(" "));
    if (r >= 0) found.push({ rank: r, match: task(k) });
  }
  for (const a of withoutTasks(actions, tasks)) {
    const r = rank(a.title, a.key, [a.description, a.about.label, a.system].join(" "));
    if (r >= 0) found.push({ rank: a.expert ? 3 + r : r, match: action(a) });
  }
  found.sort((a, b) => a.rank - b.rank);
  return { found: found.map((f) => f.match), titled: found.filter((f) => f.rank === 0).length };
}
