// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import App from "../src/App.svelte";
import { choose, local, meant, pages, several, step, together, who, type Hit } from "../src/lib/palette";
import { app, clearCache, go, looking } from "../src/lib/store.svelte";
import { rights } from "../src/lib/target.svelte";
import type { FindItem } from "../src/lib/types";
import { example } from "./example";
import "./pages";

const person = (id: string, title: string, detail = ""): FindItem => ({ kind: "person", id, title, detail, systems: ["Staff"] });
const titles = (q: string, key: string) => local(example(), q).find((g) => g.key === key)?.hits.map((h) => h.title) || [];

test("what is typed finds things to do, tasks, systems, pages and settings", () => {
  expect(titles("leaving", "tasks")).toEqual(["Someone is leaving"]);
  expect(titles("unlock", "do")).toEqual(["Unlock an account"]);
  expect(titles("help", "systems")).toEqual(["Helpdesk"]);
  expect(titles("privacy", "pages")).toEqual(["Privacy"]);
  expect(titles("ai may see", "pages")).toEqual(["Privacy"]);
  expect(titles("language", "pages")).toEqual(["Language"]);
  expect(local(example(), "zzyzx")).toEqual([]);
});

test("people stand after what can be done, things after the systems, and the page with everything is last", () => {
  const found = [
    { key: "ticket", kind: "ticket", label: "Tickets", items: [{ kind: "ticket", id: "1", ref: "r", title: "Help" }] },
    { key: "person", kind: "person", label: "People", items: [person("p", "Helen Moss")] },
  ];
  expect(together(local(example(), "help"), found, "help").map((g) => g.key)).toEqual(["do", "found:person", "tasks", "systems", "found:ticket", "pages", "all"]);
});

test("the keys go round, pass what is off, and the chosen row stays when others come", () => {
  const hits = [{ id: "a" }, { id: "b", off: true }, { id: "c" }] as Hit[];
  expect(step(hits, "a", "ArrowDown")).toBe("c");
  expect(step(hits, "c", "ArrowDown")).toBe("a");
  expect(step(hits, "a", "ArrowUp")).toBe("c");
  expect(step(hits, "c", "Home")).toBe("a");
  expect(step(hits, "a", "End")).toBe("c");
  expect(choose([{ id: "new" }, ...hits] as Hit[], "c")).toBe("c");
  expect(choose(hits, "gone")).toBe("a");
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
  expect(local(example(), "").flatMap((g) => g.hits).map((h) => h.id)).not.toContain("do:pause");
  rights.now = {};
});

// The box itself, over a page.
Element.prototype.scrollIntoView = () => {}; // jsdom has none, nor dialogs
window.scrollTo = () => {};
HTMLDialogElement.prototype.showModal = function () { this.open = true; };
HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new Event("close")); };
let shown: ReturnType<typeof mount> | undefined;
const wait = async (ms: number) => {
  await new Promise((ok) => setTimeout(ok, ms));
  flushSync();
};
const slow = new Map<string, number>();
async function open() {
  const a = example();
  const people: Record<string, FindItem[]> = {
    priya: [person("p1", "Priya Nair", "priya.nair@example.org")], "Priya Nair": [person("p1", "Priya Nair")],
    "Mei Chen": [person("m1", "Mei Chen-Hall"), person("m2", "Mei Chen-Moss")], Nobody: [],
  };
  const answers: Record<string, unknown> = {
    "/api/overview": { ...a.overview, waiting: 2 }, "/api/connections": a.connections, "/api/index": a.index, "/api/tasks": a.tasks, "/api/actions": a.actions, "/api/routines": [],
    "/api/people/p1": { id: "p1", name: "Priya Nair", accounts: [], things: [], maybe: [], noticed: [] }, "/api/runs": [], "/api/activity": a.activity,
  };
  vi.stubGlobal("fetch", async (path: string) => {
    const url = new URL(path, "http://x");
    const q = url.searchParams.get("q");
    if (q !== null) {
      await new Promise((ok) => setTimeout(ok, slow.get(q) || 0));
      const items = people[q] || [];
      return new Response(JSON.stringify({ groups: items.length ? [{ key: "person", kind: "person", label: "People", items }] : [] }));
    }
    const body = answers[url.pathname];
    return body === undefined ? new Response('{"error":"No."}', { status: 500 }) : new Response(JSON.stringify(body));
  });
  location.hash = "#activity";
  app.phase = "in";
  await go();
  shown = mount(App, { target: document.body });
  flushSync();
  await wait(30);
  window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true }));
  await wait(20);
}
const field = () => document.querySelector<HTMLInputElement>("dialog input[role=combobox]")!;
const press = async (key: string, more: object = {}) => {
  field().dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...more }));
  await wait(20);
};
const type = (text: string) => {
  field().value = text;
  field().dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
};
const chosen = () => document.querySelector('dialog [aria-selected="true"]');
afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
  app.phase = "";
  app.box = false;
  app.side = null;
  slow.clear();
  clearCache();
  vi.unstubAllGlobals();
});

