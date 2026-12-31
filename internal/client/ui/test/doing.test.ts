// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount, type Component } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api } from "../src/lib/api";
import { doing, farWords, followDoing, line } from "../src/lib/doing.svelte";
import { app } from "../src/lib/store.svelte";
import type { Doing, Work } from "../src/lib/types";
import DoingLine from "../src/parts/DoingLine.svelte";
import DoingPane from "../src/parts/DoingPane.svelte";
import ErrorBox from "../src/parts/ErrorBox.svelte";
import Wait from "../src/parts/Wait.svelte";

const work = (w: Partial<Work> = {}): Work => ({
  id: "a", kind: "list", system: "Staff directory", what: "Reading the people of Staff directory", who: "incentru",
  asked_by: "incentru", since: "2026-11-24T12:02:00Z", count: 11366, of: "person", stoppable: true, ...w,
});
const view = (v: Partial<Doing> = {}): Doing => ({ revision: "1", now: [], just: [], next: [], ...v });

let shown: Record<string, unknown> | undefined;
const show = (part: Component<any>, props = {}) => {
  shown = mount(part, { target: document.body, props });
  flushSync();
};
const text = () => document.body.textContent!.replace(/\s+/g, " ").trim();

beforeEach(() => {
  document.body.innerHTML = "";
  doing.view = null;
  app.side = null;
});
afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("the line names the work that began last, how far it is and how many more there are", () => {
  expect(line(view({ now: [work({ id: "b", system: "Helpdesk" }), work()] }))).toEqual({ runs: true, what: "Reading Staff directory", far: "11,366 people so far · and 1 more" });
  expect(line(view())).toEqual({ runs: false, what: "Nothing running", far: "" });
  expect(line(view({ read: "2026-11-24T12:02:00Z" })).far).toMatch(/^all read /);
});

test("how far is said with a total when there is one, and not at all before the first", () => {
  expect(farWords(work({ count: 0 }))).toBe("");
  expect(farWords(work({ count: 1 }))).toBe("1 person so far");
  expect(farWords(work({ kind: "task", of: "step", count: 2, total: 5 }))).toBe("step 2 of 5");
});

test("a new number does not change what a screen reader is told", () => {
  doing.view = view({ now: [work()] });
  show(DoingLine);
  const button = document.querySelector("button")!;
  const said = button.getAttribute("aria-label");
  doing.view = view({ now: [work({ count: 12400 })] });
  flushSync();
  expect(text()).toContain("12,400 people so far");
  expect(button.getAttribute("aria-label")).toBe(said);
  expect(document.querySelector("[aria-live],[role=status]")).toBeNull();
  button.click();
  flushSync();
  expect(app.side?.kind).toBe("doing");
  expect(button.getAttribute("aria-expanded")).toBe("true");
});

test("the pane stops what can be stopped", async () => {
  const sent: string[] = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    sent.push(`${init?.method} ${url} ${init?.body}`);
    return new Response("{}", { status: 200 });
  });
  doing.view = view({ now: [work(), work({ id: "t", kind: "task", what: "Doing a task", stoppable: false })] });
  show(DoingPane);
  const stops = [...document.querySelectorAll("button")].filter((b) => b.textContent!.trim() === "Stop");
  expect(stops).toHaveLength(1);
  stops[0].click();
  await vi.waitFor(() => expect(sent).toEqual(['POST /api/doing/stop {"id":"a"}']));
});

test("a wait says nothing for a moment, then what for, and the numbers only to the eyes", () => {
  vi.useFakeTimers();
  doing.view = view({ now: [work({ kind: "test", asked_by: "you", what: "Testing Helpdesk", count: 3, of: undefined })] });
  show(Wait, { what: "Checking that Helpdesk answers", kinds: ["test"] });
  vi.advanceTimersByTime(250);
  flushSync();
  expect(text()).toBe("");
  vi.advanceTimersByTime(100);
  flushSync();
  expect(document.querySelector("[role=status]")!.textContent).toBe("Checking that Helpdesk answers");
  expect(document.querySelector(".wait")!.getAttribute("aria-hidden")).toBe("true");
  expect(document.querySelector(".wait")!.textContent).toContain("Testing Helpdesk");
  expect(document.querySelector(".wait")!.textContent).toContain("3 so far");
});

test("the answers are followed, and forgotten when they stop", async () => {
  vi.useFakeTimers();
  const asked: string[] = [];
  const answers = [new Response(JSON.stringify(view({ now: [work()] }))), new Response("{}", { status: 403 })];
  vi.stubGlobal("fetch", async (url: string) => (asked.push(url), answers.shift() || new Promise(() => {})));
  const stop = followDoing();
  await vi.advanceTimersByTimeAsync(100);
  expect(doing.view?.now).toHaveLength(1);
  await vi.advanceTimersByTimeAsync(500);
  expect(asked).toEqual(["/api/doing", "/api/doing?after=1"]);
  expect(doing.view).toBeNull();
  await vi.advanceTimersByTimeAsync(5000);
  expect(asked).toHaveLength(2);
  stop();
});

test("a problem keeps its technical text under Details", async () => {
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify({ error: "The system did not accept this.", detail: "HTTP 422" }), { status: 502 }));
  const e = await api("GET", "/api/x").catch((x) => x as Error);
  show(ErrorBox, { text: (e as Error).message });
  expect(document.querySelector("details")!.textContent).toContain("HTTP 422");
  expect(document.querySelector("[role=alert]")!.textContent).not.toContain("HTTP 422");
});

test("the same words without a technical text show none from before", async () => {
  const answers = [{ error: "Try again.", detail: "HTTP 503" }, { error: "Try again." }];
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify(answers.shift()), { status: 502 }));
  await api("GET", "/api/x").catch(() => {});
  await api("GET", "/api/x").catch(() => {});
  show(ErrorBox, { text: "Try again." });
  expect(document.querySelector("details")).toBeNull();
});
