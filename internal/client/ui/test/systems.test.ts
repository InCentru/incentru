// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { families, pickable, picks, target } from "../src/places/picker";
import { cards, freeName, siteName, WEBSITE } from "../src/places/systems";
import { example } from "./example";

const now = new Date(2026, 0, 5, 9);

test("a stopped system offers to sign in, with one button when it can", () => {
  const a = example();
  a.health!.areas![1].items![0].text = "Helpdesk stopped accepting incentru's sign-in.";
  const plain = cards(a, () => false, now).find((c) => c.name === "Helpdesk")!;
  expect(plain).toMatchObject({ dot: "bad", state: "Stopped", line: "Helpdesk stopped accepting incentru's sign-in." });
  expect(plain.fix).toEqual({ label: "Sign in to Helpdesk", href: "#connections/Helpdesk", signIn: false });
  expect(cards(a, () => true, now).find((c) => c.name === "Helpdesk")!.fix?.signIn).toBe(true);
});

test("a working system says what it holds", () => {
  const a = example();
  a.index!.systems![0].kinds = [{ kind: "person", label: "People", count: 214 }, { kind: "group", label: "Groups", count: 3 }];
  a.index!.systems![0].last = new Date(2026, 0, 5, 8, 58).toISOString();
  expect(cards(a, () => false, now)[0]).toMatchObject({ state: "Working", line: "People: 214 and groups: 3. Listed 2 minutes ago." });
});

test("a website's card carries its host, whether it works or not", () => {
  const a = example();
  a.connections![0].host = "www.example.org";
  a.connections![1].host = "shop.example.org";
  const shown = cards(a, () => false, now);
  expect(shown.map((c) => c.host).slice(0, 2)).toEqual(["www.example.org", "shop.example.org"]);
});

const connectors = [
  { key: "http", name: "HTTP API" },
  { key: "website", name: "Website", category: "website" },
  { key: "zendesk", name: "Zendesk", category: "helpdesk", description: "Tickets and people" },
  { key: "m365", name: "Microsoft 365", category: "mail", sign_in: "Sign in with Microsoft", sign_in_fields: ["token"] },
];
const offers = [{ key: "stripe", name: "Stripe", category: "payments", latest: "1.0.0" }];

test("the picker puts Any website first, and signs in where it can", () => {
  const all = picks(connectors, offers, [{ connector: "zendesk" }], (c) => !!c.sign_in);
  expect(all.map((p) => p.key)).toEqual([WEBSITE, "m365", "stripe", "zendesk"]);
  expect(all.find((p) => p.key === "m365")?.signIn).toBe("Sign in with Microsoft");
  expect(all.find((p) => p.key === "zendesk")).toMatchObject({ here: true, count: 1, signIn: undefined });
  expect(all.find((p) => p.key === "stripe")).toMatchObject({ here: false });
  expect(families(all).map((f) => f.key)).toEqual(["web", "mail", "help", "pay"]);
});

test("the picker offers a newer version of what is here", () => {
  const market = [{ key: "zendesk", latest: "1.2.0", update: "1.2.0" }, { key: "m365", latest: "1.0.0" }, ...offers];
  const all = picks(connectors, market, [], () => false);
  expect(all.filter((p) => p.update).map((p) => [p.key, p.update])).toEqual([["zendesk", "1.2.0"]]);
});

test("the picker starts with what most people have", () => {
  const more = ["bamboohr", "microsoft_365", "woocommerce"].map((key) => ({ key, name: key, latest: "1.0.0" }));
  const here = ["website", "zendesk", "google_workspace", "wordpress"].map((key) => ({ ...connectors[0], key, name: key, category: "directory" }));
  expect(picks(here, more, [], () => false).map((p) => p.key)).toEqual(
    [WEBSITE, "wordpress", "woocommerce", "google_workspace", "microsoft_365", "bamboohr", "zendesk"]);
});

test("a link finds a system here, in the marketplace or nowhere", () => {
  const market = [...offers, { key: "xero", needs_newer: true }, { key: "gone" }, { key: "bad", latest: "1.0.0", problem: "signature" }];
  expect(target("zendesk", connectors, market)).toEqual({ at: "here" });
  expect(target("stripe", connectors, market)).toMatchObject({ at: "offered", pick: { name: "Stripe" } });
  expect(target("xero", connectors, market)).toMatchObject({ at: "blocked", pick: { needsNewer: true } });
  expect(target("gone", connectors, market)).toMatchObject({ at: "blocked", pick: { note: "It can't be added right now." } });
  expect(target("bad", connectors, market).at).toBe("blocked");
  expect(target("nothing", connectors, market)).toEqual({ at: "unknown" });
});

test("the picker filters by family and by words", () => {
  const all = picks(connectors, offers, [], () => false);
  expect(pickable(all, "", "help").map((p) => p.key)).toEqual(["zendesk"]);
  expect(pickable(all, "tickets", "").map((p) => p.key)).toEqual(["zendesk"]);
  expect(pickable(all, "payments", "").map((p) => p.key)).toEqual(["stripe"]);
});

test("a new system gets a name no other has", () => {
  expect(freeName("zendesk", ["zendesk", "zendesk-2"])).toBe("zendesk-3");
  expect(freeName("Example.org", [])).toBe("example-org");
  expect(siteName("192.168.0.122")).toBe("website");
  expect(siteName("::1")).toBe("website");
  expect(siteName("localhost")).toBe("website");
  expect(siteName("www.example.org")).toBe("example.org");
});
