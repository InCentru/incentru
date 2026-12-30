// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount, type Component } from "svelte";
import { afterEach, beforeAll, expect, test, vi } from "vitest";
import { sure } from "../src/lib/sure.svelte";
import Dialog from "../src/parts/Dialog.svelte";
import Menu from "../src/parts/Menu.svelte";
import Value from "../src/parts/Value.svelte";

let shown: object | undefined;
const pause = () => new Promise((ok) => setTimeout(ok, 5));

function draw(part: Component<any>, props = {}) {
  document.body.innerHTML = "";
  shown = mount(part, { target: document.body, props });
  flushSync();
}

beforeAll(() => {
  // jsdom draws no dialogs.
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) { this.open = true; };
});
afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
});

const press = (key: string) => {
  document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
  flushSync();
};

test("a menu is worked with the keyboard alone, and gives the focus back", async () => {
  const run = vi.fn();
  draw(Menu, { label: "More", items: [{ label: "First", run }, { label: "Second", run: vi.fn(), disabled: true, note: "Not here" }, { label: "Third", run: vi.fn() }] });
  const button = document.querySelector("button")!;
  expect(button.getAttribute("aria-expanded")).toBe("false");
  button.click();
  await pause();
  const at = () => document.activeElement!.textContent;
  expect(at()).toBe("First");
  press("ArrowDown");
  expect(at()).toContain("Not here");
  (document.activeElement as HTMLElement).click();
  flushSync();
  expect(document.querySelector("[role=menu]")).not.toBeNull();
  press("End");
  expect(at()).toBe("Third");
  press("ArrowDown");
  expect(at()).toBe("First");
  press("Escape");
  expect(document.querySelector("[role=menu]")).toBeNull();
  expect(document.activeElement).toBe(button);
  button.click();
  await pause();
  (document.activeElement as HTMLElement).click();
  flushSync();
  expect(run).toHaveBeenCalledTimes(1);
  expect(document.querySelector("[role=menu]")).toBeNull();
});

test("of a value and its stand-in, only the one in sight is there for a screen reader", () => {
  draw(Value, { real: "Priya Nair", standin: "[name 1]", ai: true });
  const heard = () => [...document.querySelectorAll(".v > :not([aria-hidden])")].map((e) => e.textContent);
  expect(heard()).toEqual(["[name 1]"]);
  unmount(shown!);
  draw(Value, { real: "Priya Nair", standin: "[name 1]", ai: false });
  expect(heard()).toEqual(["Priya Nair"]);
});

test("the question before a deletion is answered by its buttons, and closing it says no", async () => {
  draw(Dialog);
  for (const [answer, yes] of [["Delete", true], ["Cancel", false], ["", false]] as const) {
    const asked = sure("Delete this system?", "Delete");
    flushSync();
    await pause();
    const box = document.querySelector("dialog")!;
    expect(box.textContent).toContain("Delete this system?");
    if (answer) [...box.querySelectorAll("button")].find((b) => b.textContent === answer)!.click();
    else box.dispatchEvent(new Event("close"));
    expect(await asked).toBe(yes);
    flushSync();
    expect(document.querySelector("dialog")).toBeNull();
  }
});
