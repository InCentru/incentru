// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Work that only this window holds, such as a routine on its way to its editor. It is gone when
// the window loads again, so the app asks before it does that by itself.

const kept: (() => boolean)[] = [];

/** holds names a check that says whether some part of the app holds such work now. */
export function holds(check: () => boolean): void {
  kept.push(check);
}

export const unsaved = (): boolean => kept.some((check) => check());
