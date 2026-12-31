// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { type ComparedLine, type ComparedValue, type CompareView, lineTitle, lineWords, systemWords } from "../src/lib/compare";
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
