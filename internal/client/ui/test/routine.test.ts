// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { literal, readMap, unquote } from "../src/lib/cel";
import { readIf, recipients, setRecipients, toModel, toRoutine, writeIf } from "../src/lib/routine";
import type { Routine } from "../src/lib/types";

const round = (r: Routine) => toRoutine(toModel(r));

test("editing recipients updates the answer without replacing its reference", () => {
  const inputs = { to: ["one@example.org", "two@example.org"] };
  const tell = { to: ["input.to"] };
  expect(recipients(tell.to, inputs)).toBe("one@example.org, two@example.org");
  setRecipients(tell, "three@example.org; four@example.org", inputs);
  expect(inputs.to).toEqual(["three@example.org", "four@example.org"]);
  expect(tell.to).toEqual(["input.to"]);
  expect(recipients(["direct@example.org", "input.to"], inputs)).toBe("direct@example.org, three@example.org, four@example.org");
});

test("each kind of When comes back as it was", () => {
  const routines: Routine[] = [
    { name: "Morning check", when: { schedule: { every: "day", at: "08:00" } }, do: [{ check: { watches: ["site_down"] } }], ask_first: true },
    { name: "Weekly", when: { schedule: { every: "week", days: ["mon", "thu"], at: "06:30" } }, do: [{ tell: { here: true } }], ask_first: false },
    { name: "Monthly", when: { schedule: { every: "month", day: 1, at: "07:00" } }, do: [{ tell: { summary: true } }], ask_first: true },
    { name: "Often", when: { schedule: { every: "hours", hours: 4 } }, do: [{ tell: { here: true } }], ask_first: true },
    { name: "Leavers", when: { change: { watch: "hr:person_leaving" } }, do: [{ task: { id: "recipe:someone_leaving", input: { who: "item" } } }], ask_first: true },
    { name: "New admins", when: { change: { systems: ["Staff"], changes: ["admin_given"] } }, do: [{ tell: { here: true } }], ask_first: true },
    { name: "Down and back", when: { found: { watches: ["site_down"], every: "15m", back: true } }, do: [{ tell: { here: true } }], ask_first: true },
    { name: "Found", when: { found: { watches: ["shop:orders_not_shipped"], every: "4h" } }, do: [{ tell: { email: true, to: ["it@example.org"] } }], ask_first: true },
  ];
  for (const r of routines) expect(round(r)).toEqual(r);
});

test("the Only if forms are read and written back", () => {
  const forms = [
    "amount(fact(item, 'Total')) >= double(500)",
    "amount(fact(item, 'Total')) <= double(10.5)",
    "fact(item, 'Status') == 'paid'",
    "fact(item, 'Note').contains('urgent')",
  ];
  for (const f of forms) {
    expect(readIf(f).kind).toBe("rule");
    expect(writeIf(readIf(f))).toBe(f);
  }
  expect(readIf("fact(item, 'Status') == 'it\\'s'")).toEqual({ kind: "rule", fact: "Status", op: "is", value: "it's" });
});

test("a condition written by hand is kept as it is", () => {
  const r: Routine = { name: "Big orders", when: { change: { watch: "shop:paid_order" } }, if: "amount(fact(item, 'Total')) >= double(input.amount)", do: [{ tell: { here: true } }], ask_first: true };
  expect(toModel(r).only.kind).toBe("raw");
  expect(round(r)).toEqual(r);
});

test("values written as CEL", () => {
  expect(literal("It's a \\ test")).toBe("'It\\'s a \\\\ test'");
  expect(unquote(literal("It's a \\ test"))).toBe("It's a \\ test");
  expect(literal(42)).toBe("42");
  expect(readMap(literal({ person: "p1", title: "Jonas O'Neil" }))).toEqual({ person: "p1", title: "Jonas O'Neil" });
  expect(readMap("{'a': input.x}")).toBeUndefined();
  expect(literal({ person: "p1", groups: ["a"], on: true })).toBe("{'person': 'p1', 'groups': ['a'], 'on': true}");
});
