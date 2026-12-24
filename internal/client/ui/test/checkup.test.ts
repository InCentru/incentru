// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { go } from "../src/lib/store.svelte";
import type { CheckUpFinding, CheckUpSummary, CheckUpView } from "../src/lib/types";
import CheckUp from "../src/places/CheckUp.svelte";
import { asksCheckUp, newCheckUp, rows, toStart } from "../src/places/checkup";
import { homeView } from "../src/places/home";
import { example } from "./example";

const summary = (id: string, o: Partial<CheckUpSummary> = {}): CheckUpSummary => ({ id, website: true, made: "2026-10-05T08:30:00Z", fix_now: 1, worth_doing: 0, fine: 1, words: "1 thing to fix now", ...o });
const finding = (key: string, o: Partial<CheckUpFinding> = {}): CheckUpFinding => ({ key, title: key, items: [], count: 0, ...o });
const links = Array.from({ length: 7 }, (_, i) => ({ title: `https://example.org/${i}`, url: `https://example.org/${i}`, found_on: "https://example.org/" }));
const done: CheckUpView = {
  ...summary("a1", { address: "example.org", change: "1 fixed" }), state: "done", pages: 12, fixed: ["The certificate"], skipped: ["Could not check mail."], earlier: [],
  groups: [
    { key: "fix_now", title: "Fix now", findings: [finding("7 links lead nowhere", { means: "Visitors get an error page.", do: "Correct each link.", who: "You", items: links, count: 7, new: true })] },
    { key: "worth_doing", title: "Worth doing", findings: [] },
    { key: "fine", title: "Fine", findings: [finding("The certificate is valid")] },
  ],
};

let sent: string[] = [];
let screen: object | undefined;
const settle = async () => {
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};
async function show(arg: string, answers: Record<string, unknown>): Promise<HTMLElement> {
  sent = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const asked = `${init?.method || "GET"} ${path}`;
    sent.push([asked, init?.body].filter(Boolean).join(" "));
    return new Response(JSON.stringify(answers[asked] ?? []));
  });
  location.hash = arg;
  await go();
  screen = mount(CheckUp, { target: document.body });
  await settle();
  return document.body;
}
afterEach(() => {
  if (screen) unmount(screen);
  screen = undefined;
  vi.unstubAllGlobals();
});

test("the page shows the groups with something in them, and folds long lists", async () => {
  const page = await show("#checkup/a1", { "GET /api/check-ups/a1": done });
  expect([...page.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Fix now1", "Fine1"]);
  expect(page.querySelectorAll(".items li")).toHaveLength(5);
  [...page.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Show all 7")!.click();
  flushSync();
  expect(page.querySelectorAll(".items li")).toHaveLength(7);
  for (const words of ["1 thing to fix now", "Since the last check-up: 1 fixed", "Could not check mail.", "Add this website", "Save as a PDF"]) expect(page.textContent).toContain(words);
});

test("a system's address starts its check-up", async () => {
  expect(toStart("new:shop")).toBe("shop");
  expect(toStart("a1")).toBe("");
  await show(newCheckUp("website"), { "POST /api/check-ups": { id: "b2" } });
  expect(sent).toContain('POST /api/check-ups {"system":"website"}');
  expect(location.hash).toBe("#checkup/b2");
});

test("websites come first, and those checked by address are apart", () => {
  const got = rows([{ name: "Staff", connector: "directory" }, { name: "website", connector: "website" }],
    [summary("1", { system: "website" }), summary("2", { address: "example.org" })], "website");
  expect(got.systems.map((s) => [s.name, s.last?.id])).toEqual([["website", "1"], ["Staff", undefined]]);
  expect(got.others.map((c) => c.id)).toEqual(["2"]);
});

test("Find offers the check-up for what it tells", () => {
  expect(["checkup", "Check-up", "seo", "secur"].map(asksCheckUp)).toEqual([true, true, true, true]);
  expect(["", "se", "anna"].map(asksCheckUp)).toEqual([false, false, false]);
});

test("a routine's check-up opens from Home", () => {
  const found = { system: "website", topic: "", says: "website: 2 fixed, 1 new", count: 1, check_up: "a1" };
  const run = { id: "r", routine: "check-up", name: "Check-up", trigger: "schedule", started: "2026-01-05T08:30:00Z", state: "found", found: [found] };
  const need = homeView({ ...example(), findings: [run as never] }, new Date(2026, 0, 5, 9)).needs.find((n) => n.key === "routine:r");
  expect(need?.button).toEqual({ label: "Open the check-up", href: "#checkup/a1" });
});
