// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { mount, unmount } from "svelte";
import { expect, test } from "vitest";
import { local } from "../src/lib/when";
import RunSteps from "../src/parts/RunSteps.svelte";
import { A_FEW } from "../src/places/tasks";

test("a waiting step shows its local run date and time even among many systems", async () => {
  const due = "2027-01-03T14:30:00Z";
  const step = {
    id: "invite", title: "Send invitation", on: true, optional: false, changes: true, can_undo: false,
    state: "waiting", items: [{ id: "invite", state: "waiting", due, can_undo: false }],
  };
  const systems = [
    { system: "Chat", steps: [step] },
    ...Array.from({ length: A_FEW }, (_, i) => ({ system: "System " + i, steps: [] })),
  ];
  const view = mount(RunSteps, { target: document.body, props: { systems } });
  try {
    expect(document.querySelector("details[open] li")?.textContent).toContain("Runs " + local(due));
  } finally {
    await unmount(view);
  }
});

test("the slab of a step is dim until it runs, and stands out only when it needs a look", async () => {
  const states = { pending: "dim", scheduled: "dim", skipped: "dim", running: "run", done: "done", read: "done", waiting: "wait", failed: "wait" };
  const steps = Object.keys(states).map((state) => ({ id: state, title: state, on: true, optional: false, changes: true, can_undo: false, state, items: [] }));
  const view = mount(RunSteps, { target: document.body, props: { systems: [{ system: "Chat", steps }] } });
  try {
    expect([...document.querySelectorAll(".slab")].map((s) => s.classList[1])).toEqual(Object.values(states));
  } finally {
    await unmount(view);
  }
});
