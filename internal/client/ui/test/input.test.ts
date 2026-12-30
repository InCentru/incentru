// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test } from "vitest";
import { literal, readList } from "../src/lib/cel";
import type { TaskInput } from "../src/lib/types";
import Input from "../src/parts/Input.svelte";
import Shown from "../src/parts/Shown.svelte";

let drawn: object | undefined;
afterEach(() => {
  if (drawn) unmount(drawn);
});

/** draw shows an input nobody touched and keeps what it is set to. */
function draw(input: Partial<TaskInput>) {
  const got: unknown[] = [];
  const props = {
    id: "in",
    input: { key: "k", label: "Private", type: "text", ...input } as TaskInput,
    get value() { return got.at(-1); },
    set value(v: unknown) { got.push(v); },
  };
  drawn = mount(Input, { target: document.body, props });
  flushSync();
  return got;
}

test("a yes or no that is on by default shows as on, and can be turned off", () => {
  const got = draw({ type: "yes_no", default: true });
  const sw = document.querySelector<HTMLElement>("[role=switch]")!;
  expect(sw.getAttribute("aria-checked")).toBe("true");
  sw.click();
  expect(got).toEqual([false]);
});

test("a yes or no without a known default asks", () => {
  const got = draw({ type: "yes_no" });
  expect(document.querySelector("[role=switch]")).toBeNull();
  const select = document.querySelector("select")!;
  expect(select.value).toBe("");
  for (const v of ["false", "true", ""]) {
    select.value = v;
    select.dispatchEvent(new Event("change", { bubbles: true }));
  }
  expect(got).toEqual([false, true, undefined]);
});

test("a number shows its default, 0 as well", () => {
  draw({ type: "number", default: 0 });
  expect(document.querySelector("input")!.value).toBe("0");
});

test("a day and time with a time zone shows on this computer's clock", () => {
  const at = new Date(2026, 11, 20, 9, 0);
  draw({ type: "datetime", default: at.toISOString() });
  expect(document.querySelector("input")!.value).toBe("2026-12-20T09:00");
});

test("a day and time without a time zone shows as it is", () => {
  draw({ type: "datetime", default: "2026-12-20T09:00" });
  expect(document.querySelector("input")!.value).toBe("2026-12-20T09:00");
});

test("a result with tables says that nothing was found only for an empty one", () => {
  drawn = mount(Shown, { target: document.body, props: { shown: { label: "Search entries", columns: ["", ""], parts: [
    { label: "Rows", columns: ["Name"], rows: [["Mei Chen"]] },
    { label: "Groups", columns: ["Name"], rows: [] },
  ] } } });
  expect(document.querySelector("td")!.textContent).toBe("Mei Chen");
  const empty = document.querySelectorAll(".quiet");
  expect(empty).toHaveLength(1);
  expect(empty[0].parentElement!.textContent).toContain("Groups");
});

test("a list cut at its limit says so", () => {
  drawn = mount(Shown, { target: document.body, props: { shown: { label: "People", columns: ["Name"], rows: [["Mei Chen"], ["Jonas Berg"]], cut: true } } });
  expect(document.body.textContent).toContain("Showing the first 2.");
});

const statuses = [{ value: "open", label: "Open" }, { value: "paid", label: "Paid" }, { value: "late", label: "Late" }];

test("a list with choices is ticked, and keeps the order of the choices", () => {
  const got = draw({ type: "list", options: statuses, default: ["paid"] });
  expect(document.querySelector("textarea")).toBeNull();
  expect(document.querySelector("[role=group]")!.getAttribute("aria-labelledby")).toBe("in-name");
  const boxes = [...document.querySelectorAll<HTMLInputElement>("[type=checkbox]")];
  expect(boxes.map((b) => [b.parentElement!.textContent, b.checked])).toEqual([["Open", false], ["Paid", true], ["Late", false]]);
  boxes[0].click();
  expect(got.at(-1)).toEqual(["open", "paid"]);
});

test("a list without choices is written, one on each line", () => {
  draw({ type: "list", default: ["a", "b"] });
  expect(document.querySelector("textarea")!.value).toBe("a\nb");
});

test("a list written as an expression reads back", () => {
  const list = ["it's", "a, b", ""];
  expect(readList(literal(list))).toEqual(list);
  expect(readList("[item.id]")).toBeUndefined();
  expect(readList("[]")).toEqual([]);
});
