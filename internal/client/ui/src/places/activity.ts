// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Activity is one list of everything incentru did and noticed: tasks you ran, what routines did,
// what AI tools asked for, the changes people decided, and changes seen in the systems. Each thing
// shows once: a task a routine started is in the routine's row, and an AI tool's requests are one
// row per AI session (or per burst of requests, when no session is kept).

import type { Approval } from "../lib/approvals";
import { sentence, who as askedBy } from "../lib/approvals";
import { t, tn, locale } from "../lib/i18n";
import type { Noticed, RoutineRun, TaskRun } from "../lib/types";
import { cameOf, type SessionDay, type SessionPurpose } from "./sessionSteps";
import { listLine, runHref, runWords } from "./tasks";

export type Kind = "waiting" | "you" | "routine" | "ai" | "noticed";
/** Chip is a filter above the list; "all" shows every row. */
export type Chip = "all" | Kind;

export const CHIPS: Chip[] = ["all", "you", "routine", "ai", "noticed"];

/** Entry is one request in the activity log. It holds no values: only names, counts and states. */
export interface Entry {
  restart?: Restart;
  time: string;
  tool: string;
  connection?: string;
  action?: string;
  change?: boolean;
  dry_run?: boolean;
  ok: boolean;
  refused?: boolean;
  hidden?: number;
  texts?: number;
  summaries?: number;
  reveal?: string;
  revealed?: number;
  approval?: string;
  approval_id?: string;
  approval_by?: string;
  /** The app paired with the server that asked for the call or made the decision. */
  app?: string;
  task?: string;
  run?: string;
  routine?: string;
  routine_run?: string;
  /** The AI session the request was made in. */
  session?: string;
}

export interface Refusal {
  restart?: Restart;
  time: string;
  lock: string;
  what: string;
}

interface Restart {
  user: string;
  file: string;
  kind: string;
  entries: number;
}

export interface RecordBreak {
  file: string;
  line: number;
  kind: string;
  before?: string;
  entry?: string;
  until?: string;
  time?: string;
  tool?: string;
  following: number;
  archive: string;
}

export function reason(kind: string): string {
  switch (kind) {
    case "unreadable": return t("An entry can't be read and something is missing.");
    case "unnumbered": return t("An entry has no number.");
    case "restarted": return t("The numbering starts again.");
    case "gap": return t("The entries between are missing.");
    case "changed": return t("One of the two entries was changed.");
    case "start": return t("The entries before it are missing.");
    default: return t("The log doesn't fit together");
  }
}

function restartRow(time: string, note: Restart): Row {
  return {
    key: "restart:" + note.file + time,
    kind: "you",
    time,
    who: note.user,
    what: t("{user} set the old log aside as {file}.", { user: note.user, file: note.file }),
    detail: reason(note.kind) + " " + tn(note.entries, "It holds {n} entry.", "It holds {n} entries."),
  };
}

export interface RecordCheck {
  name: string;
  intact: boolean;
  entries: number;
  break?: RecordBreak;
  cut?: { file: string; line: number; around?: string }[];
}

export interface ActivityLog {
  days: number;
  entries: Entry[] | null;
  more: boolean;
  refusals: Refusal[] | null;
  records: RecordCheck[] | null;
}

export interface SessionSummary {
  id: string;
  ai_tool: string;
  started: string;
  last: string;
  calls: number;
  connections: string[] | null;
  purposes?: SessionPurpose[];
  recorded?: boolean;
  /** Its calls are still kept with the real values. */
  values?: boolean;
  /** What it did on each day, when there is a record of its steps. */
  days?: SessionDay[];
}

export interface Row {
  key: string;
  kind: Kind;
  time: string;
  who: string;
  what: string;
  detail: string;
  action?: { label: string; href: string };
  /** The task run this row can undo. */
  undoRun?: string;
  /** The requests of an AI tool the row stands for, when no session of theirs is kept. */
  requests?: Entry[];
  /** The systems it is about, when it is about any. */
  systems?: string[];
  /** The AI session whose row tells of it too. */
  session?: string;
}

export interface Input {
  approvals?: Approval[];
  runs?: TaskRun[];
  routineRuns?: RoutineRun[];
  log?: ActivityLog;
  sessions?: SessionSummary[];
  noticed?: Noticed[];
  /** AI tools' names as people know them, by the key the log holds. */
  names?: Record<string, string>;
  /** Days of a session before this are left out. */
  since?: string;
}

/** The tools whose entries are incentru's own: the app, routines and reading values for a preview. */
const OWN = new Set(["incentru Client", "incentru routine", "incentru"]);
/** A pause longer than this between an AI tool's requests starts a new row. */
const GAP = 30 * 60 * 1000;

