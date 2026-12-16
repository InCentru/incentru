// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { app, clearCache } from "../src/lib/store.svelte";
import Find from "../src/places/Find.svelte";
import Home from "../src/places/Home.svelte";
import { example } from "./example";

const asked: string[] = [];
function client(answers: Record<string, unknown>) {
  asked.length = 0;
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push(`${init?.method || "GET"} ${path}`);
    const body = answers[path.split("?")[0]];
    return body === undefined ? new Response('{"error":"That part is broken."}', { status: 500 }) : new Response(JSON.stringify(body));
  });
}
let home: object | undefined;
async function show(screen = Home): Promise<HTMLElement> {
  home = mount(screen, { target: document.body });
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  return document.body;
}
afterEach(() => {
  if (home) unmount(home);
  clearCache();
  vi.unstubAllGlobals();
});

test("Home shows each part, and one that fails keeps the others", async () => {
  const a = example();
  client({
    "/api/overview": a.overview, "/api/connections": a.connections, "/api/health": a.health,
    "/api/index": a.index, "/api/approvals": a.approvals, "/api/connectors": a.connectors,
  });
  const page = await show();
  expect(page.querySelector("h1")!.textContent).toContain("2 things need you.");
  expect(page.textContent).toContain("Turn off Priya Nair in Staff");
  expect(page.textContent).toContain("Working · 214 people");
  expect([...page.querySelectorAll("[role=alert]")].map((e) => e.textContent)).toEqual(["That part is broken."]);
});

test("with no system, Home shows how to start", async () => {
  client({ "/api/overview": { ...example().overview, connections: 0, approvals_pending: 0 }, "/api/connections": [], "/api/health": { areas: [] }, "/api/index": { systems: [] }, "/api/activity": { today: { tools: [] } }, "/api/connectors": [], "/api/demo/start": {} });
  const page = await show();
  const choices = [...page.querySelectorAll<HTMLElement>(".choices > *")];
  expect(choices.map((c) => c.getAttribute("href"))).toEqual(["#start", null, "#data/import"]);
  choices[1].click();
  await new Promise((ok) => setTimeout(ok, 20));
  expect(asked).toContain("POST /api/demo/start");
});

test("Find says when a system is not listed yet", async () => {
  app.route = { name: "find", arg: "Priya", hash: "#find/Priya" };
  client({ "/api/connections": example().connections, "/api/find": { groups: [] }, "/api/index": { systems: [{ system: "Staff", state: "waiting" }] } });
  const page = await show(Find);
  expect(page.textContent).toContain("Nothing found for “Priya”.");
  expect(page.textContent).toContain("incentru is still listing what is in your systems");
});
