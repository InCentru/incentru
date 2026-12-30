// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { takeGroup } from "../src/lib/picked";
import { toModel, toRoutine } from "../src/lib/routine";
import { go } from "../src/lib/store.svelte";
import type { ReviewView } from "../src/lib/types";
import { LEAVING } from "../src/places/access";
import { changes } from "../src/places/changes";
import { byPerson } from "../src/places/tasks";
import Review from "../src/places/Review.svelte";

const cell = (system: string, account: string) => ({ system, account, on: true, admin: false, two_step: null });
const view = (o: Partial<ReviewView> = {}): ReviewView => ({
  id: "abcdefgh", made: "2026-10-01T09:00:00Z", systems: [], main: "Staff", people: 2, accounts: 3, keep: 0, remove: 0, whole: true, not_said: [],
  rows: [
    { id: "ab12", name: "Viktor Olsen", cells: [cell("Staff", "c1/1"), cell("Website", "c2/9")] },
    { id: "cd34", name: "Mia Berg", cells: [cell("Staff", "c1/2")] },
  ],
  total: 2, rounds: [], rounds_total: 0, by_hand: [], hand_total: 0, hand_left: 0, taken: 0, ...o,
});

let sent: { path: string; body: any }[] = [];
let screen: object | undefined;
const settle = async () => {
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};
async function show(answer: ReviewView): Promise<HTMLElement> {
  sent = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    sent.push({ path: `${init?.method || "GET"} ${path}`, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return new Response(JSON.stringify(path === "/api/access/reviews/abcdefgh" ? answer : {}));
  });
  location.hash = "#review/abcdefgh";
  await go();
  screen = mount(Review, { target: document.body });
  await settle();
  return document.body;
}
const button = (page: HTMLElement, words: string) => [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === words)!;
afterEach(() => {
  if (screen) unmount(screen);
  screen = undefined;
  vi.unstubAllGlobals();
});

test("a review ends only when every account has an answer", async () => {
  const page = await show(view());
  expect(button(page, "Finish").disabled).toBe(true);
  const website = page.querySelector<HTMLElement>('[aria-label="Viktor Olsen · Website"]')!;
  button(website, "Remove").click();
  await settle();
  expect(sent.at(-1)).toEqual({ path: "PUT /api/access/reviews/abcdefgh/marks", body: { marks: { "c2/9": "remove" } } });
  // Keeping the rest leaves the answer given.
  button(page, "Keep all shown without an answer").click();
  await settle();
  expect(sent.at(-1)!.body).toEqual({ marks: { "c1/1": "keep", "c1/2": "keep" } });
  expect(page.textContent).toContain("Keep · 2");
  expect(page.textContent).toContain("Remove · 1");
  button(page, "Finish").click();
  await settle();
  expect(sent.some((s) => s.path === "POST /api/access/reviews/abcdefgh/finish")).toBe(true);
});

test("what is to be removed goes to one task, only in the systems marked", async () => {
  const page = await show(view({
    finished: "2026-10-02T09:00:00Z", keep: 1, remove: 2,
    rounds: [[{ id: "ab12", name: "Viktor Olsen", systems: ["Website"], accounts: ["c2/9"] }]], rounds_total: 1, hand_total: 1, hand_left: 1,
    by_hand: [{ account: "c3/4", system: "Shop", name: "Viktor Olsen", done: false }],
  }));
  expect(page.textContent).toContain("Do this by hand");
  button(page, "Take access away from 1 person").click();
  expect(location.hash).toBe("#task/recipe%3Asomeone_leaving");
  expect(takeGroup(LEAVING)).toMatchObject([{ item: { id: "ab12", kind: "person", accounts: ["c2/9"] }, systems: ["Website"] }]);
});

test("a long finished review shows its first rounds and a page of what is done by hand", async () => {
  const hand = (n: number) => ({ account: `c3/${n}`, system: "Shop", name: `Person ${n}`, done: false });
  const answer = view({
    finished: "2026-10-02T09:00:00Z", remove: 300,
    rounds: [[{ id: "ab12", name: "Viktor Olsen", systems: ["Website"], accounts: ["c2/9"] }]], rounds_total: 12,
    by_hand: [hand(1), hand(2)], hand_total: 3, hand_left: 3,
  });
  const page = await show(answer);
  expect(page.textContent).toContain("this is done in 12 rounds");
  expect(page.textContent).toContain("The next rounds show here once these are done.");
  expect(page.textContent).toContain("Showing 2 of 3");
  answer.by_hand = [hand(3)];
  button(page, "Show more").click();
  await settle();
  expect(sent.at(-1)!.body).toMatchObject({ hand_offset: 2 });
  const boxes = () => [...page.querySelectorAll<HTMLInputElement>(".hand input")];
  expect(boxes().length).toBe(3);
  // Ticking one leaves the others where they are.
  boxes()[2].click();
  await settle();
  expect(sent.at(-1)).toEqual({ path: "PUT /api/access/reviews/abcdefgh/hand", body: { account: "c3/3", done: true } });
  expect(boxes().map((b) => b.checked)).toEqual([false, false, true]);
  expect(page.textContent).toContain("1 done");
  // One that could not be saved is not ticked.
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify({ error: "no" }), { status: 500 }));
  boxes()[0].click();
  await settle();
  expect(boxes().map((b) => b.checked)).toEqual([false, false, true]);
});

test("the changes of a task for several people are shown by person", () => {
  const system = (n: number, name: string) => ({
    system: "Website", for: { n, name }, steps: [{ id: `Website@${n}/off`, title: "Turn off", changes: true, on: true, later: true, items: [] }],
  });
  const groups = byPerson([system(1, "Viktor Olsen"), system(2, "Mia Berg")] as never);
  expect(groups.map((g) => [g.name, changes(g.systems).length])).toEqual([["Viktor Olsen", 1], ["Mia Berg", 1]]);
  expect(byPerson([{ system: "Website", steps: [] }] as never)).toMatchObject([{ n: 0, name: "" }]);
});

test("a quarterly routine keeps its day in the editor", () => {
  const r = { name: "Access review", when: { schedule: { every: "quarter", day: 1, at: "09:00" } }, do: [{ review: {} }], ask_first: true };
  expect(toRoutine(toModel(r))).toEqual(r);
});
