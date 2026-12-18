// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A routine the person started from somewhere else, such as a task they just ran, waiting for
// the editor to open it. In memory only: it may hold the names the task was run with.

import type { Routine } from "./types";

let held: Routine | undefined;

export function setDraft(r: Routine): void {
  held = r;
}

/** takeDraft gives the waiting routine once. */
export function takeDraft(): Routine | undefined {
  const r = held;
  held = undefined;
  return r;
}
