// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { go } from "../src/lib/store.svelte";
import { viewing } from "../src/lib/target.svelte";
import { ask, install, look, needsNewer, update } from "../src/lib/update.svelte";
import AddSystem from "../src/places/AddSystem.svelte";
import SetUp from "../src/places/SetUp.svelte";

const newest = { newer: false, current: "1.0.0", latest: "1.0.0", how: "This is the latest version." };
const newer = { newer: true, current: "1.0.0", latest: "1.1.0", how: "Update downloads it.", can_apply: true };
const byHand = { newer: true, current: "1.0.0", latest: "1.1.0", how: "Install it the way you installed it.", command: "get incentru" };

let screen: object | undefined;
let asked: string[] = [];
afterEach(() => {
  if (screen) unmount(screen);
  screen = undefined;
  viewing.server = null;
  update.now = { state: "unknown" };
  vi.unstubAllGlobals();
});

const settle = async () => {
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};

/** open shows a screen with two integrations that need a newer incentru. */
async function open(what: typeof SetUp | typeof AddSystem, check: unknown, machine: object = { update_check: true }) {
  asked = [];
  const entries = ["shop", "till"].map((key) => ({ key, name: key, category: "shop", needs_newer: true }));
  const answers: Record<string, unknown> = {
    "/api/connectors": [], "/api/connections": [], "/api/integrations": { entries }, "/api/machine": machine, "/api/machine/check-update": check,
    "/api/machine/update": { version: "1.1.0", restarting: false, note: "Restart your AI tool to use the new version." },
  };
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push(`${init?.method || "GET"} ${path}`);
    const body = answers[path];
    return body === undefined ? new Response('{"error":"GitHub did not answer."}', { status: 502 }) : new Response(JSON.stringify(body));
  });
  location.hash = what === SetUp ? "#connect/shop" : "#connect";
  go();
  screen = mount(what, { target: document.body });
  await settle();
  return document.body;
}
const button = (page: HTMLElement, label: string) => [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === label);

test("what an integration waits for follows what the check found", () => {
  expect(needsNewer({ state: "found", check: newest })).toEqual({ line: "Comes with the next version of incentru." });
  expect(needsNewer({ state: "found", check: newer })).toEqual({ line: "It needs a newer incentru.", button: "update" });
  expect(needsNewer({ state: "found", check: byHand })).toMatchObject({ how: byHand.how, command: byHand.command });
  expect(needsNewer({ state: "failed", text: "GitHub did not answer." })).toMatchObject({ button: "retry", line: "It needs a newer incentru. GitHub did not answer." });
  viewing.server = { id: "s", name: "Server" };
  expect(needsNewer({ state: "found", check: newer })).toEqual({ line: "It needs a newer incentru.", how: "Do this on the server itself." });
});

test("an integration that needs a newer incentru has the button that gets it", async () => {
  const page = await open(SetUp, newer);
  button(page, "Update incentru")!.click();
  await settle();
  expect(asked).toContain("POST /api/machine/update");
  expect(page.textContent).toContain("The update is installed. Restart your AI tool to use the new version.");
});

test("with the newest incentru there is no button", async () => {
  const page = await open(SetUp, newest);
  expect(page.textContent).toContain("Comes with the next version of incentru.");
  expect(button(page, "Update incentru")).toBeUndefined();
});

test("a check that failed can be tried again", async () => {
  const page = await open(SetUp, undefined);
  expect(page.textContent).toContain("GitHub did not answer.");
  expect(button(page, "Try again")).toBeDefined();
});

test("incentru does not look by itself when that is turned off", async () => {
  const page = await open(SetUp, newer, { update_check: false });
  expect(asked).not.toContain("POST /api/machine/check-update");
  button(page, "Check for a newer version")!.click();
  await settle();
  expect(button(page, "Update incentru")).toBeDefined();
});

test("a list of them asks once", async () => {
  const page = await open(AddSystem, byHand);
  expect(asked.filter((a) => a.includes("check-update"))).toHaveLength(1);
  expect([...page.querySelectorAll("a")].filter((a) => a.textContent?.trim() === "How to update")).toHaveLength(2);
  expect(page.textContent).not.toContain("get incentru");
});

test("installing waits for a check that is under way", async () => {
  await open(SetUp, newer, { update_check: false });
  void ask();
  await install();
  expect(asked.slice(-2)).toEqual(["POST /api/machine/check-update", "POST /api/machine/update"]);
  expect(update.now.state).toBe("installed");
});

test("an update of this computer says nothing about a server shown since", async () => {
  await open(SetUp, newest);
  const installing = install();
  viewing.server = { id: "s", name: "Server" };
  await Promise.all([look(), installing]);
  expect(update.now.state).not.toBe("installed");
});
