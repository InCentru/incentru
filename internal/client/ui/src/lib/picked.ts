// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The person or thing a task was started for from its page, waiting for the task's form to
// open. In memory only, so the name never reaches an address or a window's title.

import type { FindItem } from "./types";

let held: { task: string; item: FindItem } | undefined;

export function setPicked(task: string, item: FindItem): void {
  held = { task, item };
}

/** takePicked gives the person or thing once, to the task it was meant for. */
export function takePicked(task: string): FindItem | undefined {
  const h = held;
  held = undefined;
  return h?.task === task ? h.item : undefined;
}
