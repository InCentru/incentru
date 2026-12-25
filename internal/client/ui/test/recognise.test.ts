// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { setSettings, takeSettings } from "../src/lib/draft";
import { setScope } from "../src/lib/session";
import { choose } from "../src/lib/target.svelte";
import FoundList from "../src/parts/Found.svelte";
import { looksLikeAddress, nameFor, press, pressWords, ticked, way, type FoundSystem } from "../src/places/recognise";

const website: FoundSystem = { key: "website", name: "Website", here: true, set: { addresses: "https://www.example.org" } };
const base = { set: { base_url: "https://www.example.org" }, sign_in: "wordpress", group: "wordpress https://www.example.org" };
const site: FoundSystem = { ...base, key: "wordpress", name: "WordPress", here: true };
const shop: FoundSystem = { ...base, key: "woocommerce", name: "WooCommerce" };
const cloud: FoundSystem = { key: "nextcloud", name: "Nextcloud", here: true, set: {}, sign_in: "nextcloud", group: "nextcloud https://www.example.org" };
const desk: FoundSystem = { key: "zendesk", name: "Zendesk", here: true, set: { subdomain: "example" } };

test("an address is told from words to search for", () => {
  for (const s of ["example.org", " shop.example.org/a?b ", "https://intranet", "http://10.0.0.5:8080/", "10.0.0.5", "localhost:8080", "bücher.example"]) {
    expect(looksLikeAddress(s), s).toBe(true);
  }
  for (const s of ["", "wordpress", "my shop.example", "v1.2", "a.", "ftp://example.org", "https://", "person@example.org"]) {
    expect(looksLikeAddress(s), s).toBe(false);
  }
});

test("one press adds what one approval serves, and leaves the rest", () => {
  const all = [website, site, shop, cloud, desk];
  expect(way(desk)).toBe("form");
  expect(way({ ...site, problem: "It is turned off." })).toBe("form");
  expect(ticked(all)).toEqual(["website", "wordpress", "woocommerce", "nextcloud"]);
  expect(ticked([{ ...website, have: "www" }, site])).toEqual(["wordpress"]);
  const p = press(all, ticked(all));
  expect(p.now.map((s) => s.key)).toEqual(["website"]);
  expect(p.approve.map((s) => s.key)).toEqual(["wordpress", "woocommerce"]);
  expect(pressWords(p)).toBe("Sign in and add 3 systems");
  expect(pressWords(press(all, ["nextcloud"]))).toBe("Sign in and add it");
  expect(pressWords(press(all, ["website"]))).toBe("Add it");
});

test("a system found gets a free name", () => {
  expect(nameFor(website, "https://www.example.org", [])).toBe("example-org");
  expect(nameFor(website, "http://127.0.0.1:8080", ["website"])).toBe("website-2");
  expect(nameFor(site, "https://www.example.org", ["wordpress"])).toBe("wordpress-2");
});

test("known settings wait for their own system, once", () => {
  setSettings("zendesk", { subdomain: "example" }, true);
  expect(takeSettings("zendesk")).toEqual({ set: { subdomain: "example" }, byHand: true });
  expect(takeSettings("zendesk")).toEqual({ set: {}, byHand: false });
  setSettings("zendesk", {});
  expect(takeSettings("website").set).toEqual({});
});

