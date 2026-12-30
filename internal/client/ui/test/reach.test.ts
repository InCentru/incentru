// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import App from "../src/App.svelte";
import { seesWords } from "../src/lib/aisees";
import { deeds, pages } from "../src/lib/palette";
import { NEEDS_ARG, SCREENS } from "../src/lib/router";
import { app, clearCache, go } from "../src/lib/store.svelte";
import type { Overview } from "../src/lib/types";
import { example } from "./example";
import "./pages";

Element.prototype.scrollIntoView = () => {}; // jsdom has none
window.scrollTo = () => {};
let shown: ReturnType<typeof mount> | undefined;
async function open(hash: string, more: Partial<Overview> = {}) {
  if (shown) unmount(shown);
  const a = example();
  const answers: Record<string, unknown> = {
    "/api/overview": { ...a.overview, waiting: 2, ai_sees: { none: true }, ...more }, "/api/connections": a.connections, "/api/connectors": [], "/api/index": a.index, "/api/tasks": a.tasks, "/api/clients": [],
    "/api/runs": [], "/api/routines": [], "/api/routine-findings": [], "/api/activity": a.activity, "/api/health": a.health, "/api/demo": { running: false, connections: false },
    "/api/ai-job-offer": null, "/api/approvals": { changes: [] }, "/api/me": {},
  };
  vi.stubGlobal("fetch", async (path: string) => {
    const body = answers[path.split("?")[0]];
    return body === undefined ? new Response('{"error":"No."}', { status: 500 }) : new Response(JSON.stringify(body));
  });
  location.hash = hash;
  app.phase = "in";
  await go();
  shown = mount(App, { target: document.body });
  flushSync();
  await new Promise((ok) => setTimeout(ok, 40));
  flushSync();
}
/** offered are the things in the menus of the page, with the name of their button. */
const offered = () => [...document.querySelectorAll<HTMLButtonElement>('main button[aria-haspopup]')].flatMap((b) => {
  b.click();
  flushSync();
  const items = [...document.querySelectorAll("main [role=menu] [role=menuitem]")].map((e) => `${b.textContent!.trim()}: ${e.textContent!.trim()}`);
  b.click();
  flushSync();
  return items;
});
const links = (inside: string) => [...document.querySelectorAll(`${inside} a[href]`)].map((e) => e.getAttribute("href")!);
afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
  app.phase = "";
  clearCache();
  vi.unstubAllGlobals();
});

/**
 * What a person could do in version 0.4.4, and how they get there now, in two presses or fewer. An
 * address alone is in the menu. "box" is one press to open "Find or do" and one to choose. A second
 * address is a link on the page of the first, or what a short menu on it offers.
 */
const WAYS: [string, ...string[]][] = [
  ["See the tasks", "#tasks"],
  ["Start a task", "#tasks", "#task/recipe%3Asomeone_leaving"],
  ["Make a task", "#tasks", "New task: Choose its steps"],
  ["Open a task from a file", "#tasks", "New task: Open a task from a file"],
  ["See the routines", "#tasks", "#routines"],
  ["Make a routine", "box", "#routine/new"],
  ["See the check-ups", "#tasks", "#checkups"],
  ["Copy safely", "#tasks", "#copy"],
  ["Decide a change that waits", "#approvals"],
  ["Mend a system that stopped", "#approvals", "#connections/Helpdesk"],
  ["See what was done", "#activity"],
  ["See the AI sessions", "box", "#sessions"],
  ["See the systems", "#systems"],
  ["Open a system", "#systems", "#connections/Staff"],
  ["Add a system", "#systems", "#connect"],
  ["Add many websites", "box", "#add-sites"],
  ["See the clients", "#systems", "#clients"],
  ["Find a person or a thing", "box"],
  ["See everything found", "box", "#find"],
  ["See who has access", "#systems", "#people"],
  ["Go through an access review", "box", "#reviews"],
  ["See the settings", "#settings"],
  ["Connect an AI tool", "#settings", "#ai-tools"],
  ["Choose what the AI may see", "#privacy"],
  ["Pause the AI", "box", "pause"],
  ["Set the safety rules", "#settings", "#safety"],
  ["Choose how to be told", "#settings", "#notifications"],
  ["Pair a server", "#settings", "#server"],
  ["Join InCentru Cloud", "#settings", "#cloud"],
  ["Back up, move or delete the data", "#settings", "#data"],
  ["Look for updates", "#settings", "#settings/update"],
  ["Get help or report a problem", "#settings", "#health"],
  ["Answer the first questions again", "#settings", "#start/quick"],
];

test("everything the last version could do is two presses away", async () => {
  const box = [...deeds(false), ...pages()].flatMap((h) => [h.href, h.act]);
  await open("#activity");
  const menu = links("nav.rail");
  expect(document.querySelector("nav.rail button.find")).not.toBeNull();
  const there = new Map<string, string[]>();
  for (const [what, first, second] of WAYS) {
    if (first === "box") {
      if (second) expect(box, what).toContain(second);
      continue;
    }
    expect(menu, what).toContain(first);
    if (!second) continue;
    if (!there.has(first)) {
      await open(first);
      there.set(first, [...links("main"), ...offered()]);
    }
    expect(there.get(first), what).toContain(second);
  }
});

test("every page that needs no name is in the menu or the box", async () => {
  await open("#activity");
  const all = new Set([...links("nav.rail"), ...deeds(false).map((h) => h.href), ...pages().map((h) => h.href)]);
  for (const name of Object.keys(SCREENS)) if (!NEEDS_ARG.has(name)) expect(all, name).toContain("#" + name);
});

test("a screen reader hears each place, and how many things wait", async () => {
  const heard = () => [...document.querySelectorAll("nav.rail a.item")].slice(0, 4).map((e) => e.getAttribute("aria-label") || e.textContent!.trim());
  for (const [waiting, words] of [[0, "Waiting for you"], [1, "Waiting for you, 1 thing"], [2, "Waiting for you, 2 things"], [100, "Waiting for you, 100 things"]] as const) {
    await open("#activity", { waiting });
    expect(heard()).toEqual(["Tasks", words, "Activity", "Systems"]);
  }
  expect(document.querySelector(".badge")!.textContent).toBe("99+");
  expect(document.querySelector('nav.rail [aria-current="page"]')!.textContent!.trim()).toBe("Activity");
  // An older incentru on a server says only how many changes wait.
  await open("#activity", { waiting: undefined, approvals_pending: 3 });
  expect(heard()[1]).toBe("Waiting for you, 3 things");
});

test("the foot of the menu says which AI tool is in use and what it sees", async () => {
  const foot = () => document.querySelector("nav.rail .ai")!;
  await open("#activity");
  expect([foot().textContent!.trim(), foot().getAttribute("href")]).toEqual(["Example AIsees no values", "#privacy"]);
  await open("#activity", { paused: true });
  expect(foot().textContent).toContain("paused");
  await open("#activity", { ai_used: false, ai_connected: false });
  expect([foot().textContent!.trim(), foot().getAttribute("href")]).toEqual(["No AI toolthe app works without one", "#ai-tools"]);
  expect(seesWords({ none: false, fields: ["status", "city"] })).toBe("sees only status, city");
  expect(seesWords({ none: false, fields: ["status", "city", "plan"] })).toBe("sees some values");
  expect(seesWords({ none: false })).toBe("sees some values");
});
