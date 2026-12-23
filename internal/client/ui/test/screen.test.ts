// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import App from "../src/App.svelte";
import { takeDraft } from "../src/lib/draft";
import { app, clearCache, finding, go } from "../src/lib/store.svelte";
import Find from "../src/places/Find.svelte";
import FirstRun from "../src/places/FirstRun.svelte";
import Home from "../src/places/Home.svelte";
import Person from "../src/places/Person.svelte";
import Settings from "../src/places/Settings.svelte";
import Thing from "../src/places/Thing.svelte";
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

test("Got it takes what a routine found off Home", async () => {
  const a = example();
  const run = {
    id: "0123456789abcdef", routine: "morning-check", name: "Morning check", trigger: "schedule", started: "2026-01-05T08:00:00Z",
    headline: "", state: "found", state_words: "", found: [{ system: "Staff", says: "2 accounts have not signed in for 90 days", count: 2 }],
  };
  client({
    "/api/overview": a.overview, "/api/connections": a.connections, "/api/health": a.health, "/api/index": a.index,
    "/api/approvals": a.approvals, "/api/routine-findings": [run], "/api/routine-runs/0123456789abcdef/seen": {},
  });
  const page = await show();
  expect(page.textContent).toContain("Morning check found something");
  const button = [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Got it")!;
  button.click();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  expect(asked).toContain("POST /api/routine-runs/0123456789abcdef/seen");
  expect(page.textContent).not.toContain("Morning check found something");
});

const offered = () => {
  const a = example();
  const routine = { name: "Weekly report", when: { schedule: { every: "week", days: ["mon"], at: "09:00" } }, do: [{ task: { id: "recipe:report" } }, { tell: { here: true } }] };
  client({
    "/api/overview": a.overview, "/api/connections": a.connections, "/api/health": a.health, "/api/index": a.index,
    "/api/approvals": a.approvals, "/api/routine-findings": [],
    "/api/ai-job-offer": { key: "recipe:report", times: 4, title: "Weekly report", systems: ["Shop"], task: "recipe:report", routine },
  });
  return routine;
};
const press = async (page: HTMLElement, label: string) => {
  [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === label)!.click();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};

test("No thanks takes the offer of a repeated job off Home", async () => {
  offered();
  const page = await show();
  expect(page.textContent).toContain("Your AI did this 4 times in the last 30 days");
  expect(asked.filter((x) => x === "PUT /api/ai-job-offer").length).toBe(1);
  await press(page, "No thanks");
  expect(asked.filter((x) => x === "PUT /api/ai-job-offer").length).toBe(2);
  expect(page.textContent).not.toContain("Your AI did this");
});

test("a routine offered for a repeated job opens in the editor and is not saved", async () => {
  const routine = offered();
  const page = await show();
  await press(page, "Set up a routine");
  expect(location.hash).toBe("#routine/new");
  expect(takeDraft()).toEqual(routine);
  expect(asked.some((x) => x.includes("/api/routines"))).toBe(false);
  location.hash = "";
});

test("Home shows each part, and one that fails keeps the others", async () => {
  const a = example();
  client({
    "/api/overview": a.overview, "/api/connections": a.connections, "/api/health": a.health,
    "/api/index": a.index, "/api/approvals": a.approvals, "/api/connectors": a.connectors, "/api/routine-findings": [],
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
  expect(choices.map((c) => c.getAttribute("href"))).toEqual(["#start/quick", null, "#data/import"]);
  choices[1].click();
  await new Promise((ok) => setTimeout(ok, 20));
  expect(asked).toContain("POST /api/demo/start");
});

const people = { key: "person", kind: "person", label: "People", items: [{ kind: "person", id: "0a1b2c3d4e5f6071", title: "Priya Nair", detail: "priya.nair@example.org", systems: ["Staff", "Helpdesk"] }] };
const ticket = { kind: "ticket", id: "4821", ref: "aaaabbbbccccdddd", title: "Can't sign in", state: "Open", open: true, system: "Helpdesk" };
const tickets = { key: "ticket", kind: "ticket", label: "Tickets", items: [ticket], more: 3, systems: ["Helpdesk"] };
const index = { systems: [{ system: "Staff", state: "idle", last: "2026-01-31T09:00:00Z" }] };
const priya = {
  id: "0a1b2c3d4e5f6071", name: "Priya Nair", email: "priya.nair@example.org", joined: true, maybe: [], noticed: [],
  accounts: [
    { system: "Staff", connector: "ldap", id: "1", name: "Priya Nair", email: "priya.nair@example.org", on: true, admin: false, groups: ["Finance"], roles: [], two_step: false, facts: [] },
    { system: "Helpdesk", connector: "desk", id: "2", login: "pnair", on: false, admin: false, groups: [], roles: [], facts: [], url: "https://desk.example.org/users/2" },
  ],
  things: [{ system: "Helpdesk", kind: "ticket", label: "Tickets", link: "Requester", count: 4, open: 1, items: [ticket] }],
};
const click = async (page: HTMLElement, text: string) => {
  [...page.querySelectorAll<HTMLElement>("button,a")].find((b) => b.textContent!.includes(text))!.click();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};

test("Find filters by kind, and keeps its results for the way back", async () => {
  client({ "/api/connections": example().connections, "/api/index": index, "/api/find": { groups: [people, tickets] } });
  finding.text = "priya";
  const page = await show(Find);
  expect(page.querySelector("[role=status]")!.textContent).toBe("5 found");
  expect([...page.querySelectorAll(".chip")].map((c) => c.textContent)).toEqual(["Everything · 5", "People · 1", "Tickets · 4"]);
  await click(page, "Tickets · 4");
  expect(asked.some((a) => a.includes("kinds=ticket"))).toBe(true);
  expect([...page.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Tickets in Helpdesk"]);
  expect(page.querySelector(".list a")!.getAttribute("href")).toBe("#thing/aaaabbbbccccdddd");
  unmount(home!);
  asked.length = 0;
  await show(Find);
  expect(page.querySelector("h2")!.textContent).toBe("Tickets in Helpdesk");
  expect(asked.filter((a) => a.includes("/api/find"))).toEqual([]);
});

test("Find says when a system is not listed yet, and offers to do it", async () => {
  finding.text = "Priya";
  const waiting = { systems: [{ system: "Staff", state: "waiting" }] };
  client({ "/api/connections": example().connections, "/api/find": { groups: [] }, "/api/index": waiting, "/api/index/refresh": waiting });
  const page = await show(Find);
  expect(page.textContent).toContain("Nothing found for “Priya”.");
  expect(page.textContent).toContain("incentru is still listing what is in Staff");
  await click(page, "Look through them now");
  expect(asked).toContain("POST /api/index/refresh");
});

test("a person's page shows their accounts and what points at them", async () => {
  app.route = { name: "person", arg: priya.id, hash: `#person/${priya.id}` };
  client({ "/api/connections": example().connections, [`/api/people/${priya.id}`]: priya, [`/api/people/${priya.id}/split`]: { ...priya, joined: false, accounts: [priya.accounts[0]] } });
  const page = await show(Person);
  expect(page.querySelector("h1")!.textContent).toBe("Priya Nair");
  expect(page.textContent).toContain("Accounts in 2 systems");
  const [staff, desk] = [...page.querySelectorAll("article")].map((a) => a.textContent);
  expect(staff).toContain("2-step sign-in");
  expect(desk).toContain("Turned off");
  expect(desk).toContain("4, 1 open");
  expect(page.querySelector("article a")!.getAttribute("href")).toBe("https://desk.example.org/users/2");
  await click(page, "They are different people");
  expect(page.querySelectorAll("article").length).toBe(1);
});

test("a thing's page links to the person it points at", async () => {
  app.route = { name: "thing", arg: ticket.ref, hash: `#thing/${ticket.ref}` };
  client({ [`/api/things/${ticket.ref}`]: { ...ticket, label: "Tickets", facts: [{ label: "Priority", value: "High" }], links: [{ label: "Requester", items: people.items, values: [] }], things: [], noticed: [] } });
  const page = await show(Thing);
  expect(page.querySelector("header")!.textContent).toContain("Tickets · Helpdesk");
  expect(page.textContent).toContain("High");
  expect(page.querySelector(".list a")!.getAttribute("href")).toBe(`#person/${priya.id}`);
});

test("no name ends up in the address, the window's title or the browser's storage", async () => {
  client({ "/api/connections": example().connections, "/api/index": index, "/api/find": { groups: [people, tickets] }, [`/api/people/${priya.id}`]: priya });
  app.phase = "in";
  location.hash = "#find/Priya%20Nair";
  await go();
  const page = await show(App);
  expect(page.textContent).toContain("priya.nair@example.org");
  expect(location.hash).toBe("#find");
  location.hash = page.querySelector(".list a")!.getAttribute("href")!;
  await go();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  expect(page.querySelector("h1")!.textContent).toBe("Priya Nair");
  const left = [location.href, document.title, JSON.stringify({ ...localStorage }), JSON.stringify({ ...sessionStorage })].join(" ");
  expect(left).not.toMatch(/priya|nair/i);
  expect(document.title).toContain("Person");
});

test("the first run starts with three choices, and a quick start asks what you look after", async () => {
  sessionStorage.clear();
  client({ "/api/connectors": [], "/api/connections": [], "/api/mcp": { tools: [] } });
  const page = await show(FirstRun);
  expect(page.querySelector("h1")!.textContent).toBe("Look after all your systems from one place.");
  const choices = [...page.querySelectorAll<HTMLElement>(".choices > *")];
  expect(choices.map((c) => c.querySelector(".name")!.textContent)).toEqual(["Quick start", "Try it on a made-up company first", "Bring my setup from another computer"]);
  choices[0].click();
  flushSync();
  expect(page.querySelector("h1")!.textContent).toBe("What do you look after?");
  expect(page.textContent).toContain("Question 1 of 3");
  expect(page.querySelectorAll(".tiles [aria-pressed]").length).toBe(8);
});

test("Settings shows six groups with their values in words", async () => {
  const a = example();
  client({
    "/api/overview": { ...a.overview, paused: false, masking: "Hide people" },
    "/api/machine": { version: "1.2.0", notify: true, notify_available: true },
    "/api/locks": { locks: [{ name: "approve_changes", value: "", fixed: "" }, { name: "read_only", value: "on", fixed: "Set on this computer." }], mine: { approve_changes: true } },
    "/api/mcp": { tools: [] },
    "/api/settings/summary": { on: false, at: "08:30" },
    "/api/data": { total: 2400000 },
    "/api/me": { language: "" },
  });
  const page = await show(Settings);
  expect([...page.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["AI tools (optional)", "Safety", "Telling you", "Server and team", "Your data", "This app"]);
  expect(page.textContent).toContain("None yet. Add one, or use incentru without AI.");
  expect(page.textContent).toContain("Set by your organisation");
  expect(page.textContent).toContain("2.3 MB on this computer");
});
