// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// @vitest-environment jsdom
import { flushSync, mount, tick, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { setFilled, takeFilled } from "../src/lib/picked";
import type { TaskStepView, TaskSystemView } from "../src/lib/types";
import MadePasswords from "../src/parts/MadePasswords.svelte";
import Welcome from "../src/parts/Welcome.svelte";
import { changes } from "../src/places/changes";
import { fillIn, leftOut } from "../src/places/tasks";

let drawn: Record<string, unknown> | undefined;
afterEach(() => {
  if (drawn) unmount(drawn);
  drawn = undefined;
  vi.unstubAllGlobals();
});

const step = (more: Partial<TaskStepView>): TaskStepView =>
  ({ id: "Staff/groups", title: "Add them to the same groups", changes: true, optional: true, on: true, items: [], can_undo: false, ...more });

test("a step worked out later names what it goes through", () => {
  const systems: TaskSystemView[] = [{ system: "Staff", steps: [
    step({ later: true, names: ["Engineering", "Everyone"] }),
    step({ id: "Staff/admin", on: false, left: ["Administrators"] }),
  ] }, { system: "Site", off: true, steps: [step({ id: "Site/admin", on: false, left: ["Owners"] })] }];
  expect(changes(systems).map((r) => r.does)).toEqual(["Add them to the same groups: Engineering", "Add them to the same groups: Everyone"]);
  expect(leftOut(systems)).toEqual([{ system: "Staff", names: "Administrators" }]);
});

test("a suggestion never replaces what the person wrote", () => {
  const values: Record<string, unknown> = {};
  let last = fillIn(values, {}, { login: "ana.pop", email: "ana.pop@example.org" });
  expect(values).toEqual({ login: "ana.pop", email: "ana.pop@example.org" });
  values.login = "ana";
  last = fillIn(values, last, { login: "ana.popa", email: "ana.popa@example.org" });
  expect(values).toEqual({ login: "ana", email: "ana.popa@example.org" });
  values.email = "";
  fillIn(values, last, { login: "ana.popa2", email: "ana.popa2@example.org" });
  expect(values).toEqual({ login: "ana", email: "" });
});

test("the passwords come only when asked for, and once", async () => {
  const fetched = vi.fn(async () => new Response(JSON.stringify([{ system: "Staff", login: "ana.pop", password: "Example-Pass-1", change: true }])));
  vi.stubGlobal("fetch", fetched);
  drawn = mount(MadePasswords, { target: document.body, props: { run: { id: "r1", passwords: "ready" } } });
  flushSync();
  expect(fetched).not.toHaveBeenCalled();
  expect(document.body.textContent).not.toContain("Example-Pass-1");
  document.querySelector("button")!.click();
  await vi.waitFor(() => expect(document.querySelector("code")?.textContent).toBe("Example-Pass-1"));
  expect(fetched).toHaveBeenCalledTimes(1);
  expect(document.body.textContent).toContain("at the first sign-in");
});

test("passwords that were shown are not offered again", () => {
  drawn = mount(MadePasswords, { target: document.body, props: { run: { id: "r1", passwords: "shown" } } });
  flushSync();
  expect(document.querySelector("button")).toBeNull();
});

test("the welcome message goes to the email form as the person changed it", async () => {
  drawn = mount(Welcome, { target: document.body, props: { id: "r1", welcome: { subject: "Welcome, Ana", text: "Hello Ana,", send: "action:mail:send" } } });
  flushSync();
  const area = document.querySelector("textarea")!;
  area.value = "Hi Ana!";
  area.dispatchEvent(new Event("input", { bubbles: true }));
  await tick();
  [...document.querySelectorAll("button")].find((b) => b.textContent === "Send by email")!.click();
  expect(location.hash).toBe("#task/action%3Amail%3Asend");
  expect(takeFilled("action:mail:send")).toEqual({ subject: "Welcome, Ana", body: "Hi Ana!" });
  setFilled("action:mail:send", { body: "x" });
  expect(takeFilled("action:other:send")).toEqual({});
  expect(takeFilled("action:mail:send")).toEqual({});
});
