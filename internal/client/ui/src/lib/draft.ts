// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What waits for the next screen: a routine the person started from somewhere else, such as a task
// they just ran, or the settings of a system to add. In memory only: a routine may hold the names
// the task was run with.

import type { Routine } from "./types";

let held: Routine | undefined;
let settings: { connector: string; set: Record<string, unknown>; byHand: boolean } | undefined;

export function setDraft(r: Routine): void {
  held = r;
}

/** takeDraft gives the waiting routine once. */
export function takeDraft(): Routine | undefined {
  const r = held;
  held = undefined;
  return r;
}

/** setSettings keeps what is already known of a system the person is about to add. byHand says its sign-in button can't work, so its form opens with the fields to type. */
export function setSettings(connector: string, set: Record<string, unknown>, byHand = false): void {
  settings = { connector, set, byHand };
}

/** takeSettings gives what waits for a system of connector, once. */
export function takeSettings(connector: string): { set: Record<string, unknown>; byHand: boolean } {
  const s = settings;
  settings = undefined;
  return s?.connector === connector ? { set: s.set, byHand: s.byHand } : { set: {}, byHand: false };
}
