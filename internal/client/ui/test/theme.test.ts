// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { afterEach, expect, test, vi } from "vitest";
import { flipTheme, setTheme, theme } from "../src/lib/theme.svelte";

const root = document.documentElement;
const start = () => new Function(readFileSync("public/theme.js", "utf8"))();
afterEach(() => {
  setTheme("");
  vi.unstubAllGlobals();
});

test("the app looks like the computer until the person presses the button, and then keeps it", () => {
  start();
  expect(root.dataset.theme).toBeUndefined();
  const computer = theme.now;
  const other = computer === "dark" ? "light" : "dark";
  flipTheme();
  expect([theme.chosen, theme.now, root.dataset.theme]).toEqual([other, other, other]);
  delete root.dataset.theme;
  start(); // the next time the page opens
  expect(root.dataset.theme).toBe(other);
  setTheme("");
  expect(theme.now).toBe(computer);
  delete root.dataset.theme;
  start();
  expect(root.dataset.theme).toBeUndefined();
});

test("a kept value that is no theme, or a browser that keeps nothing, changes nothing", () => {
  localStorage.setItem("incentru.theme", "purple");
  start();
  expect(root.dataset.theme).toBeUndefined();
  vi.stubGlobal("localStorage", { getItem: () => { throw new Error("no"); } });
  expect(start).not.toThrow();
});

test("the theme is set by a file of its own, before the app's script", () => {
  const page = readFileSync("index.html", "utf8");
  expect(page.indexOf('src="/theme.js"')).toBeGreaterThan(0);
  expect(page.indexOf('src="/theme.js"')).toBeLessThan(page.indexOf('type="module"'));
});
