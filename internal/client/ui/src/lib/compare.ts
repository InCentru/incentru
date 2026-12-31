// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { t } from "./i18n";
import { names, when } from "./when";

/** What one system says of a detail. */
export interface ComparedValue {
  side: string;
  system: string;
  state: "known" | "empty" | "not_known" | "in" | "out" | "no_group";
  text?: string;
  /** What the system calls the detail, and the name the app gives it back by. */
  label?: string;
  fact?: string;
  /** incentru can change it in this system. */
  can?: boolean;
  /** Which scheduled tasks set it too, a sentence each. */
  writers?: string[];
}

/** One detail that two systems or more have. */
export interface ComparedLine {
  detail: string;
  label: string;
  group?: boolean;
  state: "same" | "different" | "only_in" | "not_known";
  values: ComparedValue[];
}

export interface ComparedSystem {
  side?: string;
  system: string;
  connector: string;
  title?: string;
  found: "found" | "not_found" | "not_known";
  on: boolean | null;
  updated?: string;
  read_at?: string;
  synced_from?: string;
  url?: string;
  /** It was changed and its list is being read again. */
  reading?: boolean;
}

export interface CompareView {
  kind: string;
  several: boolean;
  systems: ComparedSystem[];
  lines: ComparedLine[];
  alone: ComparedValue[];
  said: { id: string; text: string }[];
  /** The task that makes the systems agree, when something here can be changed. */
  task?: string;
}

export const differs = (l: ComparedLine): boolean => l.state === "different" || l.state === "only_in";

/** places are the systems of the values in the state, each once. */
const places = (l: ComparedLine, state: ComparedValue["state"]) => [...new Set(l.values.filter((v) => v.state === state).map((v) => v.system))];

/** lineWords says what the systems have, such as "Sales in staff-directory, Marketing in office-suite". */
export function lineWords(l: ComparedLine): string {
  const out: string[] = [];
  if (l.group) {
    const inside = places(l, "in");
    const add = (words: string, systems: string[]) => systems.length && out.push(words);
    add(t("in {systems}", { systems: names(inside) }), inside);
    const outside = places(l, "out").filter((s) => !inside.includes(s));
    add(t("not in {systems}", { systems: names(outside) }), outside);
    const unknown = places(l, "not_known").filter((s) => !inside.includes(s) && !outside.includes(s));
    add(t("not known in {systems}", { systems: names(unknown) }), unknown);
    return out.join(inside.length + outside.length + unknown.length > out.length ? "; " : ", ");
  }
  const texts = [...new Set(l.values.filter((v) => v.state === "known").map((v) => v.text || ""))];
  for (const text of texts) {
    const systems = [...new Set(l.values.filter((v) => v.state === "known" && v.text === text).map((v) => v.system))];
    out.push(t("{value} in {systems}", { value: text, systems: names(systems) }));
  }
  const empty = places(l, "empty");
  if (empty.length) out.push(t("empty in {systems}", { systems: names(empty) }));
  const unknown = places(l, "not_known");
  if (unknown.length) out.push(t("not known in {systems}", { systems: names(unknown) }));
  return out.join(new Set(l.values.map((v) => v.system)).size > out.length ? "; " : ", ");
}

/** lineTitle is what the line is about. */
export const lineTitle = (l: ComparedLine): string => (l.group ? t("Group {name}", { name: l.label }) : l.label);

/** systemWords says how a system stands: found or not, on or off, and when it was changed and read. */
export function systemWords(s: ComparedSystem, person: boolean): string {
  const read = when(s.read_at);
  const seen = read ? t("last read {when}", { when: read }) : "";
  if (s.found === "not_found") return [t("Not found"), seen].filter(Boolean).join(" · ");
  if (s.found === "not_known") return [t("Not known: its list was not read whole"), seen].filter(Boolean).join(" · ");
  const changed = when(s.updated);
  return [
    t("Found here"),
    person && (s.on === null ? t("on or off not known") : s.on ? t("active") : t("turned off")),
    changed ? t("changed {when}", { when: changed }) : t("last change not known"),
    seen,
  ].filter(Boolean).join(" · ");
}

/** What making the others agree with one system would do to a line. */
export interface Match {
  line: ComparedLine;
  /** Whether it can be done, and whether it is ticked before the person chooses. */
  can: boolean;
  on: boolean;
  /** What happens, such as "Sales in office-suite", or why nothing does. */
  words: string;
  /** The systems incentru cannot change it in. */
  there: string[];
}

/**
 * matches are the lines the system called right is sure of and another one says something else on.
 * Leaving a group and emptying a detail are not ticked.
 */
export function matches(lines: ComparedLine[], right: string): Match[] {
  const out: Match[] = [];
  for (const line of lines.filter(differs)) {
    const it = line.values.find((v) => v.system === right);
    if (!it || it.state === "not_known" || it.state === "no_group" || (it.state === "empty" && line.detail === "name")) continue;
    const others = line.values.filter((v) => v.system !== right && v.state !== "not_known" && v.state !== "no_group" && (line.group ? v.state !== it.state : v.state !== it.state || v.text !== it.text));
    if (!others.length) continue;
    const able = others.filter((v) => v.can).map((v) => v.system);
    const systems = names([...new Set(able.length ? able : others.map((v) => v.system))]);
    const words = !able.length ? t("incentru cannot change this there.")
      : it.state === "in" ? t("They are added in {systems}", { systems })
      : it.state === "out" ? t("They are taken out in {systems}", { systems })
      : it.state === "empty" ? t("It is emptied in {systems}", { systems })
      : t("{value} in {systems}", { value: it.text || "", systems });
    out.push({ line, can: able.length > 0, on: able.length > 0 && (it.state === "known" || it.state === "in"), words, there: [...new Set(others.filter((v) => !v.can).map((v) => v.system))] });
  }
  return out;
}

/** writers are the warnings about scheduled tasks on a line, each once. */
export const writers = (l: ComparedLine): string[] => [...new Set(l.values.flatMap((v) => v.writers || []))];
