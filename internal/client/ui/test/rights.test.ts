// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import App from "../src/App.svelte";
import { app, clearCache, go } from "../src/lib/store.svelte";
import { rights } from "../src/lib/target.svelte";
import type { Me } from "../src/lib/types";
import { example } from "./example";
import "./pages";

Element.prototype.scrollIntoView = () => {}; // jsdom has none
window.scrollTo = () => {};
let shown: ReturnType<typeof mount> | undefined;
const asked: string[] = [];

async function open(hash: string, me: Partial<Me>, paused = false) {
  const a = example();
  a.overview.paused = paused;
  const answers: Record<string, unknown> = { "/api/me": { scope: "", language: "", ...me }, "/api/overview": a.overview, "/api/connections": a.connections,
    "/api/connectors": [], "/api/index": a.index, "/api/tasks": a.tasks, "/api/clients": [], "/api/runs": [], "/api/routines": [], "/api/routine-findings": [],
    "/api/activity": a.activity, "/api/health": a.health, "/api/demo": { running: false, connections: false }, "/api/ai-job-offer": null };
  vi.stubGlobal("fetch", async (path: string) => {
    asked.push(path.split("?")[0]);
    const body = answers[path.split("?")[0]];
    return body === undefined ? new Response('{"error":"No."}', { status: 403 }) : new Response(JSON.stringify(body));
  });
  rights.now = me;
  location.hash = hash;
  app.phase = "in";
  await go();
  shown = mount(App, { target: document.body });
  flushSync();
  await new Promise((r) => setTimeout(r, 50));
  flushSync();
}

afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
  rights.now = {};
  asked.length = 0;
  app.phase = "";
  clearCache();
  vi.unstubAllGlobals();
});

const hers = { rules: true, named: true, person: "Priya Nair" };

test("without rules everything is offered", async () => {
  await open("#systems", {});
  expect(document.querySelector('a[href="#connect"]')).not.toBeNull();
  expect(asked).toContain("/api/health");
});

test("somebody who doesn't manage incentru is not offered what only a manager may do", async () => {
  await open("#systems", hers);
  expect(document.querySelector('a[href="#connect"]')).toBeNull();
  expect(document.body.textContent).not.toContain("Try things on a made-up company");
  expect(asked).not.toContain("/api/health");
  expect(asked).not.toContain("/api/demo");
});

test("Tasks offers only what they may do", async () => {
  await open("#tasks", hers);
  for (const href of ["#copy", "#connect", "#start"]) expect(document.querySelector(`a[href="${href}"]`), href).toBeNull();
  expect(document.querySelector('a[href^="#task/"]')).not.toBeNull();
  await open("#tasks", { ...hers, here: true });
  expect(document.querySelector('a[href="#copy"]')).not.toBeNull();
});

test("a screen for managers says so to anybody else", async () => {
  await open("#privacy", hers);
  expect(document.body.textContent).toContain("Only the people who look after incentru can do this.");
  expect(asked).not.toContain("/api/masking");
});

test("somebody the rules don't name gets one plain page, and the app's own settings", async () => {
  await open("#tasks", { rules: true });
  expect(document.getElementById("title")?.textContent).toContain("You don't have access here yet");
  expect(asked).not.toContain("/api/connections");
  location.hash = "#settings";
  await go();
  flushSync();
  expect(document.getElementById("title")?.textContent).toContain("Settings");
});

test("the bar of a page offers only what they may do", async () => {
  const seen = () => [[...document.querySelectorAll("header.bar button")].some((b) => b.textContent!.trim() === "New task"), !!document.querySelector('header.bar a[href="#routines"]')];
  const resume = () => [...document.querySelectorAll("button")].some((b) => b.textContent === "Resume");
  await open("#tasks", {}, true);
  expect([...seen(), resume()]).toEqual([true, true, true]);
  unmount(shown!);
  await open("#tasks", hers, true);
  expect([...seen(), resume()]).toEqual([false, true, false]);
  unmount(shown!);
  await open("#tasks", { rules: true }, true);
  expect([...seen(), resume()]).toEqual([false, false, false]);
});

test("somebody the rules do not name is told so on Find", async () => {
  await open("#find", { rules: true, named: false });
  expect(document.querySelector("#find")).toBeNull();
  const heads = [...document.querySelectorAll("h1")].filter((h) => !h.closest("[hidden]")).map((h) => h.textContent);
  expect(new Set(heads)).toEqual(new Set(["You don't have access here yet"]));
  expect(document.body.textContent).not.toContain("Opening");
});