let asked: { url: string; body: Record<string, unknown> }[] = [];
let answer: (url: string, body: Record<string, unknown>) => { status?: number; body: unknown };
const win = { location: { href: "" }, close: vi.fn() };
beforeEach(() => {
  setScope("");
  choose(null);
  asked = [];
  win.close.mockClear();
  vi.useFakeTimers();
  vi.stubGlobal("open", () => win);
  vi.stubGlobal("BroadcastChannel", class { onmessage = null; close() {} });
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const body = init.body ? JSON.parse(String(init.body)) : {};
    asked.push({ url, body });
    const a = answer(url, body);
    return new Response(JSON.stringify(a.body), { status: a.status ?? 200, headers: { "Content-Type": "application/json" } });
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

async function press1(systems: FoundSystem[], more: typeof answer) {
  answer = (url, body) => (url === "/api/recognise" ? { body: { address: "https://www.example.org", says: "This is a WordPress site with a shop.", systems } } : more(url, body));
  const onadded = vi.fn();
  const c = mount(FoundList, { target: document.body, props: { address: "example.org", taken: ["wordpress"], onadded } });
  flushSync();
  await vi.advanceTimersByTimeAsync(0);
  flushSync();
  const button = () => [...document.querySelectorAll("button")].find((b) => /add/i.test(b.textContent || ""))!;
  button().click();
  await vi.advanceTimersByTimeAsync(3000);
  flushSync();
  return { onadded, end: () => unmount(c) };
}

test("an address and one approval add the website, the site and its shop", async () => {
  const { onadded, end } = await press1([website, site, shop], (url, body) => {
    if (url === "/api/sign-in/start") return { body: { url: "https://www.example.org/approve", state: "s" } };
    if (url === "/api/sign-in/s") return { body: { state: "s" } };
    if (url === "/api/sign-in/finish") return { body: { handle: "h" } };
    if (url === "/api/connections") return { body: { name: body.name } };
    return { body: { works: true, counts: [] } };
  });
  expect(document.body.textContent).toContain("This is a WordPress site with a shop.");
  const order = asked.map((a) => a.url);
  expect(order.indexOf("/api/integrations/install")).toBeLessThan(order.indexOf("/api/sign-in/start"));
  expect(asked.find((a) => a.url === "/api/sign-in/start")!.body).toEqual({ connector: "wordpress", connection: "", set: base.set, with: ["woocommerce"] });
  expect(asked.filter((a) => a.url === "/api/connections").map((a) => [a.body.name, a.body.connector, a.body.sign_in])).toEqual([
    ["example-org", "website", undefined], ["wordpress-2", "wordpress", "h"], ["woocommerce", "woocommerce", "h"],
  ]);
  expect(onadded.mock.calls.map((c) => c[1])).toEqual(["website", "wordpress", "woocommerce"]);
  expect(document.querySelectorAll("input[type=checkbox]")).toHaveLength(0);
  end();
});

test("a sign-in that can't work leaves the website added and offers the form", async () => {
  const { onadded, end } = await press1([website, site], (url, body) => {
    if (url === "/api/sign-in/start") return { status: 400, body: { error: "Application passwords are off.", by_hand: true } };
    if (url === "/api/connections") return { body: { name: body.name } };
    return { body: { works: true, counts: [] } };
  });
  expect(onadded.mock.calls.map((c) => c[1])).toEqual(["website"]);
  expect(win.close).toHaveBeenCalled();
  expect(document.body.textContent).toContain("Application passwords are off.");
  expect(document.body.textContent).toContain("Set it up by hand");
  end();
});

test("the sign-in's note shows before the press, and what to do about a failed check after it", async () => {
  const note = "The password this makes can't change people.";
  let before = "";
  const { end } = await press1([{ ...cloud, sign_in_note: note }], (url, body) => {
    before ||= document.body.textContent || "";
    if (url === "/api/sign-in/start") return { body: { url: "https://www.example.org/approve", state: "s" } };
    if (url === "/api/sign-in/s") return { body: { state: "s" } };
    if (url === "/api/sign-in/finish") return { body: { handle: "h" } };
    if (url === "/api/connections") return { body: { name: body.name } };
    return { body: { works: true, counts: [], checks: [{ title: "Reached it", ok: true }, { title: "Can't change people", ok: false, fix: "Use the account's own password." }] } };
  });
  expect(before).toContain(note);
  const after = document.body.textContent;
  expect(after).not.toContain(note);
  expect(after).toContain("Can't change people");
  expect(after).toContain("Use the account's own password.");
  expect(after).not.toContain("Reached it");
  end();
});
