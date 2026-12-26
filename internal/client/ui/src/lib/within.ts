// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// An input can name another one that holds what its thing is inside, such as the repository of an
// issue. Picking the issue fills in the repository, and choosing another repository takes out the
// issue. incentru checks the two again before anything is sent.

import { post } from "./api";
import { filled, sent } from "./picked";
import type { FindItem, TaskInput } from "./types";

/** The values of a form that a person fills in, by input. */
export interface Values {
  get(key: string): unknown;
  /** Fills in the input, or empties it with undefined. It does nothing for one filled in otherwise. */
  set(key: string, value: unknown): void;
}

const isPicked = (v: unknown): boolean => (Array.isArray(v) ? v : [v]).some((x) => !!x && typeof x === "object");

/** samePlace says two values of the input that holds the others are the same place. */
export function samePlace(a: unknown, b: unknown): boolean {
  if (a && b && typeof a === "object" && typeof b === "object") {
    const [x, y] = [a as FindItem, b as FindItem];
    return x.id === y.id && x.kind === y.kind && x.system === y.system;
  }
  const text = (v: unknown) => (v && typeof v === "object" ? (v as FindItem).title : String(v ?? "")).trim().toLowerCase();
  return text(a) === text(b);
}

/** placed keeps the picked things of a task's form together with what they are inside. */
export function placed(task: () => string, inputs: () => TaskInput[], values: Values) {
  /** What each picked thing was found to be inside, by the input it was picked for. */
  const known = new Map<string, unknown>();

  /** takeOut empties the inputs whose picked thing is not inside what is now filled in for key. */
  function takeOut(key: string, but = "") {
    const now = values.get(key);
    if (!filled(now)) return;
    for (const i of inputs()) {
      if (i.within !== key || i.key === but || !isPicked(values.get(i.key))) continue;
      if (known.has(i.key) && samePlace(known.get(i.key), now)) continue;
      known.delete(i.key);
      values.set(i.key, undefined);
    }
  }

  /** bring fills in what the thing picked for the input is inside, and what that is inside. */
  async function bring(input: TaskInput, deep = 0): Promise<void> {
    const v = values.get(input.key);
    known.delete(input.key);
    if (!input.within || !isPicked(v) || deep > inputs().length) return;
    const body = JSON.stringify(sent(input, v));
    let place: unknown;
    try {
      place = (await post<{ value: unknown }>(`/api/tasks/${encodeURIComponent(task())}/within`, { input: input.key, value: JSON.parse(body) })).value;
    } catch {
      return; // the check before the run says what is missing
    }
    // Something else was picked in the meantime.
    if (!filled(place) || JSON.stringify(sent(input, values.get(input.key))) !== body) return;
    known.set(input.key, place);
    const holder = inputs().find((i) => i.key === input.within);
    if (!holder || samePlace(values.get(holder.key), place)) return;
    values.set(holder.key, place);
    takeOut(holder.key, input.key);
    await bring(holder, deep + 1);
  }

  return {
    /** changed is for what a person does to an input. */
    async changed(key: string): Promise<void> {
      const input = inputs().find((i) => i.key === key);
      if (!input) return;
      takeOut(key);
      await bring(input);
    },
    /** start fills in the places of what the form opened with. */
    async start(): Promise<void> {
      for (const i of inputs()) await bring(i);
    },
  };
}
