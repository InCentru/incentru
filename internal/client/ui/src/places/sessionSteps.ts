// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The record of an AI session in words: what each step was and what came of it. A record holds
// names, counts and placeholders, so nothing here needs the real values.

import { t, tn } from "../lib/i18n";
import { stateWords } from "./tasks";

export interface SessionPurpose {
  text: string;
  at: string;
}

/** Counts is what came of a session, or of one day of it. */
export interface Counts {
  reads: number;
  found: number;
  changes: number;
  undone: number;
  refused: number;
  failed: number;
  waiting: number;
}

export interface SessionDay extends Counts {
  /** Such as 2026-07-01, by this computer's clock. */
  day: string;
  first: string;
  last: string;
  systems?: string[];
}

export interface By {
  kind: "you" | "app" | "person" | "organisation";
  name?: string;
}

export interface SessionStep {
  n: number;
  at: string;
  last?: string;
  times?: number;
  what: string;
  system?: string;
  title?: string;
  does?: string;
  /** How many it found, or how many of `of` worked. */
  found?: number;
  of?: number;
  hidden?: number;
  why?: string;
  fields?: string[];
  about: { token: string; value?: string }[];
  approval?: string;
  until?: string;
  expired?: boolean;
  /** The organisation wasn't told about the system. */
  untold?: boolean;
  run?: string;
  /** The call in the session's details. */
  line?: number;
  decision?: { state: string; at: string; by: By };
  ended?: { state: string; at: string; changes?: number; undone?: number; by?: By };
}

export interface StepRow {
  key: string;
  at: string;
  slab: "dim" | "done" | "wait" | "ask";
  /** One dim line: the AI tool finding its way, or a new purpose. */
  small?: boolean;
  name: string;
  line: string;
  about: SessionStep["about"];
  action?: { label: string; href: string };
  call?: number;
}

const WHY: Record<string, () => string> = {
  rules: () => t("refused: the rules about who may do what don't allow it"),
  lock: () => t("refused by a safety rule on this computer"),
  flow: () => t("refused: a hidden detail would have gone to a system it may not go to"),
  placeholder: () => t("refused: it used a stand-in that can't be used there"),
  organisation: () => t("refused by your organisation's rule for changes"),
  approval: () => t("refused: there was no valid OK for it"),
  input: () => t("refused: it can't run the way it was asked"),
};

function decided(state: string, by: By): string {
  const yes = state === "approved";
  if (state === "expired") return t("nobody decided in time");
  switch (by.kind) {
    case "app":
      return yes ? t("approved from {app}", { app: by.name || t("a paired app") }) : t("rejected from {app}", { app: by.name || t("a paired app") });
    case "person":
      return yes ? t("{name} said yes", { name: by.name || t("Somebody else") }) : t("{name} said no", { name: by.name || t("Somebody else") });
    case "organisation":
      return yes ? t("approved in InCentru Cloud") : t("rejected in InCentru Cloud");
    default:
      return yes ? t("you said yes") : t("you said no");
  }
}

function takenBack(end: NonNullable<SessionStep["ended"]>): string {
  if (!end.undone) return "";
  const n = tn(end.undone, "{n} change taken back", "{n} changes taken back");
  if (end.by?.kind === "app" && end.by.name) return t("{what} from {app}", { what: n, app: end.by.name });
  return n;
}

const waits = (s: SessionStep): boolean => s.what === "asked" && !s.decision && !s.expired;

function outcome(s: SessionStep): string[] {
  switch (s.what) {
    case "searched":
    case "read":
      return [
        s.found === undefined ? "" : s.found ? tn(s.found, "{n} found", "{n} found") : t("nothing found"),
        s.hidden ? tn(s.hidden, "{n} detail hidden from the AI", "{n} details hidden from the AI") : "",
      ];
    case "tried":
      return [t("only checked, nothing changed")];
    case "asked":
      return [s.decision ? decided(s.decision.state, s.decision.by) : s.expired ? t("nobody decided in time") : t("waits for an OK")];
    case "changed":
      return [s.found === 0 && !s.of ? t("nothing to change") : s.of ? t("{n} of {all} done", { n: s.found || 0, all: s.of }) : t("done")];
    case "refused":
      return [(WHY[s.why || ""] || WHY.input)()];
    case "failed":
      return [t("it failed")];
    case "asked_to_see":
      return [t("asked to see a hidden detail")];
    case "shown":
      return [t("shown to you")];
    case "task":
      return s.ended ? [stateWords(s.ended.state).toLowerCase(), s.ended.changes ? tn(s.ended.changes, "{n} change", "{n} changes") : "", takenBack(s.ended)] : [t("started")];
  }
  return [];
}

