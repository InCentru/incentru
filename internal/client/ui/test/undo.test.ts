// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test } from "vitest";
import type { TaskUndo, TaskUndoStep } from "../src/lib/types";
import UndoLeft from "../src/parts/UndoLeft.svelte";
import UndoPlan from "../src/parts/UndoPlan.svelte";

let drawn: object | undefined;
afterEach(() => {
  if (drawn) unmount(drawn);
  drawn = undefined;
});

const step = (system: string, title: string, ok: boolean, message?: string) => ({ id: title, system, title, ok, message }) as TaskUndoStep;
const laptop = step("devices", "Take each one back", false);
const answer = (steps: TaskUndoStep[], stays?: TaskUndoStep[]) => ({ steps, stays, run: {} }) as TaskUndo;
const text = () => {
  flushSync();
  return document.body.textContent!.replace(/\s+/g, " ").trim();
};

test("an undo says first what it will do and what it can't", () => {
  drawn = mount(UndoPlan, { target: document.body, props: { undo: answer([step("chat", "Turn on the account", true)], [laptop]) } });
  expect(text()).toBe("Undo will do this: chat · Turn on the account What can't be undone from here: devices · Take each one back");
});

test("a system the summary already names is not named twice", () => {
  const off = { ...step("chat", "Turn on the account", true), preview: { summary: "Turn on Priya Nair’s account in chat" } } as TaskUndoStep;
  drawn = mount(UndoPlan, { target: document.body, props: { undo: answer([off]) } });
  expect(text()).toBe("Undo will do this: Turn on Priya Nair’s account in chat");
});

test("an undo that takes everything back has nothing to add", () => {
  const all = answer([step("chat", "Turn on the account", true)]);
  drawn = mount(UndoPlan, { target: document.body, props: { undo: all } });
  expect(text()).toBe("Undo will do this: chat · Turn on the account");
  unmount(drawn);
  drawn = mount(UndoLeft, { target: document.body, props: { undone: all } });
  expect(text()).toBe("");
});

test("what an undo left is listed after it", () => {
  drawn = mount(UndoLeft, { target: document.body, props: { undone: answer([step("chat", "Turn on the account", true), step("shop", "Set the price", false, "The shop did not answer.")], [laptop]) } });
  expect(text()).toBe("shop · Set the price: The shop did not answer. devices · Take each one back: Can't be undone");
});
