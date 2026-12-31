// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { type ComparedLine, type ComparedValue, type CompareView, lineTitle, lineWords, matches, systemWords } from "../src/lib/compare";
import { takeFilled } from "../src/lib/picked";
import type { FindItem } from "../src/lib/types";
import Differences from "../src/parts/Differences.svelte";

let drawn: object | undefined;
afterEach(() => {
  if (drawn) unmount(drawn);
  drawn = undefined;
  vi.unstubAllGlobals();
});

const at = (system: string, state: ComparedValue["state"], text = ""): ComparedValue => ({ side: system, system, state, text, label: "Department", fact: "Department" });
const line = (more: Partial<ComparedLine>): ComparedLine => ({ detail: "department", label: "Department", state: "different", values: [], ...more });
const department = line({ values: [at("staff-directory", "known", "Sales"), at("office-suite", "known", "Marketing")] });
const group = line({ detail: "group:1", label: "Sales", group: true, state: "only_in", values: [at("staff-directory", "in", "Sales"), at("office-suite", "out", "Sales"), at("chat", "not_known", "Sales"), at("shop", "no_group")] });

test("a line says what each system has, and what is not known of it", () => {
  expect(lineWords(department)).toBe("Sales in staff-directory, Marketing in office-suite");
  expect(lineWords(line({ values: [...department.values, at("chat", "known", "Sales"), at("shop", "empty"), at("wiki", "not_known")] })))
    .toBe("Sales in staff-directory and chat; Marketing in office-suite; empty in shop; not known in wiki");
  expect(lineTitle(group)).toBe("Group Sales");
  expect(lineWords(group)).toBe("in staff-directory, not in office-suite, not known in chat");
});

test("a list that was not read whole never says that somebody is missing", () => {
  const system = { system: "chat", connector: "chat", on: null };
  expect(systemWords({ ...system, found: "not_found" }, true)).toBe("Not found");
  expect(systemWords({ ...system, found: "not_known" }, true)).toContain("Not known");
  expect(systemWords({ ...system, found: "found", on: false }, true)).toBe("Found here · turned off · last change not known");
});

test("the page folds what is the same and takes an answer about what differs", async () => {
  const view: CompareView = {
    kind: "person", several: true, alone: [], said: [],
    systems: [{ side: "a", system: "staff-directory", connector: "ldap", found: "found", on: true }, { side: "b", system: "office-suite", connector: "scim", found: "found", on: true, synced_from: "HR" }],
    lines: [line({ detail: "name", label: "Name", state: "same", values: [at("staff-directory", "known", "Felix"), at("office-suite", "known", "Felix")] }), department, group],
  };
  const sent: unknown[] = [];
  vi.stubGlobal("fetch", async (_: string, init?: RequestInit) => {
    if (init?.method !== "POST") return new Response(JSON.stringify(view));
    sent.push(JSON.parse(String(init.body)));
    return new Response(JSON.stringify({ ...view, lines: [], said: [{ id: "x", text: "The same." }] }));
  });
  drawn = mount(Differences, { target: document.body, props: { person: "p1" } });
  await vi.waitFor(() => { flushSync(); expect(document.querySelector(".lines")).not.toBeNull(); });
  const lines = [...document.querySelectorAll("ul.lines")].map((l) => l.textContent!);
  expect(lines[0]).toContain("Department: Sales in staff-directory, Marketing in office-suite");
  expect(lines[0]).not.toContain("Felix");
  expect(document.querySelector("details summary")!.textContent).toBe("1 detail is the same");
  expect(document.body.textContent).toContain("Its details come from HR by its own sync.");
  document.querySelector<HTMLElement>("ul.lines button")!.click();
  await vi.waitFor(() => { flushSync(); expect(document.querySelector("[role=menuitem]")).not.toBeNull(); });
  document.querySelector<HTMLElement>("[role=menuitem]")!.click();
  await vi.waitFor(() => { flushSync(); expect(document.body.textContent).toContain("The same."); });
  expect(sent).toEqual([{ person: "p1", what: "value", line: "department" }]);
});

test("only what the right system is sure of can be brought to the others, and leaving a group is not ticked", () => {
  const can = (l: ComparedLine) => ({ ...l, values: l.values.map((v) => ({ ...v, can: true })) });
  const both = [can(department), can(group)];
  expect(matches(both, "staff-directory").map((m) => [m.line.label, m.can, m.on])).toEqual([["Department", true, true], ["Sales", true, true]]);
  expect(matches(both, "office-suite").map((m) => [m.line.label, m.on])).toEqual([["Department", true], ["Sales", false]]);
  expect(matches(both, "chat")).toEqual([]);
  expect(matches([department], "staff-directory")[0]).toMatchObject({ can: false, on: false, there: ["office-suite"] });
});

test("bringing a person up to date opens the task filled in, with the ticks when they were changed", async () => {
  const can = (l: ComparedLine) => ({ ...l, values: l.values.map((v) => ({ ...v, can: v.system === "office-suite", writers: v.system === "office-suite" && !l.group ? ["The task sets this."] : undefined })) });
  const view: CompareView = {
    kind: "person", several: true, alone: [], said: [], task: "recipe:up_to_date", lines: [can(department), can(group)],
    systems: [{ side: "a", system: "staff-directory", connector: "ldap", found: "found", on: true }, { side: "b", system: "office-suite", connector: "scim", found: "found", on: true }],
  };
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify(view)));
  const me = { kind: "person", id: "p1", title: "Felix Novak" } as FindItem;
  drawn = mount(Differences, { target: document.body, props: { person: "p1", me } });
  const press = (text: string) => { [...document.querySelectorAll("button")].find((b) => b.textContent!.trim() === text)!.click(); flushSync(); };
  await vi.waitFor(() => { flushSync(); expect(document.querySelector(".lines")).not.toBeNull(); });
  expect(document.querySelector(".lines .note")!.textContent).toBe("The task sets this.");
  press("Bring it up to date");
  press("See the changes");
  expect(takeFilled("recipe:up_to_date")).toEqual({ person: me, right: "staff-directory" });
  document.querySelectorAll<HTMLInputElement>(".tick input")[1].click();
  flushSync();
  press("See the changes");
  expect(takeFilled("recipe:up_to_date")).toEqual({ person: me, right: "staff-directory", details: ["department"] });
});
