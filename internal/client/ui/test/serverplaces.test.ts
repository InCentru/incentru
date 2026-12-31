// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { copyFor, isPlace, MACHINES, PLACE_KEYS } from "../src/lib/serverplaces";
import { app } from "../src/lib/store.svelte";
import { choose, viewing, type PairedServer } from "../src/lib/target.svelte";
import Server from "../src/places/Server.svelte";

const file = readFileSync("../../../deploy/compose/compose.yaml", "utf8");
const office: PairedServer = { id: "srv1", name: "Home server", address: "192.168.1.20:7438", fingerprint: "AAAA", paired: "2026-01-01T00:00:00Z", reachable: true };
const given = { guide: "/guide", compose: file, install: "install it", unraid: "save it" };
let servers: PairedServer[] = [];
let mine = { systems: 3, routines: 2, routines_on: 1 };
let copy: { status: number; body: unknown } = { status: 200, body: {} };
const sent: [string, string, string][] = [];
let screen: ReturnType<typeof mount> | undefined;

beforeEach(() => {
  choose(null);
  viewing.servers = [];
  servers = [];
  mine = { systems: 3, routines: 2, routines_on: 1 };
  sent.length = 0;
  document.body.innerHTML = "";
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const method = init?.method || "GET";
    sent.push([method, url, String(init?.body || "")]);
    const said = url.endsWith("/copy-setup") ? copy : { status: 200, body: url === "/api/servers" ? { servers } : url === "/api/servers/my-setup" ? mine : url === "/api/servers/set-up" ? given : {} };
    return new Response(JSON.stringify(said.body), { status: said.status, headers: { "Content-Type": "application/json" } });
  });
});
afterEach(() => {
  if (screen) unmount(screen);
  screen = undefined;
  vi.unstubAllGlobals();
});

async function open(arg?: string) {
  app.route = { ...app.route, name: "server", arg } as typeof app.route;
  screen = mount(Server, { target: document.body });
  await vi.waitFor(() => { flushSync(); expect(sent.length).toBeGreaterThan(1); expect(document.body.textContent).not.toContain("Reading your servers"); expect(document.querySelector("[role=status]")).toBeNull(); });
}
const button = (name: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === name);

test("with no server, the page asks where incentru will run", async () => {
  await open();
  const links = [...document.querySelectorAll<HTMLAnchorElement>("a.tile")].map((a) => a.getAttribute("href"));
  expect(links).toEqual(PLACE_KEYS.map((k) => `#server/${k}`));
  expect(document.body.textContent).toContain("Where will incentru run?");
  expect(button("Copy my setup")).toBeUndefined();
});

test("a NAS shows its own steps with the compose file", async () => {
  await open("nas");
  expect(document.querySelector("ol")).toBeNull();
  button("Another with Docker")!.click();
  await vi.waitFor(() => { flushSync(); expect(document.querySelector("pre")).not.toBeNull(); });
  const shown = document.querySelector("pre")!.textContent!;
  const withoutZone = (s: string) => s.replace(/TZ: .*/, "TZ");
  expect(withoutZone(shown)).toBe(withoutZone(file));
});

test("the compose file is the repository's, on this computer's time", () => {
  const compose = (zone?: string) => copyFor("compose", given, zone);
  expect(compose()).toBe(file);
  expect(compose('x"\ny')).toBe(file);
  expect(compose("Europe/Bucharest")).toBe(file.replace('TZ: "Etc/UTC"', 'TZ: "Europe/Bucharest"'));
  expect(compose("Europe/Bucharest")).not.toBe(file);
  expect(copyFor("install", given, undefined)).toBe("install it");
  expect(copyFor("ls", given, undefined)).toBe("ls");
});

test("Unix servers use the machine-wide install for the service and pairing", () => {
  for (const id of ["linux", "macos", "rented"]) {
    const commands = MACHINES.find((m) => m.id === id)!.steps.flatMap((step) => step.copy ? [step.copy] : []);
    expect(commands).toEqual(["install", "sudo /usr/local/bin/incentru server install\nsudo /usr/local/bin/incentru server pair"]);
  }
});

test("every place has machines, and only product names go untranslated", () => {
  for (const k of PLACE_KEYS) expect(MACHINES.some((m) => m.place === k)).toBe(true);
  expect(isPlace("connect")).toBe(false);
  expect(isPlace(undefined)).toBe(false);
});

test("copying the setup stops the routines here, and says what happened", async () => {
  servers = [office];
  copy = { status: 200, body: { systems_added: ["crm"], systems_kept: ["shop"], tasks_added: [], routines_added: [{ id: "a", name: "Morning", was_on: true, on: true }, { id: "b", name: "Monthly", was_on: false, on: false }], routines_kept: null, integrations_missing: [], settings: true, stopped: ["Morning"], not_stopped: [] } };
  await open();
  await vi.waitFor(() => { flushSync(); expect(button("Copy my setup")).toBeDefined(); });
  button("Copy my setup")!.click();
  flushSync();
  expect(document.body.textContent).toContain("3 systems · 2 routines");
  button("Copy it")!.click();
  await vi.waitFor(() => { flushSync(); expect(document.body.textContent).toContain("Home server has your setup"); });
  expect(sent.find(([m]) => m === "POST")).toEqual(["POST", "/api/servers/srv1/copy-setup", '{"stop_here":true}']);
  for (const text of ["crm", "shop", "Morning", "Monthly", "Turned off on this computer"]) expect(document.body.textContent).toContain(text);
});

test("a copy that fails says why and can be tried again", async () => {
  servers = [office];
  copy = { status: 409, body: { error: "Update incentru on Home server first." } };
  await open();
  await vi.waitFor(() => { flushSync(); expect(button("Copy my setup")).toBeDefined(); });
  button("Copy my setup")!.click();
  flushSync();
  button("Copy it")!.click();
  await vi.waitFor(() => { flushSync(); expect(document.body.textContent).toContain("Update incentru on Home server first."); });
  expect(button("Copy it")!.disabled).toBe(false);
});

test("no copy to a server that only takes approvals, or from a computer with no systems", async () => {
  servers = [{ ...office, rights: "approve" }];
  await open();
  await new Promise((r) => setTimeout(r, 20));
  flushSync();
  expect(button("Copy my setup")).toBeUndefined();
  unmount(screen!);
  servers = [office];
  mine = { systems: 0, routines: 1, routines_on: 1 };
  sent.length = 0;
  await open();
  await new Promise((r) => setTimeout(r, 20));
  flushSync();
  expect(button("Copy my setup")).toBeUndefined();
});
