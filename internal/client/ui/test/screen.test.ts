// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { type Component, flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import App from "../src/App.svelte";
import { takeDraft } from "../src/lib/draft";
import { app, clearCache, finding, go, refreshOverview } from "../src/lib/store.svelte";
import Activity from "../src/places/Activity.svelte";
import ApprovalCard from "../src/parts/ApprovalCard.svelte";
import Find from "../src/places/Find.svelte";
import Person from "../src/places/Person.svelte";
import Routine from "../src/places/Routine.svelte";
import System from "../src/places/System.svelte";
import TaskFlow from "../src/places/TaskFlow.svelte";
import Settings from "../src/places/Settings.svelte";
import Tasks from "../src/places/Tasks.svelte";
import Thing from "../src/places/Thing.svelte";
import Waiting from "../src/places/Waiting.svelte";
import { example } from "./example";
import "./pages";

Element.prototype.scrollIntoView = () => {}; // jsdom has none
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
async function show(screen: Component<any> = Tasks, props: object = {}): Promise<HTMLElement> {
  home = mount(screen, { target: document.body, props });
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  return document.body;
}
afterEach(() => {
  if (home) unmount(home);
  clearCache();
  vi.unstubAllGlobals();
});

test.each([
  ["yes", "Add them to the group again.", "Can be undone: Add them to the group again."],
  ["no", "The account cannot be restored.", "The account cannot be restored."],
])("an approval card labels its undo note when undo is %s", async (undo, note, expected) => {
  const change = {
    ...example().approvals.changes![0], tool: "remove_from_group",
    requested: "2026-01-05T08:00:00Z", expires: "2026-01-05T08:30:00Z",
  };
  client({ [`/api/approvals/${change.id}`]: { ...change, preview: { undo, undo_how: note } } });
  home = mount(ApprovalCard, { target: document.body, props: { change } });
  await vi.waitFor(() => {
    expect([...document.querySelectorAll("article p.quiet")].map((p) => p.textContent)).toContain(expected);
  });
});