function nameOf(s: SessionStep): string {
  if (s.title) return s.title;
  switch (s.what) {
    case "searched":
      return t("Looked something up");
    case "read":
      return t("Read something");
    case "asked_to_see":
      return t("Asked for a detail");
    case "shown":
      return t("Wrote a text for you");
    case "task":
      return t("Ran a task");
  }
  return t("A change");
}

function row(s: SessionStep, org: string): StepRow {
  const changes = ["tried", "asked", "changed"].includes(s.what);
  return {
    key: "step:" + s.n,
    at: s.at,
    slab: waits(s) ? "ask" : ["refused", "failed"].includes(s.what) ? "dim" : s.what === "task" && !s.ended ? "wait" : "done",
    name: nameOf(s),
    line: [
      s.untold ? t("a system {org} wasn't told about", { org }) : s.system,
      (s.times || 1) > 1 ? tn(s.times!, "{n} time", "{n} times") : "",
      ...outcome(s),
      changes && s.fields?.length ? t("gave: {list}", { list: s.fields.join(", ") }) : "",
    ].filter(Boolean).join(" · "),
    about: s.about,
    action: s.run ? { label: t("See the task"), href: "#run/" + encodeURIComponent(s.run) } : waits(s) && s.approval ? { label: t("Review"), href: "#approvals/" + encodeURIComponent(s.approval) } : undefined,
    call: s.line,
  };
}

/** stepRows are the lines of a record: its steps, those that only prepared folded into one, and what the AI tool said it went on to. org is whose copy of the record it is, if it is one. */
export function stepRows(steps: SessionStep[], purposes: SessionPurpose[] = [], org = ""): StepRow[] {
  const out: StepRow[] = [];
  const later = purposes.length > 1 ? [...purposes] : [];
  let prep: { row: StepRow; systems: string[] } | null = null;
  const said = (until: number) => {
    while (later.length && Date.parse(later[0].at) <= until) {
      const p = later.shift()!;
      prep = null;
      out.push({ key: "purpose:" + p.at + out.length, at: p.at, slab: "dim", small: true, name: t("What for, in the AI's words: {text}", { text: p.text }), line: "", about: [] });
    }
  };
  for (const s of steps) {
    said(Date.parse(s.at));
    if (s.what !== "prep") {
      prep = null;
      out.push(row(s, org));
      continue;
    }
    if (!prep) {
      prep = { systems: [], row: { key: "step:" + s.n, at: s.at, slab: "dim", small: true, name: t("Found out what it can do"), line: "", about: [] } };
      out.push(prep.row);
    }
    if (s.system && !prep.systems.includes(s.system)) prep.systems.push(s.system);
    prep.row.line = prep.systems.join(", ");
  }
  said(Infinity);
  return out;
}

/** cameOf says what came of a session in a few words, the ones that matter most first. */
export function cameOf(c: Counts): string {
  const out = [
    c.waiting ? tn(c.waiting, "{n} change waits for an OK", "{n} changes wait for an OK") : "",
    c.changes ? tn(c.changes, "{n} change", "{n} changes") : "",
    c.undone ? tn(c.undone, "{n} taken back", "{n} taken back") : "",
    c.refused ? tn(c.refused, "{n} refused", "{n} refused") : "",
    c.failed ? tn(c.failed, "{n} failed", "{n} failed") : "",
    c.found ? tn(c.found, "{n} thing read", "{n} things read") : "",
  ].filter(Boolean);
  if (!c.waiting && !c.changes) out.unshift(t("Nothing changed"));
  return out.join(" · ");
}
