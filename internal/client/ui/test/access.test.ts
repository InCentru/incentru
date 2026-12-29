// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { takeGroup, takePicked } from "../src/lib/picked";
import { parse } from "../src/lib/router";
import { app, clearCache, go, keep, looking } from "../src/lib/store.svelte";
import type { AccessRow, AccessView, TaskSummary } from "../src/lib/types";
import Access from "../src/places/Access.svelte";
import { cellFacts, LEAVING, leavingFor, stateWords, unsaidWords } from "../src/places/access";

const website = { system: "Website", account: "c2/9", on: null, admin: false, two_step: null, left: true };
const row: AccessRow = { id: "ab12", name: "Viktor Olsen", email: "viktor.olsen@example.org", left: "missing", words: "Not in Staff", cells: [website] };
const view = (o: Partial<AccessView> = {}): AccessView => ({
  main: { system: "Staff", chosen: false, whole: true },
  systems: [{ system: "Staff", connector: "ldap", people: 12, own: 12 }, { system: "Website", connector: "wordpress", people: 5, own: 5 }, { system: "Shop", connector: "shop", people: 8, own: 0 }],
  filters: [{ key: "left", count: 1, ready: true, known: true }, { key: "admins", count: 2, ready: true, known: true }, { key: "not_in_main", count: 0, ready: false, known: true }, { key: "unused", count: 0, ready: true, known: false }],
  rows: [row], total: 1, everyone: 13, not_said: [{ system: "Website", count: 5, of: 5 }], fine: [], filling: false, ...o,
});
const task = { id: LEAVING, title: "Someone is leaving", systems: ["Staff", "Website"], picks: ["person"] } as unknown as TaskSummary;

let sent: { path: string; body: unknown }[] = [];
function client(answer: AccessView, tasks: TaskSummary[] = [task]) {
  sent = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    sent.push({ path: `${init?.method || "GET"} ${path}`, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return new Response(JSON.stringify(path === "/api/access" ? answer : path === "/api/tasks" ? tasks : {}));
  });
}
const settle = async () => {
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};
let screen: object | undefined;
async function show(hash: string): Promise<HTMLElement> {
  location.hash = hash;
  await go();
  screen = mount(Access, { target: document.body });
  await settle();
  return document.body;
}
afterEach(() => {
  if (screen) unmount(screen);
  screen = undefined;
  clearCache();
  vi.unstubAllGlobals();
});

test("an address of the table names a filter and nothing else", () => {
  expect(parse("#people/admins")).toEqual({ name: "people", arg: "admins", hash: "#people/admins" });
  expect(parse("#people/Viktor%20Olsen")).toEqual({ name: "people", arg: null, hash: "#people" });
});

test("what a system does not say is never a no", () => {
  expect(stateWords(website)).toBe("On or off: not known");
  expect(cellFacts({ ...website, admin: null })).toEqual(["Not known: administrator, second step, last sign-in"]);
  expect(cellFacts({ ...website, admin: true, admin_by: "administrators", two_step: false, last_sign_in: "2026-01-05T08:00:00Z" })[0])
    .toBe("Administrator, through administrators");
  expect(cellFacts({ ...website, two_step: false })).toContain("No second step");
  const unsaid = ["on", "two_step", "last_sign_in"];
  expect(stateWords(website, unsaid)).toBe("Has an account");
  expect(cellFacts(website, unsaid)).toEqual([]);
  expect(cellFacts({ ...website, admin: null }, unsaid)).toEqual(["Not known: administrator"]);
  expect(cellFacts({ ...website, admin: null }, [...unsaid, "other_admins"])).toEqual([]);
  expect(unsaidWords(["other_admins", "two_step"])).toBe("who else is an administrator, second step");
});

