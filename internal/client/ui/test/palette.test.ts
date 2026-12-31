// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import App from "../src/App.svelte";
import { belongs, local, marked, meant, offWords, pages, several, step, who } from "../src/lib/palette";
import { app, clearCache, finding, go, looking } from "../src/lib/store.svelte";
import { rights } from "../src/lib/target.svelte";
import type { FindItem } from "../src/lib/types";
import { example } from "./example";
import "./pages";

const person = (id: string, title: string, detail = ""): FindItem => ({ kind: "person", id, title, detail, systems: ["Staff"] });
const titles = (q: string, of: "does" | "goes") => local(example(), q)[of].map((h) => h.title);

test("what is typed finds things to do, tasks, systems, pages and settings", () => {
  expect(titles("leaving", "does")).toEqual(["Someone is leaving"]);
  expect(titles("unlock", "does")).toEqual(["Unlock an account"]);
  expect(titles("help", "goes")).toContain("Helpdesk");
  expect(titles("privacy", "goes")).toEqual(["Privacy"]);
  expect(titles("ai may see", "goes")).toEqual(["Privacy"]);
  expect(titles("language", "goes")).toEqual(["Language"]);
  expect(local(example(), "zzyzx")).toEqual({ does: [], goes: [] });
});

test("no title is offered twice", () => {
  for (const q of ["task", "a", "set", "sys"]) {
    const all = titles(q, "goes").map((x) => x.toLowerCase());
    expect(new Set(all).size, q).toBe(all.length);
  }
});

test("the keys go round", () => {
  const ids = ["a", "b", "c"];
  expect(step(ids, "a", "ArrowDown")).toBe("b");
  expect(step(ids, "c", "ArrowDown")).toBe("a");
  expect(step(ids, "a", "ArrowUp")).toBe("c");
  expect(step(ids, "c", "Home")).toBe("a");
  expect(step(ids, "a", "End")).toBe("c");
  expect(step([], "a", "End")).toBe("");
});

test("a row says what was typed, where the person belongs and whether their accounts are off", () => {
  expect(marked("Priya Nair-Moss", "pri moss")).toEqual([{ text: "Pri", hit: true }, { text: "ya ", hit: false }, { text: "Nair-", hit: false }, { text: "Moss", hit: true }]);
  const facts = ["Finance", "Leeds", "Analyst"].map((value) => ({ label: "", value }));
  expect(belongs({ ...person("p", "Priya Nair"), about: facts } as FindItem)).toEqual(["Finance, Leeds", "Analyst"]);
  expect(belongs(person("p", "Priya Nair"))).toEqual(["Staff", ""]);
  expect(offWords({ ...person("p", "Priya Nair"), systems: ["Staff", "Chat"], off: ["Chat"] })).toBe("Turned off in Chat");
  expect(offWords({ ...person("p", "Priya Nair"), off: ["Staff"] })).toBe("Turned off");
  expect(offWords(person("p", "Priya Nair"))).toBe("");
});

test("several pasted names are parted by lines, cells, semicolons and plain commas", () => {
  const two = ["Priya Nair", "Mei Chen"];
  for (const text of ["Priya Nair\nMei Chen\n", "Priya Nair\r\nMei Chen", "Priya Nair\tMei Chen", "Priya Nair; Mei Chen;", "Priya Nair, Mei Chen", "Priya Nair\nMei Chen\npriya nair"]) {
    expect(several(text), JSON.stringify(text)).toEqual(two);
  }
  expect(several("Nair, Priya")).toEqual([]);
  expect(several("Nair, Priya\nChen, Mei")).toEqual(["Nair, Priya", "Chen, Mei"]);
  expect(several("priya@example.org, mei@example.org")).toEqual(["priya@example.org", "mei@example.org"]);
  expect(several("Priya Nair")).toEqual([]);
});

