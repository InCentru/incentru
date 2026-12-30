// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { startFrom } from "../src/lib/drop";
import { given, isList } from "../src/lib/given.svelte";
import { app } from "../src/lib/store.svelte";
import GivenFiles from "../src/parts/GivenFiles.svelte";

const columns = (shown: boolean) => [
  { name: "E-mail", kind: "email", empty: 1, different: 2, shown: false },
  { name: "Plan", kind: "value", empty: 0, different: 2, shown },
];
const file = (shown = false) => ({ id: "f1", name: "staff.csv", rows: 3, expires: "2026-12-31T09:00:00Z", systems: [], sheets: [{ name: "staff", rows: 3, columns: columns(shown) }] });
let calls: [string, string, unknown][] = [];

beforeEach(() => {
  calls = [];
  given.now = null;
  given.open = "";
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push([init?.method || "GET", path, body]);
    if (path === "/api/files" && init?.method !== "POST") return Response.json({ files: [file()], systems: ["directory", "website"] });
    return Response.json(file(path.endsWith("/column") && body.show));
  });
});
afterEach(() => vi.unstubAllGlobals());

test("a list dropped on the app is given to AI tools", async () => {
  app.route = { name: "find", arg: null, hash: "#find" };
  await startFrom(new File(["a,b\n1,2\n"], "staff.csv"));
  expect(calls[0]).toEqual(["POST", "/api/files", { name: "staff.csv", data: "YSxiCjEsMgo=", no_header: false, again: "" }]);
  expect(location.hash).toBe("#ai-tools");
});

test("a list dropped beside the place of a page that takes one is not given to AI tools", async () => {
  app.route = { name: "tasks", arg: null, hash: "#tasks" };
  await startFrom(new File(["a"], "staff.xlsx"));
  expect(calls).toEqual([]);
  expect(["a.csv", "a.JSON", "a.ps1", "a.png"].map(isList)).toEqual([true, true, false, false]);
});

test("the person says what AI tools see and where values go", async () => {
  const page = mount(GivenFiles, { target: document.body });
  await vi.waitFor(() => expect(document.querySelector("summary")?.textContent).toContain("staff.csv"));
  const [mail, plan] = document.querySelectorAll<HTMLButtonElement>("[role=switch]");
  await vi.waitFor(() => expect(plan.disabled).toBe(false));
  expect([mail, plan].map((s) => s.getAttribute("aria-checked"))).toEqual(["false", "false"]);
  plan.click();
  await vi.waitFor(() => expect(calls.at(-1)).toEqual(["POST", "/api/files/f1/column", { column: "Plan", show: true }]));
  await vi.waitFor(() => expect(plan.disabled).toBe(false));
  expect(plan.getAttribute("aria-checked")).toBe("true");
  document.querySelectorAll<HTMLInputElement>("fieldset input")[1].click();
  flushSync();
  await vi.waitFor(() => expect(calls.at(-1)).toEqual(["POST", "/api/files/f1/flow", { system: "website", allow: true }]));
  unmount(page);
});