test("someone who left goes to the task that takes their access away", async () => {
  client(view());
  keep({ tasks: [task] });
  const page = await show("#people/left");
  expect(sent.find((s) => s.path === "POST /api/access")?.body).toMatchObject({ filter: "left", text: "" });
  expect(page.textContent).toContain("Not in Staff");
  expect(page.textContent).toContain("On or off: not known for 5 of 5 accounts in Website.");
  expect(page.textContent).toContain("Not signed in for 90 days · not known");
  const heads = () => [...page.querySelectorAll("thead th")].map((h) => h.textContent);
  expect(heads()).toEqual(["Person", "Staff", "Website"]);
  looking.outside = true;
  await settle();
  expect(heads()).toContain("Shop");
  [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Someone is leaving")!.click();
  expect(location.hash).toBe("#task/recipe%3Asomeone_leaving");
  expect(takePicked(LEAVING)).toMatchObject({ kind: "person", id: "ab12", title: "Viktor Olsen" });
});

test("what a system says of no account is told once, and a filter leads to taking away what it found", async () => {
  const mia: AccessRow = { id: "cd34", name: "Mia Berg", email: "mia.berg@example.org", cells: [
    { system: "Staff", account: "c1/4", on: true, admin: false, two_step: true, last_sign_in: "2026-12-20T08:00:00Z" },
    { system: "Website", account: "c2/7", on: null, admin: true, two_step: null, found: true },
  ] } as AccessRow;
  const systems = view().systems.map((s) => (s.system === "Website" ? { ...s, unsaid: ["on", "two_step", "last_sign_in"] } : s));
  client(view({ systems, rows: [mia, { ...mia, id: "ef56" }], total: 2 }));
  keep({ tasks: [task] });
  const page = await show("#people/off_elsewhere");
  expect(page.textContent!.split("Website doesn't say: whether an account is on, second step, last sign-in").length).toBe(2);
  expect(page.textContent).not.toContain("ot known for 5 of 5");
  expect(page.textContent).not.toContain("Not known:");
  [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Take access away")!.click();
  expect(location.hash).toBe("#task/recipe%3Asomeone_leaving");
  expect(takeGroup(LEAVING)).toEqual([{ item: { kind: "person", id: "cd34", title: "Mia Berg", detail: "mia.berg@example.org", accounts: ["c2/7"] }, systems: ["Website"] }]);
});

test("an account can be fine as it is, and the search stays out of the address", async () => {
  client(view());
  const page = await show("#people/left");
  [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === "This is fine")!.click();
  await settle();
  expect(sent).toContainEqual({ path: "POST /api/access/fine", body: { account: "c2/9", reason: "missing", fine: true } });
  looking.text = "viktor";
  await settle();
  expect(sent.at(-1)).toMatchObject({ path: "POST /api/access", body: { text: "viktor" } });
  expect(sent.some((s) => s.path.includes("viktor")) || app.route.hash.includes("viktor")).toBe(false);
});

test("the people ticked go to one task, however the list is searched", async () => {
  const other: AccessRow = { ...row, id: "cd34", name: "Mia Berg", email: "mia.berg@example.org" };
  client(view({ rows: [row, other], total: 2 }), [{ ...task, many: "person" }, { ...task, id: "task:Website:one", title: "For one" }]);
  const page = await show("#people");
  const box = (name: string) => page.querySelector<HTMLInputElement>(`input[aria-label="Choose ${name}"]`)!;
  box("Viktor Olsen").click();
  looking.text = "mia";
  await settle();
  box("Mia Berg").click();
  flushSync();
  const bar = page.querySelector<HTMLElement>(".bar[role=region]")!;
  expect(bar.textContent).toContain("2 people chosen");
  expect(bar.textContent).not.toContain("For one");
  [...bar.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Someone is leaving")!.click();
  expect(takeGroup(LEAVING).map((p) => p.item.id)).toEqual(["ab12", "cd34"]);
});

test("without a main list of people the page asks for it", async () => {
  client(view({ main: null, rows: [], total: 0 }));
  const page = await show("#people");
  expect(page.textContent).toContain("Which system is your main list of people?");
  const pick = page.querySelector<HTMLSelectElement>("article select")!;
  pick.value = "Staff";
  pick.dispatchEvent(new Event("change", { bubbles: true }));
  await settle();
  expect(sent).toContainEqual({ path: "PUT /api/access/main", body: { system: "Staff" } });
});

test("Home goes straight to the task only when one person left", async () => {
  client(view());
  expect(await leavingFor([task])).toBe("#task/recipe%3Asomeone_leaving");
  client(view({ total: 2 }));
  expect(await leavingFor([task])).toBe("");
  client(view());
  expect(await leavingFor([])).toBe("");
});

test("without a main list, nobody found is not said to be nobody", async () => {
  client(view({ main: null, rows: [], total: 0 }));
  const page = await show("#people/left");
  expect(page.textContent).toContain("incentru can't tell yet");
  expect(page.textContent).not.toContain("Nobody who left still has access");
});

test("an empty list still says which systems cannot report last sign-in", async () => {
  const systems = view().systems.map((s) => s.system === "Website" ? { ...s, unsaid: ["last_sign_in"] } : s);
  client(view({ systems, rows: [], total: 0 }));
  const page = await show("#people/unused");
  expect(page.textContent).toContain("Nobody here.");
  expect(page.textContent).toContain("Website doesn't say: last sign-in");
});
