// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Measures how soon Tasks is there: from opening the page to the moment its tasks are drawn, the
// median of ten loads, with nothing kept from before, with what the last visit kept, and in
// Romanian. It needs Playwright, which is not a dependency of this folder:
//
//   NODE_PATH=<a node_modules with playwright> node scripts/measure.mjs <a one-time Client link>

import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { gzipSync } from "node:zlib";

const { chromium } = createRequire(import.meta.url)("playwright");
const LOADS = 10;
const link = process.argv[2];
if (!link) throw new Error("usage: node scripts/measure.mjs <a one-time Client link>");

const tasks = new URL(link).origin + "/#tasks";
const browser = await chromium.launch();
const first = await browser.newContext();
const page = await first.newPage();
await page.goto(link);
await page.waitForFunction(() => performance.getEntriesByName("tasks").length);
await page.waitForTimeout(1000);
const storageState = await first.storageState();

/** load opens Tasks in a new browser profile and returns the milliseconds until it is drawn. */
async function load(change) {
  const state = structuredClone(storageState);
  for (const o of state.origins) o.localStorage = change(o.localStorage);
  const context = await browser.newContext({ storageState: state });
  const p = await context.newPage();
  await p.goto(tasks);
  const at = await p.waitForFunction(() => performance.getEntriesByName("tasks")[0]?.startTime);
  const ms = await at.jsonValue();
  await context.close();
  return ms;
}
async function median(name, change) {
  const all = [];
  for (let i = 0; i < LOADS; i++) all.push(await load(change));
  all.sort((a, b) => a - b);
  console.log(`${name}: ${Math.round((all[LOADS / 2 - 1] + all[LOADS / 2]) / 2)} ms (${Math.round(all[0])} to ${Math.round(all[LOADS - 1])})`);
}

const without = (key) => (items) => items.filter((i) => i.name !== key);
await median("First visit", without("incentru.screen.v1"));
await median("Again", (items) => items);
const put = (path, body) => page.evaluate(([path, body]) => fetch(path, {
  method: "PUT", body: JSON.stringify(body),
  headers: { "Content-Type": "application/json", Authorization: "Bearer " + localStorage.getItem("incentru-session") },
}), [path, body]);
await put("/api/settings/language", { language: "ro" });
await median("In Romanian, first visit", (items) => [...without("incentru.screen.v1")(items), { name: "incentru.language", value: "ro" }]);
await put("/api/settings/language", { language: "" });
await browser.close();

const script = readFileSync(new URL("../../web/app/app.js", import.meta.url));
console.log(`app.js: ${script.length} bytes, ${gzipSync(script).length} compressed`);