test("a name is one person's only when nobody else fits as well", () => {
  const all = [person("1", "Mei Chen"), person("2", "Mei Chen-Hall")];
  expect(who("mei chen", all)).toMatchObject({ state: "one", chosen: "1" });
  expect(who("Mei", all)).toMatchObject({ state: "many" });
  expect(who("Mei", [])).toMatchObject({ state: "none" });
  expect(meant([who("mei chen", all), who("Mei Chen", all), who("Mei", all)]).map((r) => r.id)).toEqual(["1"]);
});

test("pages the person may not open are not offered", () => {
  const all = () => pages().map((h) => h.href);
  expect(all()).toContain("#privacy");
  rights.now = { rules: true, named: true };
  expect(all()).not.toContain("#privacy");
  expect(all()).toContain("#tasks");
  expect(local(example(), "pause").does.map((h) => h.id)).not.toContain("do:pause");
  rights.now = {};
});

// Find itself, over a page.
Element.prototype.scrollIntoView = () => {}; // jsdom has none, nor dialogs
window.scrollTo = () => {};
HTMLDialogElement.prototype.showModal = function () { this.open = true; };
HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new Event("close")); };
let shown: ReturnType<typeof mount> | undefined;
const moved = () => void go();
const wait = async (ms: number) => {
  await new Promise((ok) => setTimeout(ok, ms));
  flushSync();
};
const slow = new Map<string, number>();
const leeds = {
  groups: [{ key: "person", kind: "person", label: "People", items: [person("p1", "Priya Nair"), person("m1", "Mei Chen")], more: 498 }], rows: [person("p1", "Priya Nair")], total: 500,
  conditions: [{ what: "fact", label: "Site", value: "Leeds", from: "leeds", without: "" }], narrow: [{ what: "fact", label: "Department", value: "Finance", count: 40, query: "leeds finance" }],
};
const calls: string[] = [];
let answers: Record<string, unknown> = {};
async function open(more: Record<string, unknown> = {}) {
  const a = example();
  const people: Record<string, FindItem[]> = {
    priya: [person("p1", "Priya Nair", "priya.nair@example.org")], "Priya Nair": [person("p1", "Priya Nair")],
    "Mei Chen": [person("m1", "Mei Chen-Hall"), person("m2", "Mei Chen-Moss")], Nobody: [],
  };
  calls.length = 0;
  answers = {
    "/api/overview": { ...a.overview, waiting: 2 }, "/api/connections": a.connections, "/api/index": a.index, "/api/tasks": a.tasks, "/api/actions": a.actions, "/api/routines": [],
    "/api/people/p1": { id: "p1", name: "Priya Nair", accounts: [], things: [], maybe: [], noticed: [] }, "/api/runs": [], "/api/activity": a.activity, ...more,
  };
  vi.stubGlobal("fetch", async (path: string, o?: RequestInit) => {
    calls.push(`${o?.method || "GET"} ${path}`);
    const url = new URL(path, "http://x");
    const q = url.searchParams.get("q");
    if (q !== null) {
      await new Promise((ok) => setTimeout(ok, slow.get(q) || 0));
      const items = people[q] || [];
      if (q === "leeds") return new Response(JSON.stringify(leeds));
      return new Response(JSON.stringify({ total: items.length, rows: items, groups: items.length ? [{ key: "person", kind: "person", label: "People", items }] : [] }));
    }
    const body = answers[url.pathname];
    return body === undefined ? new Response('{"error":"No."}', { status: 500 }) : new Response(JSON.stringify(body));
  });
  location.hash = "#activity";
  app.phase = "in";
  await go();
  window.addEventListener("hashchange", moved);
  shown = mount(App, { target: document.body });
  flushSync();
  await wait(30);
  window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true }));
  await vi.waitFor(() => { flushSync(); expect(field()).toBeTruthy(); }, 5000);
  await wait(20);
}
const field = () => document.querySelector<HTMLInputElement>("#find")!;
const press = async (key: string, more: object = {}) => {
  field().dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...more }));
  await wait(20);
};
const type = (text: string) => {
  field().value = text;
  field().dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
};
const chosen = () => document.querySelector('#found [aria-selected="true"]');
afterEach(() => {
  window.removeEventListener("hashchange", moved);
  if (shown) unmount(shown);
  shown = undefined;
  app.phase = "";
  app.over = false;
  finding.clear();
  app.side = null;
  slow.clear();
  clearCache();
  vi.unstubAllGlobals();
});

