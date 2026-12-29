// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A question to answer with yes or no before something is deleted, drawn by Dialog.svelte.

interface Question {
  text: string;
  /** The word on the button that goes on. */
  yes: string;
  done: (yes: boolean) => void;
  /** Where the keyboard was. */
  from: Element | null;
}

export const asking = $state<{ now: Question | null }>({ now: null });

/** sure asks, and answers true when the person goes on. */
export function sure(text: string, yes: string): Promise<boolean> {
  answer(false);
  return new Promise((done) => (asking.now = { text, yes, done, from: document.activeElement }));
}

/** answer ends the question and puts the keyboard back where it was. */
export function answer(yes: boolean): void {
  const was = asking.now;
  if (!was) return;
  asking.now = null;
  was.done(yes);
  setTimeout(() => (was.from as HTMLElement | null)?.focus?.());
}
