// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

/** What just happened to the task, for a screen reader. */
export const said = $state({ text: "" });

export function announce(text: string): void {
  said.text = text;
}
