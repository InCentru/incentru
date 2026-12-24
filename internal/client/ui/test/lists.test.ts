// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { asideLine, asked, changeLines, column, fillsFrom, FULL, give, headline, inOrder, matched, matchOf, permanentRows, SAME, samples } from "../src/places/lists";
import { rows as activityRows } from "../src/places/activity";
import type { ListCounts, ListRow, ListView, TaskInput, TaskRun } from "../src/lib/types";

const input = (key: string, required = false): TaskInput => ({ key, label: key, type: "text", required });
const person = [input("first_name", true), input("last_name"), input("colleague")];
const counts = (c: Partial<ListCounts>): ListCounts => ({ count: 50, checked: 50, ready: 0, wrong: 0, nothing: 0, total: 0, ran: 0, done: 0, failed: 0, undone: 0, ...c });

test("a column fills in one input, and choosing it elsewhere takes it from the first", () => {
  let fills = fillsFrom({ First: "first_name", Family: "last_name", Class: "" }, person, {});
  expect(fills).toEqual({ first_name: "=First", last_name: "=Family", colleague: "" });
  fills = give(fills, "colleague", column("Family"));
  expect(matchOf(["First", "Family", "Class"], fills)).toEqual({ First: "first_name", Family: "colleague", Class: "" });
});

test("an input without a column is the same for every row, and needs its value when it is required", () => {
  const inputs = [input("product", true), input("quantity", true)];
  const fills = fillsFrom({ Product: "product" }, inputs, {});
  expect(fills.quantity).toBe(SAME);
  expect(matched(inputs, fills, {})).toBe(false);
  expect(matched(inputs, fills, { quantity: "4" })).toBe(true);
  expect(matched(inputs, { product: SAME, quantity: SAME }, { product: "Mug", quantity: "4" })).toBe(false);
});

test("a whole name stands for the first and the last name", () => {
  const fills = fillsFrom({ Pupil: "@name_turns" }, person, {});
  expect(fills[FULL]).toBe("=Pupil");
  expect(asked(person, fills).map((i) => i.key)).toEqual(["colleague"]);
  expect(matched(person, fills, {})).toBe(true);
  expect(matchOf(["Pupil"], fills, true)).toEqual({ Pupil: "@name_turns" });
  expect(matchOf(["Pupil"], fills, false)).toEqual({ Pupil: "@name" });
});

test("a column shows its first values, without the empty ones", () => {
  const draft = { columns: ["Product", "Stock"], first: [["Mug", "3"], ["", "4"], ["Lamp", ""], ["Bowl", "1"]] };
  expect(samples(draft, "=Product")).toEqual(["Mug", "Lamp", "Bowl"]);
  expect(samples(draft, SAME)).toEqual([]);
});

test("the rows to look at come first, and the rows that stay out are counted", () => {
  const rows: ListRow[] = [
    { n: 2, name: "Mug", state: "ready", changes: [{ system: "shop", title: "Set the stock", undo: "no" }] },
    { n: 3, name: "Lamp", state: "wrong", problem: "Lamp is not in shop." },
    { n: 4, name: "Bowl", state: "ready", changes: [{ system: "shop", title: "Set the stock", undo: "no" }] },
  ];
  expect(inOrder(rows).map((r) => r.n)).toEqual([3, 2, 4]);
  expect(permanentRows(rows, new Set([4]))).toBe(1);
  expect(asideLine(counts({ wrong: 1, nothing: 2 }), 1)).toBe("2 rows are left out · 2 rows have nothing to change");
});

test("a change says each value now and after, or what it is about", () => {
  expect(changeLines({ system: "shop", title: "Set the stock", values: [{ field: "In stock", before: "3", after: "20", has_before: true }] })).toEqual([{ what: "In stock", now: "3", after: "20" }]);
  expect(changeLines({ system: "staff", title: "Add to groups", names: ["Sales", "All staff"] })).toEqual([{ what: "Add to groups", now: "", after: "Sales, All staff" }]);
});

test("a list says how it went, and is one row in Activity with its own page", () => {
  const view = { state: "done", ...counts({ total: 48, ran: 48, done: 47, failed: 1 }) } as ListView;
  expect(headline(view)).toBe("Some rows didn't work: 47 of 48 done");
  const run: TaskRun = { id: "l1", task: "t", title: "Update stock", state: "failed", failed: true, summary: "", by: "You", by_kind: "you", finished: "2026-03-10T10:42:00Z", systems: [], can_undo: false, list: view };
  const [row] = activityRows({ runs: [run] });
  expect(row).toMatchObject({ detail: "Failed · 47 of 48 done", action: { href: "#list/l1" } });
  expect(row.undoRun).toBeUndefined();
});
