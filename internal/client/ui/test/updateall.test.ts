// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { type Component, flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { local } from "../src/lib/palette";
import { app, clearCache, go } from "../src/lib/store.svelte";
import { rights, viewing } from "../src/lib/target.svelte";
import { closeRun, lookForUpdates, summary, updateEverything, updates, updating, type UpdateRun } from "../src/lib/updateall.svelte";
import UpdateAll from "../src/parts/UpdateAll.svelte";
import AddSystem from "../src/places/AddSystem.svelte";
import { settingsRows } from "../src/places/settings";
import { example } from "./example";

const none = { done: [], failed: [], broken: [] };
const shop = { key: "shop", name: "Shop", from: "1.0.0", to: "1.1.0", systems: ["our-shop"] };
const chat = { key: "chat", name: "Chat", from: "2.0.0", to: "2.1.0" };
const stays = [
  { key: "till", name: "Till", version: "1.0.0", why: "needs_newer", newer: "2.0.0" },
  { key: "desk", name: "Desk", version: "1.0.0", why: "withdrawn", reason: "It lost notes." },
  { key: "mail", name: "Mail", version: "1.0.0", why: "chosen", newer: "1.5.0", reason: "It sent twice." },
];

let answers: Record<string, unknown>;
let asked: string[];
let screen: object | undefined;
beforeEach(() => {
  vi.useFakeTimers();
  asked = [];
  answers = { "/api/integrations/updates": { offers: [shop, chat], stays, run: none }, "/api/machine": { update_check: false }, "/api/overview": { ai_connected: true }, "/api/health": {}, "/api/connectors": [] };
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const call = `${init?.method || "GET"} ${path}`;
    asked.push(init?.body && init.body !== "{}" ? `${call} ${init.body}` : call);
    const body = answers[call] ?? answers[path];
    return body === undefined ? new Response('{"error":"No such page."}', { status: 404 }) : new Response(JSON.stringify(body));
  });
});
afterEach(async () => {
  if (screen) unmount(screen);
  screen = undefined;
  viewing.server = null;
  rights.now = {};
  answers["/api/integrations/updates"] = { offers: [], stays: [], run: none };
  answers["/api/integrations/updates/run"] = none;
  await vi.advanceTimersByTimeAsync(1500); // a run still followed ends
  await closeRun();
  await lookForUpdates();
  clearCache();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const settle = async (ms = 0) => {
  await vi.advanceTimersByTimeAsync(ms);
  flushSync();
};
async function open(what: Component<any> = UpdateAll, props = {}) {
  screen = mount(what, { target: document.body, props });
  await lookForUpdates();
  await settle();
}
const text = () => document.body.textContent!.replace(/\s+/g, " ");
const button = (label: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === label);

test("the line counts what can be updated, and names what stays", async () => {
  await open();
  expect(text()).toContain("2 integrations have a newer version");
  expect(text()).toContain("Version 1.0.0 now, 1.1.0 available");
  expect(text()).toContain("It needs a newer incentru.");
  expect(text()).toContain("there is no newer one: It lost notes.");
  expect(text()).toContain("so it stays. 1.5.0 is available. Its maker withdrew it: It sent twice.");
});

test("on Systems it counts the connected ones and says that the others are updated too", async () => {
  await open(UpdateAll, { connected: true });
  expect(text()).toContain("1 integration your systems use has a newer version");
  expect(text()).toContain("also updates 1 integration that no system uses yet.");
  answers["/api/integrations/updates"] = { offers: [chat], stays: [], run: none };
  await lookForUpdates();
  await settle();
  expect(document.querySelector("section")).toBeNull();
});

test("without updates, and for who does not manage incentru, there is nothing", async () => {
  await open();
  const deed = () => local(example(), "update every").flatMap((g) => g.hits).find((h) => h.act === "update");
  expect(deed()?.detail).toBe("2 integrations have a newer version");
  rights.now = { rules: true, named: true };
  await settle();
  expect(document.querySelector("section")).toBeNull();
  expect(deed()).toBeUndefined();
  rights.now = {};
  answers["/api/integrations/updates"] = { offers: [], stays, run: none };
  await lookForUpdates();
  await settle();
  expect(document.querySelector("section")).toBeNull();
  expect(deed()).toBeUndefined();
});

test("a run says where it is, starts once, and says what came of it", async () => {
  const failed = { ...chat, message: "This download did not pass incentru's safety checks." };
  await open();
  answers["POST /api/integrations/updates"] = { ...none, state: "updating", at: 1, of: 2, name: "Chat" };
  answers["/api/integrations/updates/run"] = { ...none, state: "updating", at: 2, of: 2, name: "Shop", failed: [failed] };
  button("Update everything")!.click();
  await settle();
  expect(text()).toContain("Updating 1 of 2: Chat");
  await updateEverything();
  expect(asked.filter((a) => a.startsWith("POST /api/integrations/updates"))).toHaveLength(1);
  await settle(800);
  expect(text()).toContain("Updating 2 of 2: Shop");

  const over: UpdateRun = { state: "done", done: [shop], failed: [failed], broken: ["our-shop"] };
  answers["/api/integrations/updates/run"] = over;
  answers["/api/integrations/updates"] = { offers: [chat], stays, run: over };
  await settle(800);
  expect(updating()).toBe(false);
  expect(text()).toContain("1 integration is updated.");
  expect(text().split("AI tools that are open see the change after they restart.")).toHaveLength(2);
  expect(text()).toContain(failed.message);
  expect(text()).toContain("This system doesn't answer as expected now: our-shop.");
  expect(asked).toContain("GET /api/health");

  button("Try again")!.click();
  await settle();
  expect(asked).toContain('POST /api/integrations/updates {"key":"chat"}');
});

test("a run that began in another window is followed here", async () => {
  answers["/api/integrations/updates"] = { offers: [chat], stays: [], run: { ...none, state: "testing", done: [shop] } };
  await open();
  expect(text()).toContain("Checking the systems that use them…");
  answers["/api/integrations/updates/run"] = { ...none, state: "done", done: [shop, chat] };
  answers["/api/integrations/updates"] = { offers: [], stays: [], run: { ...none, state: "done", done: [shop, chat] } };
  await settle(800);
  expect(text()).toContain("2 integrations are updated.");
  button("Close")!.click();
  await settle();
  expect(asked).toContain("DELETE /api/integrations/updates/run");
  expect(document.querySelector("section")).toBeNull();
});

test("nobody looking at it is told when it is done", async () => {
  answers["POST /api/integrations/updates"] = { ...none, state: "updating" };
  answers["/api/integrations/updates/run"] = { ...none, state: "done", problem: "The marketplace can't be reached." };
  await updateEverything();
  await settle(800);
  expect(app.toast?.text).toBe("The marketplace can't be reached.");
});

test("what is known of this computer is not shown for a server, and an older one has none", async () => {
  await open();
  viewing.server = { id: "s", name: "Server" };
  expect(updates().offers).toEqual([]);
  answers["/api/servers/s/api/integrations/updates"] = { offers: [shop], stays: [], run: { ...none, state: "updating", at: 1, of: 1, name: "Shop" } };
  await lookForUpdates();
  expect(updating()).toBe(true);
  viewing.server = { id: "older", name: "Older" };
  await lookForUpdates();
  expect(updates().offers).toEqual([]);
});

test("a row of Add a system shows its new version as soon as it is updated", async () => {
  answers["/api/connectors"] = [{ key: "shop", name: "Shop" }, { key: "chat", name: "Chat" }];
  answers["/api/connections"] = [];
  answers["/api/integrations"] = { entries: [{ key: "shop", name: "Shop", bundled: "1.0.0", update: "1.1.0" }, { key: "chat", name: "Chat", bundled: "2.0.0", update: "2.1.0" }] };
  answers["/api/integrations/updates"] = { offers: [chat], stays: [], run: { ...none, state: "updating", at: 2, of: 2, name: "Chat", done: [shop] } };
  answers["/api/integrations/updates/run"] = { ...none, state: "updating", at: 2, of: 2, name: "Chat", done: [shop] };
  location.hash = "#connect";
  void go();
  await open(AddSystem);
  await settle(50);
  const rows = [...document.querySelectorAll("li.row")].map((r) => r.textContent!.replace(/\s+/g, " "));
  expect(rows.find((r) => r.includes("Shop"))).toContain("Updated to version 1.1.0.");
  expect(rows.find((r) => r.includes("Chat"))).toContain("Update available: version 2.1.0.");
  expect(button("Update")!.disabled).toBe(true);
});

test("Settings says beside Updates how many there are", () => {
  const row = (integrations?: number) => settingsRows({ integrations }).flatMap((g) => g.rows).find((r) => r.key === "update")!.value;
  expect(row(3)).toBe("3 integrations have a newer version");
  expect(row(0)).toBe("See whether a newer version is out");
  expect(summary({ ...none, state: "done" })).toBe("Everything is up to date.");
});