/** toolName is an AI tool's name as people know it. */
export function toolName(key: string, names: Record<string, string> = {}): string {
  if (!key) return t("AI tool");
  if (names[key]) return names[key];
  return key
    .split(/[-_]/)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(" ");
}

const ms = (iso: string) => new Date(iso).getTime();

function decided(a: Approval): Row {
  const what = sentence(a);
  const words: Record<string, string> = {
    approved: t("Approved: {what}", { what }),
    used: t("Approved and done: {what}", { what }),
    rejected: t("Declined: {what}", { what }),
    expired: t("Nobody decided in time: {what}", { what }),
  };
  return {
    key: "approval:" + a.id,
    kind: a.routine ? "routine" : "ai",
    time: a.decided || a.expires || a.requested,
    who: a.routine ? t("Routine") : t("AI tool"),
    what: words[a.state] || what,
    detail: [askedBy(a), a.connection].filter(Boolean).join(" · "),
    action: { label: t("See it"), href: "#approvals/" + encodeURIComponent(a.id) },
    systems: a.connection ? [a.connection] : [],
  };
}

function systems(run: TaskRun): string {
  return (run.systems || []).map((s) => s.system).filter(Boolean).join(", ");
}

function taskRow(r: TaskRun, names: Record<string, string>): Row {
  const ai = r.by_kind === "ai";
  return {
    key: "run:" + r.id,
    kind: ai ? "ai" : "you",
    time: r.finished || r.started || r.at || "",
    who: ai ? t("AI tool") : t("You"),
    what: ai ? t("{tool}: {task}", { tool: names[r.by] || r.by, task: r.title }) : r.title,
    detail: [systems(r), runWords(r), listLine(r)].filter(Boolean).join(" · "),
    action: { label: t("See it"), href: runHref(r) },
    undoRun: r.can_undo && !r.list ? r.id : undefined,
    systems: (r.systems || []).map((s) => s.system),
  };
}

function routineRow(r: RoutineRun, runs: Map<string, TaskRun>): Row {
  let action: Row["action"];
  if (r.approval_id) action = { label: t("Review"), href: "#approvals/" + encodeURIComponent(r.approval_id) };
  else if (r.task_run) action = { label: t("See it"), href: "#run/" + encodeURIComponent(r.task_run) };
  else action = { label: t("See it"), href: "#routine/" + encodeURIComponent(r.routine) };
  const run = r.task_run ? runs.get(r.task_run) : undefined;
  return {
    key: "routine:" + r.id,
    kind: "routine",
    time: r.finished || r.started,
    who: t("Routine"),
    what: r.headline || r.name,
    detail: [r.name, r.state_words].filter(Boolean).join(" · "),
    action,
    undoRun: run?.can_undo ? run.id : undefined,
    systems: [...(r.found || []).map((f) => f.system), ...(run?.systems || []).map((s) => s.system)].filter((s): s is string => !!s),
  };
}

/** aiDetail counts what an AI tool's requests did, for the line under its row. */
function aiDetail(list: Entry[]): string {
  const changes = list.filter((e) => e.change && e.ok && !e.dry_run).length;
  const hidden = list.reduce((n, e) => n + (e.hidden || 0) + (e.texts || 0), 0);
  const stopped = list.filter((e) => e.refused).length;
  const out: string[] = [];
  if (changes) out.push(tn(changes, "{n} change", "{n} changes"));
  if (hidden) out.push(tn(hidden, "{n} detail hidden from the AI", "{n} details hidden from the AI"));
  if (stopped) out.push(tn(stopped, "{n} stopped", "{n} stopped"));
  return out.join(" · ");
}

function aiWhat(tool: string, list: Entry[]): string {
  const systems = [...new Set(list.map((e) => e.connection).filter(Boolean))].join(", ");
  return systems
    ? tn(list.length, "{tool}: {n} request to {systems}", "{tool}: {n} requests to {systems}", { tool, systems })
    : tn(list.length, "{tool}: {n} request", "{tool}: {n} requests", { tool });
}

const connectionsOf = (list: Entry[]): string[] => [...new Set(list.map((e) => e.connection || "").filter(Boolean))];