const esc = async () => { await press("Escape"); await wait(60); };
const heading = () => [...document.querySelectorAll("h1")].filter((h) => !h.closest("[hidden]")).map((h) => h.textContent);
const button = (text: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.replace(/\s+/g, " ").trim() === text)!;

test("Find lies over the page, and Escape goes back to it as it was", async () => {
  await open();
  expect(location.hash).toBe("#find");
  expect(document.activeElement).toBe(field());
  expect(heading()).toEqual(["Find"]);
  await esc();
  expect(location.hash).toBe("#activity");
  expect(field()).toBeNull();
  expect(heading()).toEqual(["Activity"]);
});

test("the window's title is Find's while it is open, whatever the page under it says", async () => {
  await open();
  expect(document.title).toContain("Find · incentru");
  app.title = "A page that came late";
  flushSync();
  expect(document.title).toContain("Find · incentru");
  await esc();
  expect(document.title).toContain("A page that came late · incentru");
});

test("people are said to share a name only when all of them are in the list", async () => {
  await open();
  finding.all = { ...finding.all, filling: false, total: 3, conditions: [{ what: "name", label: "", value: "mei", from: "mei", without: "" }],
    groups: [{ key: "person", kind: "person", label: "People", items: [person("m1", "Mei Chen"), person("m2", "Mei Chen")], more: 1 }] };
  finding.rows = finding.all.groups![0].items;
  finding.text = finding.asked = "mei";
  flushSync();
  expect(document.body.textContent).not.toContain("have this name");
  finding.rows = [...finding.rows, person("m3", "Mei Chen")];
  flushSync();
  expect(document.body.textContent).toContain("3 people have this name");
});

test("the chosen person stands beside the list, and Enter opens their page", async () => {
  await open();
  type("priya");
  await wait(400);
  expect(chosen()?.textContent).toContain("Priya Nair");
  expect(field().getAttribute("aria-activedescendant")).toBe(chosen()!.id);
  expect(document.querySelector("aside.chosen h2")?.textContent).toBe("Priya Nair");
  expect(calls.some((c) => c.startsWith("GET /api/people/p1?") && c.includes("peek"))).toBe(true);
  await press("Enter");
  expect(location.hash).toBe("#person/p1");
});

test("what was understood can be taken out, and what narrows it is one press", async () => {
  await open();
  type("leeds");
  await wait(150);
  expect(document.querySelector(".count")!.textContent).toBe("500 people");
  await wait(700);
  expect(document.querySelector("[role=status]")!.textContent).toBe("500 people");
  document.querySelector<HTMLButtonElement>(".narrow button")!.click();
  await wait(20);
  expect(field().value).toBe("leeds finance");
  type("leeds");
  await wait(150);
  document.querySelector<HTMLButtonElement>('[aria-label="Take out Leeds"]')!.click();
  await wait(20);
  expect(field().value).toBe("");
  expect(document.activeElement).toBe(field());
});

test("people ticked with the keyboard are handed on together", async () => {
  await open();
  type("leeds");
  await wait(150);
  await press("Enter", { ctrlKey: true });
  await press("ArrowDown");
  await press("Enter", { ctrlKey: true });
  expect(document.querySelector(".main .foot")!.textContent).toContain("2 people chosen");
  button("Do something for them").click();
  await wait(20);
  expect(location.hash).toBe("#people");
  expect(looking.ticked.map((r) => r.id)).toEqual(["p1", "m1"]);
});

