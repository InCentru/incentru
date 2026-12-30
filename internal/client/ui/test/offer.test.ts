// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import OfferBox from "../src/parts/Offer.svelte";
import type { Offer, OfferText } from "../src/lib/types";

const text = (path: string, value: string, more: Partial<OfferText> = {}): OfferText => ({ path, label: path, value, most: 60, problems: [], look: [], ...more });
const blocked: Offer = {
  title: "Hold a ticket", action: { title: "Hold a ticket", calls: ["PATCH /tickets/{ticket}"] },
  texts: [text("title", "Hold a ticket for [name]", { problems: ["Write it without [name]."] }), text("description", "Holds a ticket."), text("note", "Ask support", { look: ["support"] })],
  values: [{ path: "requests.0.json", value: "on hold" }], left_out: [], asked: [], tested: ["Hold a ticket"], untested: [], problems: [],
  path: "integrations/desk/offers/hold.json", name: "desk-hold.json",
};
const ready: Offer = { ...blocked, texts: blocked.texts.map((x) => (x.path === "title" ? text("title", "Hold a ticket") : x)), file: '{"offer": 1}\n', address: "https://github.com/example/integrations/new/main?filename=x" };

const asked: unknown[] = [];
let answers: (Offer | string)[] = [];
const copied = vi.fn(async (_: string) => {});
async function show(...list: (Offer | string)[]) {
  asked.length = 0;
  answers = list;
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push([path, JSON.parse(String(init?.body))]);
    const a = answers.shift()!;
    return typeof a === "string" ? new Response(JSON.stringify({ error: a }), { status: 409 }) : new Response(JSON.stringify(a));
  });
  Object.defineProperty(navigator, "clipboard", { value: { writeText: copied }, configurable: true });
  Element.prototype.scrollIntoView = () => {};
  box = mount(OfferBox, { target: document.body, props: { kind: "action", id: "Desk:own_hold", onclose: () => {} } });
  await settle();
}
const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 2));
  flushSync();
};
let box: object | undefined;
afterEach(() => {
  if (box) unmount(box);
  box = undefined;
  document.body.innerHTML = "";
  copied.mockClear();
  vi.unstubAllGlobals();
});
const button = (name: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim().startsWith(name));
const confirm = () => { document.querySelector<HTMLInputElement>("input[type=checkbox]")!.click(); flushSync(); };
const link = () => document.querySelector<HTMLAnchorElement>("a[target=_blank]");

test("nothing can leave while a text holds a detail, and what is to change comes first", async () => {
  await show(blocked, ready);
  expect(asked[0]).toEqual(["/api/offers", { kind: "action", id: "Desk:own_hold", texts: {} }]);
  expect(link()).toBeNull();
  expect(button("Open GitHub")!.disabled && button("Save the file")!.disabled).toBe(true);
  const field = document.querySelector<HTMLTextAreaElement>("textarea")!;
  expect(field.getAttribute("aria-invalid")).toBe("true");
  expect(document.getElementById(field.getAttribute("aria-describedby")!)!.textContent).toContain("Write it without [name].");
  expect(document.querySelector("details textarea")!.id).toBe("offer-description");

  field.value = "Hold a ticket";
  field.dispatchEvent(new Event("change", { bubbles: true }));
  await settle();
  expect(asked[1]).toEqual(["/api/offers", { kind: "action", id: "Desk:own_hold", texts: { title: "Hold a ticket" } }]);
  // A text that is right now stays where the person changed it.
  expect(document.querySelector("textarea")!.id).toBe("offer-title");
  // Nothing leaves before the person says they read it.
  expect(link()).toBeNull();
  expect(button("Save the file")!.disabled).toBe(true);
  confirm();
  expect(link()!.getAttribute("href")).toBe(ready.address);
  expect(link()!.rel).toBe("noopener noreferrer");
});

test("the text is copied when GitHub opens, and nothing can be sent while a change is not checked", async () => {
  await show({ ...ready, paste: true });
  confirm();
  link()!.addEventListener("click", (e) => e.preventDefault());
  link()!.click();
  await settle();
  expect(copied).toHaveBeenCalledWith(ready.file);
  expect(document.body.textContent).toContain("Paste the text into the large box");
  document.querySelector("textarea")!.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
  expect(link()).toBeNull();
});

test("an offer that cannot be made says why", async () => {
  await show("Offer that action first.");
  expect(document.body.textContent).toContain("Offer that action first.");
  expect(button("Open GitHub")).toBeUndefined();
});