test("a person found opens beside the page, whose address stays", async () => {
  await open();
  type("priya");
  await wait(220);
  expect(chosen()?.textContent).toContain("Priya Nair");
  expect(field().getAttribute("aria-activedescendant")).toBe(chosen()!.id);
  await press("Enter");
  expect(document.querySelector("dialog")).toBeNull();
  expect(location.hash).toBe("#activity");
  await vi.waitFor(() => { flushSync(); expect(document.querySelector("aside h2")?.textContent).toBe("Priya Nair"); });
  expect(document.querySelector("h1")?.textContent).toBe("Activity");
  document.querySelector("aside")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
  await wait(20);
  expect(document.querySelector("aside")).toBeNull();
});

test("Ctrl+Enter opens the page itself", async () => {
  await open();
  type("priya");
  await wait(220);
  await press("Enter", { ctrlKey: true });
  expect(location.hash).toBe("#person/p1");
  expect(app.side).toBeNull();
});

test("a late answer changes neither the chosen row nor a newer search", async () => {
  await open();
  slow.set("priya", 120);
  type("priya");
  await wait(170);
  type("leaving");
  await wait(30);
  const was = chosen()!.id;
  await wait(250);
  expect(chosen()!.id).toBe(was);
  expect(document.querySelector("dialog")!.textContent).not.toContain("Priya Nair");
});

test("Enter before the results opens the first one when it comes, unless the person types on", async () => {
  await open();
  type("priya");
  await press("Enter");
  expect(document.querySelector("dialog")).toBeTruthy();
  await wait(220);
  expect(document.querySelector("dialog")).toBeNull();
  expect(app.side).toMatchObject({ kind: "person", id: "p1" });

  app.side = null;
  window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true }));
  await wait(20);
  type("priya");
  await press("Enter");
  type("Nobody");
  await wait(220);
  expect(document.querySelector("dialog")).toBeTruthy();
  expect(app.side).toBeNull();

  // Somebody found for the letters before is not opened for the ones typed now.
  type("priya");
  await wait(220);
  type("Mei Chen");
  await press("Enter", { ctrlKey: true });
  await wait(220);
  expect(document.querySelector("dialog")).toBeNull();
  expect(location.hash).toBe("#person/m1");
});

test("several pasted names are looked for one by one, and lead to what can be done for them", async () => {
  await open();
  const paste = new Event("paste", { bubbles: true, cancelable: true });
  Object.assign(paste, { clipboardData: { getData: () => "Priya Nair\nMei Chen\nNobody" } });
  field().dispatchEvent(paste);
  await wait(60);
  const box = document.querySelector("dialog")!;
  expect(box.textContent).toContain("2 fit: choose who is meant");
  expect(box.textContent).toContain("Not found");
  expect(chosen()?.textContent).toContain("Choose what to do for this person");
  await press("Home");
  await press("Enter");
  expect(box.textContent).toContain("Choose what to do for these 2 people");
  await press("End");
  await press("Enter");
  expect(location.hash).toBe("#people");
  expect(looking.ticked.map((r) => r.id)).toEqual(["p1", "m1"]);
  expect(JSON.stringify({ ...localStorage })).not.toMatch(/Priya|Chen/);
});