test("before anything is typed, what is in the systems and the requests lead to a search", async () => {
  await open({ "/api/find/start": {
    systems: [{ system: "Staff", read: "2026-01-02T14:02:00Z", kinds: [{ kind: "person", label: "People", count: 31870, query: "people in staff" }] }],
    looks: [{ system: "Staff", keys: ["off"], label: "Turned off, still in a group", count: 3, query: "turned off" }], opened: [person("p1", "Priya Nair")], requests: ["contractors in finance"],
  } });
  await vi.waitFor(() => { flushSync(); expect(button("31,870 people")).toBeTruthy(); });
  expect(document.querySelector("aside.help a")!.getAttribute("href")).toBe("#person/p1");
  button("contractors in finance").click();
  await wait(20);
  expect(field().value).toBe("contractors in finance");
  button("Clear").click();
  await wait(20);
  button("31,870 people").click();
  await wait(20);
  expect(field().value).toBe("people in staff");
});

test("a name no list has is asked for in the systems, and typing on stops that", async () => {
  const step = (more: object) => ({ id: "a1", query: "Nobody", done: false, revision: "1", found: 0, new: 0, systems: [{ system: "Staff", connector: "x", state: "asking", what: "Asking Staff", found: 0, new: 0 }], ...more });
  await open({ "/api/find/ask": step({}), "/api/find/ask/a1": step({ revision: "2" }), "/api/find/ask/a1/stop": {} });
  const real = fetch;
  vi.stubGlobal("fetch", async (path: string, o?: RequestInit) => {
    if (path.startsWith("/api/find?")) return new Response(JSON.stringify({ groups: [], total: 0, lists: [{ system: "Staff", read: "2026-01-02T14:02:00Z" }] }));
    if (path.includes("after=")) await new Promise((ok) => setTimeout(ok, 200));
    return real(path, o);
  });
  type("Nobody");
  await wait(300);
  expect(document.querySelector(".none")!.textContent).toContain("Looked through the list on this computer");
  expect(calls.some((c) => c.startsWith("POST /api/find/ask"))).toBe(false);
  await vi.waitFor(() => { flushSync(); expect(document.querySelector(".none")!.textContent).toContain("Asking Staff"); }, 3000);
  type("Nobody e");
  await wait(20);
  expect(calls).toContain("POST /api/find/ask/a1/stop");
});

test("a late answer does not change a newer search", async () => {
  await open();
  slow.set("priya", 120);
  type("priya");
  await wait(100);
  type("leaving");
  await wait(120);
  const was = chosen()!.id;
  await wait(250);
  expect(chosen()!.id).toBe(was);
  expect(document.querySelector("#found")!.textContent).not.toContain("Priya Nair");
});

test("Enter before the results opens the first one when it comes, unless the person types on", async () => {
  await open();
  type("priya");
  await press("Enter");
  expect(location.hash).toBe("#find");
  type("Nobody");
  await wait(200);
  expect(location.hash).toBe("#find");
  // Somebody found for the letters before is not opened for the ones typed now.
  type("priya");
  await wait(200);
  type("Mei Chen");
  await press("Enter");
  await wait(200);
  expect(location.hash).toBe("#person/m1");
});

test("several pasted names are looked for one by one, and lead to what can be done for them", async () => {
  await open();
  const paste = new Event("paste", { bubbles: true, cancelable: true });
  Object.assign(paste, { clipboardData: { getData: () => "Priya Nair\nMei Chen\nNobody" } });
  field().dispatchEvent(paste);
  await wait(60);
  const page = document.querySelector(".body")!;
  expect(page.textContent).toContain("2 fit: choose who is meant");
  expect(page.textContent).toContain("Not found");
  expect(button("Choose what to do for this person")).toBeTruthy();
  page.querySelector<HTMLInputElement>("input[type=radio]")!.click();
  await wait(20);
  button("Choose what to do for these 2 people").click();
  await wait(20);
  expect(location.hash).toBe("#people");
  expect(looking.ticked.map((r) => r.id)).toEqual(["p1", "m1"]);
  expect(JSON.stringify({ ...localStorage })).not.toMatch(/Priya|Chen/);
});
