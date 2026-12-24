// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { ActionSummary, TaskSummary } from "../src/lib/types";
import { grouped, matching, withoutTasks } from "../src/places/actions";
import { actionsFor } from "../src/places/fits";

const ABOUT: Record<string, ActionSummary["about"]> = {
  People: { key: "person", kind: "person", label: "People" },
  Orders: { key: "order", kind: "order", label: "Orders" },
  Coupons: { key: "other:Coupons", kind: "other", label: "Coupons" },
  "": { key: "", label: "" },
};
const action = (key: string, title: string, about: string, more: Partial<ActionSummary> = {}): ActionSummary =>
  ({ id: `action:Shop:${key}`, key, title, system: "Shop", connector: "shop", about: ABOUT[about], changes: false, ...more });
const refund: TaskSummary = { id: "task:Shop:refund", title: "Refund an order", systems: ["Shop"], changes: true, report: false, steps: 1 };

const actions = [
  action("customer_find", "Find customers", "People"),
  action("sales_report", "Report sales", ""),
  action("coupon_delete", "Delete a coupon", "Coupons", { changes: true, picks: [{ key: "id", kinds: ["other"], list: "Coupons" }] }),
  action("order_list", "Find orders", "Orders", { description: "Lists orders, also refunded ones" }),
  action("order_refund", "Refund an order", "Orders", { changes: true, picks: [{ key: "id", kinds: ["order"] }] }),
  action("order_note", "Add a note", "Orders", { changes: true, picks: [{ key: "id", kinds: ["order", "ticket"] }] }),
  action("order_query", "Refund with a query", "Orders", { changes: true, expert: true, picks: [{ key: "id", kinds: ["order"] }] }),
];

test("actions stand under what they are about, in the order of the system's lists, the rest last", () => {
  const kinds = [{ kind: "order", label: "Orders", count: 3 }, { kind: "other", label: "Coupons", count: 1 }];
  const got = grouped(actions, kinds);
  expect(got.map((g) => g.title)).toEqual(["Orders", "Coupons", "People", "Other"]);
  expect(got[0].look.map((a) => a.key)).toEqual(["order_list"]);
  expect(got[0].change.map((a) => a.key)).toEqual(["order_refund", "order_note", "order_query"]);
});

test("an action with the title of a task on the same system is left to the task", () => {
  expect(withoutTasks(actions, [refund]).map((a) => a.key)).not.toContain("order_refund");
  expect(withoutTasks(actions, [{ ...refund, systems: ["Other shop"] }]).length).toBe(actions.length);
});

test("a search finds tasks and actions, titles first and those for experts last", () => {
  const got = matching([refund], actions, "refund");
  expect(got.found.map((m) => m.title)).toEqual(["Refund an order", "Find orders", "Refund with a query"]);
  expect(got.found[0].id).toBe(refund.id);
  expect(got.found[2].expert).toBe(true);
  expect(got.titled).toBe(1);
});

test("every word must start a word somewhere, but for the small ones", () => {
  const titles = (q: string) => matching([], actions, q).found.map((m) => m.title);
  expect(titles("delete the coup")).toEqual(["Delete a coupon"]);
  expect(titles("shop sales")).toEqual(["Report sales"]);
  expect(titles("coupon order")).toEqual([]);
  expect(titles("r")).toEqual([]);
  expect(titles("")).toEqual([]);
});

test("capitals and accents make no difference", () => {
  const ro = [action("coupon_delete", "Șterge un cupon", "Coupons")];
  expect(matching([], ro, "sterge CUPON").found.length).toBe(1);
  expect(matching([], ro, "șterge").found.length).toBe(1);
});

test("a thing's page offers the actions that take it and no task does already", () => {
  const keys = (kind: string, label: string, systems = ["Shop"]) => actionsFor(actions, [refund], kind, label, systems).map((a) => a.key);
  expect(keys("order", "Orders")).toEqual(["order_note"]);
  expect(keys("ticket", "Tickets")).toEqual(["order_note"]);
  expect(keys("other", "Coupons")).toEqual(["coupon_delete"]);
  expect(keys("other", "Suppliers")).toEqual([]);
  expect(keys("order", "Orders", ["Helpdesk"])).toEqual([]);
});