/** sessionRows makes one row for each day of a session there is a record of. */
function sessionRows(s: SessionSummary, names: Record<string, string>, since: number): Row[] {
  const tool = toolName(s.ai_tool, names);
  return (s.days || []).filter((d) => ms(d.last) >= since).map((d) => {
    const said = (s.purposes || []).filter((p) => ms(p.at) <= ms(d.last)).pop() || s.purposes?.[0];
    const systems = d.systems || [];
    return {
      key: "session:" + s.id + ":" + d.day,
      kind: "ai",
      time: d.last,
      who: t("AI tool"),
      what: said ? t("{tool}: {task}", { tool, task: said.text }) : systems.length ? t("{tool} in {systems}", { tool, systems: systems.join(", ") }) : tool,
      detail: cameOf(d),
      action: { label: t("Read it"), href: "#sessions/" + encodeURIComponent(s.id) },
      systems,
    };
  });
}

/** aiRows makes the rows of the sessions the requests fall in, and one per burst of the rest. */
function aiRows(entries: Entry[], sessions: SessionSummary[], names: Record<string, string>, since: number): Row[] {
  const bySession = new Map<string, Entry[]>();
  const loose = new Map<string, Entry[]>();
  for (const e of entries) {
    const at = ms(e.time);
    // An entry names its session. An older one doesn't: it falls in the one its time says.
    const s = sessions.find((s) => (e.session ? s.id === e.session : s.ai_tool === e.tool && at >= ms(s.started) - 1000 && at <= ms(s.last) + 1000));
    const into = s ? bySession : loose;
    const key = s ? s.id : e.tool;
    if (!into.has(key)) into.set(key, []);
    into.get(key)!.push(e);
  }
  const out: Row[] = [];
  for (const s of sessions) {
    if (s.recorded) {
      out.push(...sessionRows(s, names, since));
      continue;
    }
    const list = bySession.get(s.id);
    if (!list) continue;
    const tool = toolName(s.ai_tool, names);
    out.push({
      key: "session:" + s.id,
      kind: "ai",
      time: s.last,
      who: t("AI tool"),
      what: aiWhat(tool, list),
      detail: aiDetail(list),
      action: { label: t("Read it"), href: "#sessions/" + encodeURIComponent(s.id) },
      systems: connectionsOf(list),
    });
  }
  for (const [key, all] of loose) {
    const list = [...all].sort((a, b) => ms(a.time) - ms(b.time));
    let burst: Entry[] = [];
    const flush = () => {
      if (!burst.length) return;
      const last = burst[burst.length - 1];
      out.push({
        key: "burst:" + key + ":" + burst[0].time,
        kind: "ai",
        time: last.time,
        who: t("AI tool"),
        what: aiWhat(toolName(key, names), burst),
        detail: aiDetail(burst),
        action: { label: t("See the requests"), href: "" },
        requests: [...burst].reverse(),
        systems: connectionsOf(burst),
      });
      burst = [];
    };
    for (const e of list) {
      if (burst.length && ms(e.time) - ms(burst[burst.length - 1].time) > GAP) flush();
      burst.push(e);
    }
    flush();
  }
  return out;
}

function noticedRow(n: Noticed): Row {
  let action: Row["action"];
  if (n.person) action = { label: t("See them"), href: "#person/" + encodeURIComponent(n.person) };
  else if (n.ref) action = { label: t("See it"), href: "#thing/" + encodeURIComponent(n.ref) };
  const notes: string[] = [n.system];
  if (n.added?.length) notes.push(t("added: {list}", { list: n.added.join(", ") }));
  if (n.removed?.length) notes.push(t("removed: {list}", { list: n.removed.join(", ") }));
  return {
    key: "noticed:" + n.id,
    kind: "noticed",
    time: n.time,
    who: t("Noticed"),
    what: n.words,
    detail: notes.join(" · "),
    action,
    systems: [n.system],
  };
}