test("Got it takes what a routine found off the page", async () => {
  const a = example();
  const run = {
    id: "0123456789abcdef", routine: "morning-check", name: "Morning check", trigger: "schedule", started: "2026-01-05T08:00:00Z",
    headline: "", state: "found", state_words: "", found: [{ system: "Staff", says: "2 accounts have not signed in for 90 days", count: 2 }],
  };
  client({
    "/api/overview": a.overview, "/api/connections": a.connections, "/api/health": a.health, "/api/index": a.index,
    "/api/approvals": a.approvals, "/api/routine-findings": [run], "/api/routine-runs/0123456789abcdef/seen": {},
  });
  const page = await show(Waiting);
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

test("No thanks takes the offer of a repeated job off Tasks", async () => {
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
  expect(asked.some((x) => /^(POST|PUT) .*\/api\/routines/.test(x))).toBe(false);
  location.hash = "";
});

test("Waiting for you shows each part, and one that fails keeps the others", async () => {
  const a = example();
  client({ "/api/overview": a.overview, "/api/connections": a.connections, "/api/health": a.health, "/api/approvals": a.approvals, "/api/approvals/abcd2345": a.approvals.changes![0] });
  const page = await show(Waiting);
  expect(page.querySelector("h1")!.textContent).toBe("Waiting for you");
  expect(page.textContent).toContain("Turn off Priya Nair in Staff");
  expect(page.textContent).toContain("Helpdesk no longer accepts the sign-in.");
  expect([...page.querySelectorAll("[role=alert]")].map((e) => e.textContent)).toEqual(["That part is broken."]);
});

test("a change asked for while the page is open shows by itself, and tests no system again", async () => {
  const a = example();
  const answers = { "/api/connections": a.connections, "/api/health": { areas: [] }, "/api/routine-findings": [], "/api/approvals/abcd2345": a.approvals.changes![0] };
  client({ ...answers, "/api/overview": { ...a.overview, approvals_pending: 0 }, "/api/approvals": { changes: [] } });
  const page = await show(Waiting);
  expect(page.textContent).toContain("Nothing waits for you.");
  client({ ...answers, "/api/overview": { ...a.overview, approvals_pending: 1 }, "/api/approvals": a.approvals });
  await refreshOverview();
  flushSync();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  expect(page.textContent).toContain("Turn off Priya Nair in Staff");
  expect(page.textContent).not.toContain("Nothing waits for you.");
  expect(asked).not.toContain("GET /api/health");
});

test("a problem found while the page is open shows by itself", async () => {
  const a = example();
  const answers = { "/api/connections": a.connections, "/api/routine-findings": [], "/api/approvals": { changes: [] } };
  client({ ...answers, "/api/overview": { ...a.overview, approvals_pending: 0, waiting: 0 }, "/api/health": { areas: [] } });
  const page = await show(Waiting);
  client({ ...answers, "/api/overview": { ...a.overview, approvals_pending: 0, waiting: 1 }, "/api/health": a.health });
  await refreshOverview();
  flushSync();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  expect(page.textContent).toContain("Helpdesk no longer accepts the sign-in.");
});

test("with no system, Tasks shows how to start", async () => {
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
  app.route = { name: "find", arg: null, hash: "#find" };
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

test("Find says when a system gave only a part of its list", async () => {
  finding.text = "Priya";
  client({ "/api/connections": example().connections, "/api/find": { groups: [people] }, "/api/index": { systems: [{ system: "Staff", state: "idle", short: true }, { system: "Helpdesk", state: "idle" }] } });
  const page = await show(Find);
  expect(page.textContent).toContain("Staff gave only a part of its list, so not everything is found here.");
  expect(page.textContent).not.toContain("Helpdesk gave only");
  expect([...page.querySelectorAll("a")].find((a) => a.textContent === "See what to do")!.getAttribute("href")).toBe("#connections/Staff");
});

test("a person's page shows their accounts and what points at them", async () => {
  app.route = { name: "person", arg: priya.id, hash: `#person/${priya.id}` };
  client({ "/api/connections": example().connections, [`/api/people/${priya.id}`]: priya, [`/api/people/${priya.id}/split`]: { ...priya, joined: false, accounts: [priya.accounts[0]] } });
  const page = await show(Person, { id: priya.id });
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
  const page = await show(Thing, { id: ticket.ref });
  expect(page.querySelector(".lead")!.textContent).toContain("Tickets · Helpdesk");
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

test("Settings shows six groups with their values in words", async () => {
  const a = example();
  client({
    "/api/overview": { ...a.overview, paused: false, masking: "Hide people" },
    "/api/machine": { version: "1.2.0" },
    "/api/locks": { locks: [{ name: "approve_changes", value: "", fixed: "" }, { name: "read_only", value: "on", fixed: "Set on this computer." }], mine: { approve_changes: true } },
    "/api/mcp": { tools: [] },
    "/api/settings/reach": { here: { urgent: true, rest: true }, ways: [{ kind: "phone", connection: "n1", urgent: true, rest: false }], quiet_from: "", quiet_to: "", summary_at: "08:30" },
    "/api/data": { total: 2400000 },
    "/api/me": { language: "" },
  });
  const page = await show(Settings);
  expect([...page.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["AI tools (optional)", "Safety", "Telling you", "Server and team", "Your data", "This app"]);
  expect(page.textContent).toContain("None yet. Add one, or use incentru without AI.");
  expect(page.textContent).toContain("Set by your organisation");
  expect(page.textContent).toContain("What can't wait: this computer, your phone. The rest: this computer");
  expect(page.textContent).toContain("2.3 MB on this computer");
});

const type = async (page: HTMLElement, id: string, text: string) => {
  const field = page.querySelector<HTMLInputElement>("#" + id)!;
  field.focus();
  field.value = text;
  field.dispatchEvent(new Event("input", { bubbles: true }));
  await new Promise((ok) => setTimeout(ok, 300));
  flushSync();
};

test("Find offers what can be done, first when the title says it", async () => {
  const a = example();
  client({ "/api/connections": a.connections, "/api/index": index, "/api/tasks": a.tasks, "/api/actions": a.actions, "/api/find": { groups: [people] } });
  finding.text = "unlock";
  const page = await show(Find);
  expect(page.querySelector("[role=status]")!.textContent).toBe("2 found");
  expect([...page.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Things you can do", "People"]);
  expect(page.querySelector("a.row")!.getAttribute("href")).toBe("#task/action%3AStaff%3Aunlock");
  await click(page, "Things you can do · 1");
  expect([...page.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Things you can do"]);
});

test("Find offers what can be done while no system has a list", async () => {
  const a = example();
  client({ "/api/connections": a.connections, "/api/index": { systems: [] }, "/api/tasks": [], "/api/actions": a.actions, "/api/find": { groups: [] } });
  finding.text = "tickets";
  const page = await show(Find);
  expect(page.textContent).toContain("List tickets");
  expect(page.textContent).not.toContain("Nothing found");
});

const system = async (actions: unknown[]) => {
  app.route = { name: "connections", arg: "Staff", hash: "#connections/Staff" };
  const a = example();
  client({
    "/api/connections": a.connections, "/api/index": a.index, "/api/overview": a.overview, "/api/health": a.health, "/api/connectors": [],
    "/api/connections/Staff": { name: "Staff", connector: "ldap", actions: [], privacy: "", outside_content: false }, "/api/tasks": [], "/api/recommendations": { items: [] }, "/api/actions": actions,
  });
  return show(System);
};

test("a system's page lists what it can do, with what needs a specialist apart", async () => {
  const page = await system(example().actions);
  expect(page.textContent).toContain("Everything you can do here");
  expect([...page.querySelectorAll("a.row")].map((x) => x.getAttribute("href"))).toEqual(["#task/action%3AStaff%3Aunlock", "#task/action%3AStaff%3Asearch"]);
  expect(page.querySelector("details details a.row")!.textContent).toContain("Search entries");
  expect(page.textContent).not.toContain("List tickets");
});

test("while this computer may only look, changes are shown but don't open", async () => {
  const page = await system(example().actions.map((x) => ({ ...x, blocked: x.changes })));
  expect(page.querySelector(".row.off")!.textContent).toContain("Unlock an account");
  expect(page.querySelector('a[href="#safety"]')).not.toBeNull();
  expect(page.querySelector('a[href="#task/action%3AStaff%3Aunlock"]')).toBeNull();
});

const form = (more: object) => ({
  id: "action:Shop:order_get", title: "Look at an order", systems: ["Shop"], changes: false, report: true, steps: 1, can_schedule: true,
  steps_by_system: [{ system: "Shop", steps: [{ id: "do", title: "Look at an order", optional: false, on: true, changes: false }] }],
  inputs: [{ key: "id", label: "Order", type: "order", pick: "order", kinds: ["order"], required: true }], ...more,
});
const open = async (f: ReturnType<typeof form>, from = "", plan: object = {}, run: object = {}) => {
  app.route = { name: "task", arg: f.id, hash: `#task/${f.id}` };
  app.from = from;
  const results = [{ label: f.title, columns: ["", ""], rows: [["Number", "1001"], ["Placed", "2026-01-05"]], parts: [{ label: "Items", columns: ["Name"], rows: [["Mug"]], links: ["thing/aaaabbbbccccdddd"] }] }];
  client({
    [`/api/tasks/${encodeURIComponent(f.id)}`]: f, "/api/routines/ready": [], "/api/find": { groups: [{ key: "order", kind: "order", label: "Orders", items: [{ kind: "order", id: "1001", title: "Order 1001", system: "Shop" }] }] },
    "/api/tasks/run": run,
    [`/api/tasks/${encodeURIComponent(f.id)}/preview`]: { id: "p", report: true, changes: 0, expires: "2099-01-01T00:00:00Z", systems: [], results, ...plan },
  });
  return show(TaskFlow);
};

test("something that only looks has its form and its results on one page", async () => {
  const page = await open(form({}), "#connections/Shop");
  expect(page.querySelector("header a")!.textContent).toBe("Shop");
  expect(page.querySelector(".steps")).toBeNull();
  expect(page.textContent).not.toContain("When?");
  page.querySelector<HTMLInputElement>("#in-id")!.focus();
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  expect(asked.some((x) => x.includes("system=Shop&kinds=order&q="))).toBe(true);
  await click(page, "Order 1001");
  await click(page, "Show");
  expect(page.querySelector(".results")!.textContent).toContain("Jan 5, 2026");
  expect(page.querySelector(".results td a")!.getAttribute("href")).toBe("#thing/aaaabbbbccccdddd");
  expect(page.querySelector("form")).not.toBeNull();
});

const unlock = (before: string, after: string, same: boolean) => ({ report: false, results: [], changes: same ? 0 : 1, summary: same ? "Nothing will change" : "1 change in 1 system",
  systems: [{ system: "Staff", steps: [{ id: "Staff/u", title: "Unlock the account", changes: true, optional: false, on: true, undo: "yes", can_undo: false,
    items: [{ id: "Staff/u", can_undo: false, same, preview: { does: "Unlock Priya Nair’s account", rows: [{ field: "Account", before, after, has_before: true }] } }] }] }] });

test("the check step says each change in one line, with the value now and after", async () => {
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", unlock("locked", "unlocked", false));
  await click(page, "Next: check the changes");
  expect(page.querySelector("table")).toBeNull();
  expect(page.textContent).toContain("Unlock Priya Nair’s account");
  expect(page.querySelector(".read")!.textContent!.replace(/\s+/g, " ")).toContain("Account: locked");
  expect(page.textContent).toContain("Make the change");
});

test("one disclosure per system shows every value and undo notes stay visible", async () => {
  const note = "Undoing this turns the account off.";
  const systems = ["Chat", "Mail", "Files", "Shop", "Staff"].map((system, i) => {
    const previews = [
      { does: "Create Zoë Müller’s account", undo_how: `${note} (${system})`, rows: [
        { field: "Login", after: "zoe.muller" },
        { field: "Email address", after: "zoe@example.org" },
        { field: "Place", has_before: true, after: "" },
      ] },
      { does: "Add Zoë Müller to groups", rows: [{ field: "Groups", after: "Sales" }, { field: "Role", after: "Member" }] },
    ];
    if (i === 3) return { system, details: ["Groups: Sales"], steps: [
      { id: "create", changes: true, on: true, items: [{ id: "create", preview: previews[0] }] },
      { id: "add", changes: true, on: true, later: true, title: "Add to groups" },
    ] };
    return { system, steps: previews.slice(0, i === 4 ? 1 : 2).map((preview, j) => ({
      id: system + j, title: preview.does, changes: true, on: true, items: [{ id: system + j, preview }],
    })) };
  });
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", { report: false, results: [], changes: 9, systems });
  await click(page, "Next: check the changes");
  const lines = page.querySelectorAll('ul[aria-label="What changes"] > li');
  expect(lines).toHaveLength(5);
  lines.forEach((line, i) => {
    expect(line.querySelectorAll("details")).toHaveLength(1);
    const details = line.querySelector("details")!;
    expect(line.textContent).toContain(`Undo: ${note} (${systems[i].system})`);
    expect(details.textContent).not.toContain(note);
    details.querySelector("summary")!.click();
    expect(details.open).toBe(true);
    expect([...details.querySelectorAll("dd")].map((el) => el.textContent)).toEqual(
      ["zoe.muller", "zoe@example.org", ...(i >= 3 ? [] : ["Sales", "Member"])]);
    if (i === 3) expect(details.textContent).toContain("Groups: Sales");
    expect(line.textContent).not.toContain("Place");
  });
});

test("an undo note that is the same for every change is shown once", async () => {
  const note = "A removed account can't be brought back.";
  const items = ["Ada", "Ben", "Cleo"].map((name) => ({ id: name, preview: { does: `Remove ${name}`, undo_how: note, rows: [] } }));
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", { report: false, results: [], changes: 3,
    systems: [{ system: "Chat", steps: [{ id: "remove", title: "Remove", changes: true, on: true, items }] }] });
  await click(page, "Next: check the changes");
  expect(page.querySelectorAll('ul[aria-label="What changes"] > li')).toHaveLength(3);
  expect(page.textContent!.split(`Undo: ${note}`)).toHaveLength(2);
});

test("when nothing would change, the check step says so and offers no change", async () => {
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", unlock("not locked", "not locked", true));
  await click(page, "Next: check the changes");
  expect(page.querySelector("h2")!.textContent).toBe("Nothing will change");
  expect(page.textContent).toContain("Account: not locked");
  expect(page.textContent).not.toContain("Make the");
  expect(page.textContent).not.toContain("undo");
  expect([...page.querySelectorAll(".buttons button, .buttons a")].map((b) => b.textContent!.trim())).toEqual(["Back"]);
});

test("Check says why the person would be left out and only offers Back", async () => {
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", {
    report: false, results: [], changes: 0,
    systems: [{ system: "helpdesk", stage_title: "Suspend a user", left_out: "Martin Kovac has no account in helpdesk.", steps: [] }],
  });
  await click(page, "Next: check the changes");
  const check = page.querySelector(".panel")!;
  expect(check.querySelector("h2")?.textContent).toBe("Nothing will change: Martin Kovac has no account in helpdesk.");
  expect(check.textContent?.trim().replace(/\s+/g, " ")).toMatch(/^Nothing will change: Martin Kovac has no account in helpdesk\.\s*Back$/);
  expect([...check.querySelectorAll("button, a")].map((b) => b.textContent!.trim())).toEqual(["Back"]);
});

test("several reasons why nothing changes stand below the heading", async () => {
  const out = (system: string) => ({ system, left_out: `Martin Kovac has no account in ${system}.`, steps: [] });
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", { report: false, results: [], changes: 0, systems: [out("helpdesk"), out("shop")] });
  await click(page, "Next: check the changes");
  expect(page.querySelector("h2")!.textContent).toBe("Nothing will change");
  for (const system of ["helpdesk", "shop"]) expect(page.textContent).toContain(`Martin Kovac has no account in ${system}.`);
});

test("a list whose things are all left out can still be taken back", async () => {
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", { report: false, results: [], changes: 0,
    systems: [{ system: "helpdesk", stage_title: "Suspend each", steps: [], things: { id: "l", of: 2, counts: [{ state: "left_out", words: "left out", n: 2 }], left_out: 2 } }] });
  await click(page, "Next: check the changes");
  expect(page.querySelector("h2")!.textContent).toBe("Nothing will change");
  expect(page.textContent).toContain("Take all");
  expect(page.textContent).not.toContain("Make the");
});

test.each([[undefined, "can be taken back", "Undo:"], ["The welcome email goes out again.", "Undo: The welcome email goes out again.", "can be taken back"]])(
  "a change incentru can take back, with the integration's own words %j", async (undo_how, said, unsaid) => {
    const page = await open(form({ changes: true, report: false, inputs: [] }), "", { report: false, results: [], changes: 1, summary: "1 change in 1 system",
      systems: [{ system: "helpdesk", steps: [{ id: "s", title: "Suspend", changes: true, on: true, undo: "yes", items: [{ id: "i", state: "planned", preview: { does: "Suspend Ada", undo_how, rows: [] } }] }] }] });
    await click(page, "Next: check the changes");
    expect(page.querySelector(".lines")!.textContent).toContain(said);
    expect(page.querySelector(".lines")!.textContent).not.toContain(unsaid);
  });

test("the finished task leaves out the confirmation reminder", async () => {
  const page = await open(form({ changes: true, report: false, inputs: [] }), "", unlock("locked", "unlocked", false), {
    id: "run", state: "done", systems: [],
  });
  await click(page, "Next: check the changes");
  expect(page.textContent).toContain("Nothing changes until you say yes.");
  await click(page, "Make the change");
  expect(page.querySelector(".panel h2")?.textContent?.trim()).toBe("Done.");
  expect(page.textContent).not.toContain("Nothing changes until you say yes.");
});

test("what is not in the list can be typed", async () => {
  const page = await open(form({}));
  await click(page, "Type it instead");
  await type(page, "in-id", "2002");
  expect(page.querySelector<HTMLButtonElement>("button[type=submit]")!.disabled).toBe(false);
});

test("something that looks and asks nothing answers at once", async () => {
  const page = await open(form({ inputs: [] }));
  expect(page.querySelector(".results")!.textContent).toContain("Mug");
});

test("a change with nothing to choose goes from its form to the check, with rare fields folded", async () => {
  const more = { key: "note", label: "Note", type: "text", required: false, more: true };
  const page = await open(form({ changes: true, report: false, inputs: [more] }));
  expect([...page.querySelectorAll(".steps li")].length).toBe(3);
  expect(page.querySelector("details.more #in-note")).not.toBeNull();
  await click(page, "Next: check the changes");
  expect(asked.some((x) => x.startsWith("POST") && x.endsWith("/preview"))).toBe(true);
});

test("a routine's page starts with what its last run found, each with a link to it", async () => {
  const run = (id: string, found: object[]) => ({ id, routine: "morning-check", name: "Morning check", trigger: "schedule", started: "2026-01-05T08:00:00Z", headline: "Paid orders", state: "found", state_words: "Done", found });
  const orders = { system: "Shop", topic: "orders_not_shipped", says: "Paid orders that haven't shipped in 2 days: 7", count: 7, items: ["Order 1042", "Order 1043"] };
  const left = { system: "Staff", topic: "left_with_access", says: "People who left and still have an account in Staff: 1", count: 1, items: ["[person 1]"] };
  const routine = { name: "Morning check", when: { schedule: { every: "day", at: "08:00" } }, do: [{ tell: { here: true } }], ask_first: true };
  client({ "/api/routines/morning-check": { id: "morning-check", name: "Morning check", on: true, routine, answers: [{ label: "Orders over", value: "500" }], runs: [run("b", [orders, left]), run("a", [orders])] }, "/api/watches": [] });
  app.route = { name: "routine", arg: "morning-check", hash: "#routine/morning-check" };
  const page = await show(Routine);
  expect(page.querySelector("fieldset.editor .panel")!.textContent).toContain("Orders over: 500");
  const [last, older] = [...page.querySelectorAll("ul.runs")].filter((u) => u.querySelector("a.run[href^='#connections']"));
  expect([...last.querySelectorAll("a")].map((a) => [a.getAttribute("href"), a.textContent])).toEqual([
    ["#connections/Shop", "Paid orders that haven't shipped in 2 days: 7Order 1042, Order 1043, and 5 more"],
    ["#people/left", "People who left and still have an account in Staff: 1"],
  ]);
  expect(last.compareDocumentPosition(page.querySelector("fieldset.editor")!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(older.querySelectorAll("details").length).toBe(1);
});

test("the two field suggestions let the user show one and decline the other", async () => {
  const { default: Suggestions } = await import("../src/parts/Suggestions.svelte");
  const posts: unknown[] = [];
  vi.stubGlobal("fetch", async (_path: string, init?: RequestInit) => {
    posts.push(JSON.parse(String(init!.body)));
    return new Response('""');
  });
  const page = await show(Suggestions, { entries: [
    { connection: "helpdesk", field: "status", moment: "added", label: "Status", values: ["open", "pending", "closed"], total: 5 },
    { connection: "helpdesk", field: "c3", moment: "added", check: true },
  ] });
  const [status, c3] = [...page.querySelectorAll("section")].map((s) => s.textContent.replace(/\s+/g, " "));
  expect(status).toContain("helpdesk · Status status");
  expect(status).toContain("It says nothing about a person. It would get: open, pending, closed (5 in all)");
  expect(c3).toContain("sees c3. Check that its values say nothing about a person.");
  expect(c3).not.toContain("It would get");
  for (const word of ["Show", "No thanks"]) {
    [...page.querySelectorAll("button")].find((b) => b.textContent.trim() === word)!.click();
    await vi.waitFor(() => expect(page.querySelectorAll("section")).toHaveLength(word === "Show" ? 1 : 0));
  }
  expect(posts).toEqual([
    { connection: "helpdesk", field: "status", answer: "show" },
    { connection: "helpdesk", field: "c3", answer: "no" },
  ]);
});

test("offers open with the page, only for the asked field, and are left out when they come late", async () => {
  const { offers } = await import("../src/parts/suggestions");
  const three = ["status", "priority", "state"].map((field) => ({ connection: "helpdesk", field, moment: "added" }));
  client({ "/api/suggestions": three });
  expect((await offers("helpdesk")).map((o) => o.field)).toEqual(["status", "priority"]);
  expect((await offers("helpdesk", "state")).map((o) => o.field)).toEqual(["state"]);
  vi.useFakeTimers();
  try {
    vi.stubGlobal("fetch", () => new Promise(() => {}));
    const late = offers("helpdesk");
    await vi.advanceTimersByTimeAsync(1000);
    expect(await late).toEqual([]);
  } finally {
    vi.useRealTimers();
  }
});

test("a privacy link selects the field and the system line follows unsaved edits", async () => {
  const { default: Privacy } = await import("../src/places/Privacy.svelte");
  const { p, visibility } = await import("../src/places/privacy.svelte");
  client({
    "/api/masking": { level: "layout", connections: [{ name: "site" }, { name: "helpdesk" }],
      fields: [{ connection: "helpdesk", field: "status", class: "organisational", rule: "standin", rules: ["real", "standin"] }] },
    "/api/local-model": null, "/api/masking/preview": {}, "/api/suggestions": [],
  });
  app.route = { name: "privacy", arg: "helpdesk:status", hash: "#privacy/helpdesk:status" };
  await show(Privacy);
  expect(p.sel).toBe("helpdesk");
  expect(document.activeElement?.id).toBe("privacy-field-status");
  expect(visibility(p.sel)).toBe("Nothing");
  p.exceptions.push({ field: "status", connection: p.sel, rule: "real" });
  flushSync();
  expect(document.body.textContent).toContain("Nothing but status");
  expect(visibility("site")).toBe("Nothing");
});

test.each(["ai", "routine", "none"])("Activity checks for pending AI changes before saying nothing was requested (%s)", async (kind) => {
  const changes = kind === "none" ? [] : [{ ...example().approvals.changes![0], routine: kind === "routine" ? "daily" : undefined }];
  client({
    "/api/approvals": { changes }, "/api/runs": [], "/api/routine-runs": [],
    "/api/activity": { today: { tools: [] } }, "/api/sessions": { keep_hours: 0 }, "/api/noticed": [],
  });
  app.route = { name: "activity", arg: "ai", hash: "#activity/ai" };
  const page = await show(Activity);
  expect(page.textContent).toContain("Show older");
  expect(page.textContent!.includes("Your AI tools asked for nothing in this time.")).toBe(kind !== "ai");
  expect(!!page.querySelector('.empty a[href="#approvals"]')).toBe(kind === "ai");
});
