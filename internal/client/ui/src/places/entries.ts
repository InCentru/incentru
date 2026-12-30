// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The list of Waiting for you: what waits as entries, newest first, and what became of those that
// were answered while the page was open. Nothing here draws or asks for anything.

import { humanize, sentence, who, type Approval } from "../lib/approvals";
import { locale, t, tn } from "../lib/i18n";
import { names } from "../lib/when";
import type { Need } from "./waiting";

export type EntryState = "waiting" | "others" | "answered" | "ended";

/** Entry is one line of the list, and what opens next to it. */
export interface Entry {
  key: string;
  kind: "change" | "group" | "found" | "problem" | "server";
  /** When it came, in milliseconds; 0 for what has no time. */
  at: number;
  slab: "ask" | "wait" | "done" | "dim";
  title: string;
  line: string;
  state: EntryState;
  /** The change, or the changes that can be answered together. */
  changes?: Approval[];
  need?: Need;
  server?: ServerCount;
}

export interface ServerCount {
  id: string;
  name: string;
  n: number;
}

/** Page is what the page has shown since it opened: a change stays after it was answered. */
export interface Page {
  changes: Approval[];
  groups: { key: string; kind: string; ids: string[] }[];
}

export const NOTHING: Page = { changes: [], groups: [] };

export const changeKey = (id: string): string => `change:${id}`;

const moment = (iso?: string): number => Date.parse(iso || "") || 0;
/** hour is the time of day of iso, with the day when that isn't today: a request can wait until tomorrow. */
export function hour(iso?: string): string {
  if (!moment(iso)) return "";
  const at = new Date(iso!);
  const day = at.toDateString() === new Date().toDateString() ? {} : { day: "numeric", month: "short" } as const;
  return at.toLocaleString(locale(), { ...day, hour: "2-digit", minute: "2-digit" });
}

/** stateOf is a change's state for the list. */
export function stateOf(c: Approval): EntryState {
  if (c.state === "pending") return c.not_yours ? "others" : "waiting";
  return c.state === "expired" ? "ended" : "answered";
}

/**
 * turn is the page after a new list arrived. What waits is added, what was on the page takes its
 * new state, and what the list no longer has ended. open is the change the address names, which
 * shows also when it was answered before. Two or more that can be answered together become a group,
 * which later ones join while something in it waits.
 */
export function turn(page: Page, list: Approval[], open = ""): Page {
  const now = new Map(list.map((c) => [c.id, c]));
  const had = new Set(page.changes.map((c) => c.id));
  const changes = page.changes.map((c) => now.get(c.id) || (c.state === "pending" ? { ...c, state: "expired" } : c));
  for (const c of list) if (!had.has(c.id) && (c.state === "pending" || c.id === open)) changes.push(c);

  const waits = new Map(changes.filter((c) => stateOf(c) === "waiting").map((c) => [c.id, c]));
  const groups = page.groups.map((g) => ({ ...g, ids: [...g.ids] }));
  const grouped = new Set(groups.flatMap((g) => g.ids));
  const alone = new Map<string, string[]>();
  for (const c of waits.values()) {
    if (!c.kind || c.stopped || grouped.has(c.id)) continue;
    const group = groups.find((g) => g.kind === c.kind && g.ids.some((id) => waits.has(id)));
    if (group) group.ids.push(c.id);
    else alone.set(c.kind, [...(alone.get(c.kind) || []), c.id]);
  }
  for (const [kind, ids] of alone) if (ids.length > 1) groups.push({ key: `group:${ids[0]}`, kind, ids });
  return { changes, groups };
}

/** answer says what became of a change, and when: "you said yes at 14:06". */
export function answer(c: Approval): string {
  if (c.state === "pending") return c.needs_ok?.length ? t("waits for {names}", { names: names(c.needs_ok) }) : t("somebody else decides");
  if (c.state === "expired") return t("it ended before an answer");
  const time = hour(c.decided);
  if (c.decided_by) return time ? t("answered from {app} at {time}", { app: c.decided_by, time }) : t("answered from {app}", { app: c.decided_by });
  if (c.state === "rejected") return time ? t("you said no at {time}", { time }) : t("you said no");
  return time ? t("you said yes at {time}", { time }) : t("you said yes");
}

const SLAB = { waiting: "ask", others: "done", answered: "done", ended: "dim" } as const;
const asked = (c: Approval): string => [who(c), hour(c.requested)].filter(Boolean).join(", ");

function changeEntry(c: Approval): Entry {
  const state = stateOf(c);
  return {
    key: changeKey(c.id), kind: "change", at: moment(c.requested), state, changes: [c],
    slab: state === "waiting" && c.stopped ? "wait" : SLAB[state],
    title: c.stopped || sentence(c), line: state === "waiting" ? asked(c) : answer(c),
  };
}

function groupEntry(key: string, all: Approval[]): Entry {
  const states = all.map(stateOf);
  const state = states.includes("waiting") ? "waiting" : states.includes("others") ? "others" : states.includes("answered") ? "answered" : "ended";
  const last = all.reduce((a, b) => (moment(b.requested) > moment(a.requested) ? b : a));
  const left = states.filter((s) => s === "waiting").length;
  const what = last.title || humanize(last.action) || t("A change");
  const newest = all.reduce((a, b) => (moment(b.decided) > moment(a.decided) ? b : a));
  return {
    key, kind: "group", at: moment(last.requested), state, slab: SLAB[state], changes: all,
    title: tn(state === "waiting" ? left : all.length, "{what}: {n} request", "{what}: {n} requests", { what }),
    line: state === "waiting" ? asked(last) : answer(newest),
  };
}

/** entries is the list: newest first over all kinds, then what has no time. */
export function entries(page: Page, needs: Need[] = [], servers: ServerCount[] = []): Entry[] {
  const by = new Map(page.changes.map((c) => [c.id, c]));
  const grouped = new Set(page.groups.flatMap((g) => g.ids));
  const out: Entry[] = page.changes.filter((c) => !grouped.has(c.id)).map(changeEntry);
  for (const g of page.groups) {
    const all = g.ids.map((id) => by.get(id)).filter((c): c is Approval => !!c);
    if (all.length > 1) out.push(groupEntry(g.key, all));
    else out.push(...all.map(changeEntry));
  }
  for (const s of servers) {
    out.push({
      key: `server:${s.id}`, kind: "server", at: 0, slab: "ask", state: "waiting", server: s,
      title: s.name, line: tn(s.n, "{n} change waits for your OK", "{n} changes wait for your OK"),
    });
  }
  for (const n of needs) {
    out.push({
      key: n.key, kind: n.seen ? "found" : "problem", at: moment(n.at), slab: "wait", state: "waiting", need: n,
      title: n.title, line: n.lines[0] || (n.item?.subject && !n.title.includes(n.item.subject) ? n.item.subject : ""),
    });
  }
  // Sorting keeps the order of what came at the same time.
  return out.sort((a, b) => b.at - a.at);
}

/** has says an entry holds what a key names: itself, or a change in its group. */
export const has = (e: Entry, key: string): boolean => e.key === key || (e.changes || []).some((c) => changeKey(c.id) === key);

/** next is what to answer after the entry with this key: the newest that waits. */
export const next = (list: Entry[], key: string): Entry | undefined => list.find((e) => e.state === "waiting" && !has(e, key));