/** rows is everything that happened, newest first. Changes that wait are not rows: they are cards. */
export function rows(input: Input): Row[] {
  const names = input.names || {};
  const out: Row[] = [];
  // What a session's record tells too is left out where the sessions are listed by themselves.
  const recorded = new Set((input.sessions || []).filter((s) => s.recorded).map((s) => s.id));
  const askedIn = new Map((input.log?.entries || []).filter((e) => e.approval_id && e.session).map((e) => [e.approval_id, e.session]));
  const partOf = (session?: string) => (session && recorded.has(session) ? session : undefined);
  for (const a of input.approvals || []) if (a.state !== "pending") out.push({ ...decided(a), session: partOf(askedIn.get(a.id)) });

  const runs = new Map((input.runs || []).map((r) => [r.id, r]));
  const byRoutine = new Set((input.routineRuns || []).map((r) => r.task_run).filter(Boolean));
  for (const r of input.runs || []) {
    if (byRoutine.has(r.id) || r.by_kind === "routine" || r.state === "scheduled" || r.state === "asked") continue;
    out.push({ ...taskRow(r, names), session: partOf(r.session) });
  }
  for (const r of input.routineRuns || []) out.push(routineRow(r, runs));

  for (const e of input.log?.entries || []) if (e.restart) out.push(restartRow(e.time, e.restart));

  // The AI tools' own requests: not the app's, not a routine's, not a task's steps (their run has
  // a row) and not the requests a held change records (its decision has a row).
  const entries = (input.log?.entries || []).filter(
    (e) => !e.restart && e.reveal !== "organisation" && !OWN.has(e.tool) && !e.run && !e.routine && !e.refused && !(e.approval && e.approval !== "approved"),
  );
  out.push(...aiRows(entries, input.sessions || [], names, input.since ? ms(input.since) : 0));

  for (const e of input.log?.entries || []) {
    if (e.reveal !== "organisation") continue;
    out.push({
      key: "look:" + e.time + (e.session || ""),
      kind: "ai",
      time: e.time,
      who: e.tool,
      what: t("Opened the names of an AI session"),
      detail: e.revealed ? tn(e.revealed, "{n} detail opened", "{n} details opened") : t("the details were no longer kept"),
      action: e.session ? { label: t("See why"), href: "#sessions/" + encodeURIComponent(e.session) } : undefined,
    });
  }

  for (const r of input.log?.refusals || []) {
    if (r.restart) {
      out.push(restartRow(r.time, r.restart));
      continue;
    }
    out.push({
      key: "refusal:" + r.time + r.what,
      kind: "ai",
      time: r.time,
      who: t("Safety rule"),
      what: t("Stopped: {what}", { what: r.what }),
      detail: t("A safety rule on this computer stopped it."),
      action: { label: t("See the safety rules"), href: "#settings" },
    });
  }
  for (const n of input.noticed || []) out.push(noticedRow(n));
  return out.filter((r) => r.time).sort((a, b) => ms(b.time) - ms(a.time));
}

/** pick keeps the rows a chip shows: by AI tools, a session is one row a day. "waiting" shows no rows: only the cards. */
export const pick = (list: Row[], chip: Chip): Row[] => (chip === "all" ? list : list.filter((r) => r.kind === chip && !(chip === "ai" && r.session)));

export interface Day {
  label: string;
  rows: Row[];
}

const dayKey = (d: Date) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;

/** days groups rows by the day they happened: Today, Yesterday, then the date. */
export function days(list: Row[], now = new Date()): Day[] {
  const today = dayKey(now);
  const yesterday = dayKey(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1));
  const out: Day[] = [];
  for (const r of list) {
    const d = new Date(r.time);
    const k = dayKey(d);
    const label =
      k === today ? t("Today") : k === yesterday ? t("Yesterday") : d.toLocaleDateString(locale(), { weekday: "long", day: "numeric", month: "long" });
    const last = out[out.length - 1];
    if (last && last.label === label) last.rows.push(r);
    else out.push({ label, rows: [r] });
  }
  return out;
}

/** requestWords says what one request of an AI tool was, without any value. */
export function requestWords(e: Entry): { what: string; tags: string[]; counts: string[] } {
  const what = [e.connection, e.action].filter(Boolean).join(" · ");
  const tags: string[] = [];
  if (e.reveal) tags.push(t("shown to you"));
  if (e.change) tags.push(t("change"));
  if (e.dry_run) tags.push(t("test run"));
  const approval = (
    e.approval_by
      ? { requested: t("held for the organisation's approval"), approved: t("approved in InCentru Cloud"), rejected: t("rejected in InCentru Cloud"), expired: t("approval expired") }
      : e.app
        ? {
            requested: t("held for your approval"),
            approved: t("approved from {app}", { app: e.app }),
            rejected: t("rejected from {app}", { app: e.app }),
            expired: t("approval expired"),
          }
        : { requested: t("held for your approval"), approved: t("approved"), rejected: t("rejected"), expired: t("approval expired") }
  )[e.approval || ""];
  if (approval) tags.push(approval);
  if (!e.ok && !["requested", "rejected", "expired"].includes(e.approval || "")) tags.push(t("failed"));
  const counts: string[] = [];
  if (e.hidden) counts.push(tn(e.hidden, "{n} value hidden", "{n} values hidden"));
  if (e.texts) counts.push(tn(e.texts, "{n} text held back", "{n} texts held back"));
  if (e.summaries) counts.push(t("{n} summarised", { n: e.summaries }));
  if (e.revealed) counts.push(tn(e.revealed, "{n} value shown", "{n} values shown"));
  return { what, tags, counts };
}
