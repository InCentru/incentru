// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the screens showed last, kept in this browser so it draws at once next time. The browser writes
// this to the disk as it is, so it holds only the names and state of systems, what the checks
// said and counts: never a person, a change's summary or anything found in a system. It is built
// field by field, so a new field in an answer never ends up here by itself.

import { lang } from "./i18n";
import { elsewhere, phone } from "./session";
import { onServer } from "./target.svelte";
import type { ActionSummary, Activity, Approvals, Connection, Connector, Customer, Fix, Health, HealthItem, IndexView, JobOffer, Overview, RoutineRun, TaskSummary } from "./types";

/** Answers are what the screens draw from, each from its own request and each missing until it arrives. */
export interface Answers {
  overview?: Overview;
  connections?: Connection[];
  health?: Health;
  index?: IndexView;
  activity?: Activity;
  connectors?: Connector[];
  /** The tasks the systems offer: their names and the systems they run on. */
  tasks?: TaskSummary[];
  /** Everything the systems can do. Asked for each time the app opens: in memory only. */
  actions?: ActionSummary[];
  /** Holds people's names: in memory only. */
  approvals?: Approvals;
  /** What routines found and told of here, not yet marked as seen. Says what is in a system: in memory only. */
  findings?: RoutineRun[];
  offer?: JobOffer | null;
  /** Who the person looks after systems for: in memory only. */
  clients?: Customer[];
}

const KEY = "incentru.screen.v1";

const fix = (f?: Fix): Fix | undefined => f && { label: f.label, action: f.action, link: f.link };
const item = (i: HealthItem): HealthItem => ({
  id: i.id, subject: i.subject, problem: i.problem, text: i.text, fix: fix(i.fix), more: fix(i.more),
});

/** keepable is the part of the answers that may be written to the disk. */
export function keepable(a: Answers): Answers {
  const o = a.overview;
  const used = new Set((a.connections || []).map((c) => c.connector));
  const tools = a.activity?.today.tools || [];
  return {
    overview: o && {
      connections: o.connections, masking_chosen: o.masking_chosen, approve_changes: o.approve_changes,
      approvals_pending: o.approvals_pending, waiting: o.waiting, ai_sees: o.ai_sees && { none: o.ai_sees.none, fields: o.ai_sees.fields },
      ai_used: o.ai_used, ai_connected: o.ai_connected, first_run_closed: o.first_run_closed, paused: o.paused,
    },
    connections: a.connections?.map((c) => ({ name: c.name, connector: c.connector, logo: c.logo, client: c.client })),
    health: a.health && { areas: (a.health.areas || []).map((r) => ({ id: r.id, items: (r.items || []).map(item) })) },
    index: a.index && {
      systems: (a.index.systems || []).map((s) => ({
        system: s.system, state: s.state, people: s.people, things: s.things, last: s.last,
        kinds: s.kinds?.map((k) => ({ kind: k.kind, label: k.label, count: k.count })), notes: s.notes,
        lists: s.lists?.map((l) => ({ kind: l.kind, label: l.label, last: l.last, every_minutes: l.every_minutes })),
      })),
    },
    activity: a.activity && {
      today: { tools: tools.map((x) => ({ tool: isOwn(x.tool) ? OWN : "", requests: x.requests, changes: x.changes })) },
    },
    connectors: a.connectors?.filter((c) => used.has(c.key)).map((c) => ({
      key: c.key, name: c.name, logo: c.logo, description: c.description, sign_in: c.sign_in, sign_in_fields: c.sign_in_fields,
      tasks: (c.tasks || []).map((k) => ({ key: k.key, title: k.title, request: "" })),
    })),
    // The name of a task a person made may name somebody.
    tasks: a.tasks?.filter((k) => !k.own).map((k) => ({
      id: k.id, title: k.title, family: k.family, systems: k.systems, changes: k.changes, report: k.report, steps: k.steps,
      several: k.several, every: k.every, same: k.same, same_title: k.same_title, job: k.job, part_of: k.part_of,
    })),
  };
}

/** OWN is the name incentru's own requests, such as listing a system, have in the activity. */
export const OWN = "incentru";

/** isOwn says an activity entry was made by incentru itself: listing a system, a change made in
 * this app, or a routine, rather than by an AI tool. */
export function isOwn(tool: string): boolean {
  return tool === OWN || tool === "incentru Client" || tool === "incentru routine";
}

// What a server shows stays in memory: the disk keeps only what this computer showed.
export const allowed = () => !phone() && !elsewhere() && !onServer();
// today is the day in this computer's time zone: yesterday's counts are not today's.
const today = () => new Date().toDateString();

export function save(a: Answers): void {
  if (!allowed()) return;
  try {
    localStorage.setItem(KEY, JSON.stringify({ lang: lang(), day: today(), answers: keepable(a) }));
  } catch {
    /* storage unavailable or full */
  }
}

/** load is what was kept, in the language shown. */
export function load(): Answers {
  if (!allowed()) return {};
  try {
    const kept = JSON.parse(localStorage.getItem(KEY) || "null");
    if (!kept || kept.lang !== lang() || !kept.answers) return {};
    const answers = kept.answers as Answers;
    if (kept.day !== today()) delete answers.activity;
    return answers;
  } catch {
    return {};
  }
}

export function clear(): void {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}
