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
}

export interface CompareView {
  kind: string;
  several: boolean;
  systems: ComparedSystem[];
  lines: ComparedLine[];
  alone: ComparedValue[];
  said: { id: string; text: string }[];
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
