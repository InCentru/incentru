// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { chosenClient, EVERY, inClient, NONE, narrow, systemsOf } from "../src/lib/clients";
import { homeView } from "../src/places/home";
import { cards, folds } from "../src/places/systems";
import { aside, looksLikeAddresses, under, wrongFirst } from "../src/places/sites";
import type { Customer, SiteRow } from "../src/lib/types";
import { example } from "./example";

const NOW = new Date("2026-11-20T10:00:00");
const clients: Customer[] = [
  { id: "c1", name: "Example Org", emails: [], systems: [] },
  { id: "c2", name: "Sample Shop", emails: [], systems: [] },
];

/** hundred is a computer with 100 websites under two clients and none, of which site-7 is down. */
function hundred() {
  const names = Array.from({ length: 100 }, (_, i) => `site-${i + 1}`);
  return {
    ...example(),
    approvals: undefined,
    clients,
    connections: names.map((name, i) => ({ name, connector: "website", host: `${name}.example.org`, client: i < 50 ? "c1" : i < 80 ? "c2" : undefined })),
    health: { areas: [{ id: "systems", items: [{ id: "system-unreachable", subject: "site-7", problem: true, text: "site-7 can't be reached.", fix: { label: "Try again", action: "test" } }] }] },
    index: { systems: [] },
  };
}

test("a client shows only its systems and what is about them", () => {
  const a = { ...example(), connections: [{ name: "Staff", connector: "ldap", client: "c1" }, { name: "Helpdesk", connector: "desk" }] };
  const theirs = systemsOf(a.connections, "c1");
  const seen = narrow(a, theirs);
  expect(seen.connections?.map((c) => c.name)).toEqual(["Staff"]);
  expect(JSON.stringify({ ...seen, overview: undefined, activity: undefined, connectors: undefined })).not.toContain("Helpdesk");
  // What is about incentru itself stays.
  expect(seen.health?.areas?.[0].items).toHaveLength(1);
  expect(seen.tasks?.[0].systems).toEqual(["Staff"]);
  expect([...systemsOf(a.connections, NONE)!]).toEqual(["Helpdesk"]);
  expect(systemsOf(a.connections, EVERY)).toBeNull();
  // Until the systems are known, a client's screens show none rather than everyone's.
  expect(inClient(systemsOf(undefined, "c1"), ["Staff"])).toBe(false);
  expect(inClient(theirs, [])).toBe(false);
});

test("a client that is gone shows every system again", () => {
  expect(chosenClient("c1", undefined)).toBe("c1");
  expect(chosenClient("c1", clients)).toBe("c1");
  expect(chosenClient("c9", clients)).toBe(EVERY);
  expect(chosenClient(NONE, [])).toBe(EVERY);
});

test("Home shows the systems that need the person and a few others of a hundred", () => {
  const a = hundred();
  const v = homeView(a, NOW);
  expect(v.systems).toHaveLength(9);
  expect(v.systems[0].name).toBe("site-7");
  expect(v.more).toBe(91);
  const shop = homeView(a, NOW, systemsOf(a.connections, "c2"));
  expect(shop.systems.every((s) => Number(s.name.slice(5)) > 50)).toBe(true);
  expect(shop.needs).toHaveLength(0);
  // A client without systems is not a computer without systems.
  expect(homeView(a, NOW, new Set()).empty).toBe(false);
});

test("Systems folds a hundred systems by client", () => {
  const a = hundred();
  const list = cards(a, () => false, NOW);
  const of = (name: string) => a.connections.find((c) => c.name === name)?.client;
  const all = folds(list, clients, of);
  expect(all.map((f) => [f.title, f.rows.length, f.words])).toEqual([
    ["Example Org", 50, "1 needs you, 49 work"], ["Sample Shop", 30, "30 work"], ["No client", 20, "20 work"]]);
  expect(folds(list, clients, of, "site-55.example").map((f) => [f.title, f.rows.map((r) => r.name)])).toEqual([["Sample Shop", ["site-55"]]]);
  expect(folds(list, clients, of, "sample")[0].rows).toHaveLength(30);
  expect(folds(list, [], () => undefined)[0].title).toBe("All systems");
});

test("the rows of a list say what to correct first", () => {
  const row = (n: number, state: SiteRow["state"], client = ""): SiteRow => ({ n, state, client, address: `s${n}.example.org`, name: `s${n}` });
  const rows = [row(1, "ready", "Example Org"), row(2, "exists"), row(3, "wrong"), row(4, "ready"), row(5, "ready", "example org")];
  expect(wrongFirst(rows).map((r) => r.n)).toEqual([3, 2, 1, 4, 5]);
  expect(aside(rows)).toBe("1 needs correcting · 1 is in incentru already");
  expect(under(rows, "")).toEqual([{ name: "Example Org", count: 2 }, { name: "No client", count: 1 }]);
  expect(under(rows, "Example Org")).toEqual([{ name: "Example Org", count: 3 }]);
  expect(looksLikeAddresses("example.org\nexample.com")).toBe(true);
  expect(looksLikeAddresses("example.org")).toBe(false);
  expect(looksLikeAddresses("find example.org")).toBe(false);
});
