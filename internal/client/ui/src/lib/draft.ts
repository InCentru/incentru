// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What waits for the next screen: a routine the person started from somewhere else, such as a task
// they just ran, or the address of a website to add. In memory only: a routine may hold the names
// the task was run with.

import type { Routine } from "./types";

let held: Routine | undefined;
let site = "";

export function setDraft(r: Routine): void {
  held = r;
}

/** takeDraft gives the waiting routine once. */
export function takeDraft(): Routine | undefined {
  const r = held;
  held = undefined;
  return r;
}

/** setAddress keeps the address of a website the person is about to add. */
export function setAddress(address: string): void {
  site = address;
}

/** takeAddress gives the waiting address once. */
export function takeAddress(): string {
  const a = site;
  site = "";
  return a;
}
