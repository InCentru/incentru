// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What waits for the next screen: a routine the person started from somewhere else, such as a task
// they just ran, or the settings of a system to add. In memory only: a routine may hold the names
// the task was run with.

import type { Source } from "./script";
import type { OwnTask, Routine } from "./types";
import { holds } from "./unsaved";

let held: Routine | undefined;
type Settings = { set: Record<string, unknown>; byHand: boolean; lines?: Record<string, number> };
let settings: (Settings & { connector: string }) | undefined;
let script: { source: Source; connector: string } | undefined;

export function holdScript(source: Source, connector: string) {
  script = { source, connector };
}

export function fromScript(key: string) {
  return script?.connector === key;
}

export function takeScript() {
  const src = script?.source;
  script = undefined;
  settings = undefined;
  return src;
}

export function setDraft(r: Routine): void {
  held = r;
}

/** takeDraft gives the waiting routine once. */
export function takeDraft(): Routine | undefined {
  const r = held;
  held = undefined;
  return r;
}

let made: OwnTask | undefined;

/** setMade keeps a task made of what ran, or opened from a file, until its editor opens. */
export function setMade(k: OwnTask): void {
  made = k;
}

/** takeMade gives the waiting task once. */
export function takeMade(): OwnTask | undefined {
  const k = made;
  made = undefined;
  return k;
}

let steps: string[] = [];

/** setSteps keeps the ids of the forms a new task starts with, until its editor opens. */
export function setSteps(forms: string[]): void {
  steps = forms;
}

/** takeSteps gives them once. */
export function takeSteps(): string[] {
  const s = steps;
  steps = [];
  return s;
}

/** setSettings keeps what is already known of a system the person is about to add. byHand says its sign-in button can't work, so its form opens with the fields to type. */
export function setSettings(connector: string, set: Record<string, unknown>, byHand = false, lines?: Record<string, number>): void {
  settings = { connector, set, byHand, lines };
}

/** takeSettings gives what waits for a system of connector, once. */
export function takeSettings(connector: string): Settings {
  const s = settings;
  settings = undefined;
  return s?.connector === connector ? { set: s.set, byHand: s.byHand, lines: s.lines } : { set: {}, byHand: false };
}

let sites = "";

/** setSites keeps the website addresses pasted while adding a system, until the page for many opens. */
export function setSites(text: string): void {
  sites = text;
}

/** takeSites gives the waiting addresses once, or "". */
export function takeSites(): string {
  const s = sites;
  sites = "";
  return s;
}

holds(() => !!(held || settings || script || made || steps.length || sites));
