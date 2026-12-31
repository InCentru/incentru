// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import PrivacyPreview from "../src/parts/PrivacyPreview.svelte";
import { changed, p, runPreview, stopPreview, type Sample } from "../src/places/privacy.svelte";

const invented = { example: { name: "Ada Example", password: "example-password" }, masked: { name: "[name 1]" } };
const person = (cn: string) => ({ cn, department: "Legal", jpegPhoto: { not_text: "a photo, 6 KB" }, memberOf: ["Everyone", "Legal", "Sales", "Projects"] });
let answer: () => Response | Promise<Response>;
let asked: string[] = [];
let home: object | undefined;

async function open(people = true): Promise<HTMLElement> {
  asked = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    asked.push(path);
    if (path.endsWith("/sample")) return answer();
    if (path !== "/api/masking/preview") return Response.json({});
    const { record } = JSON.parse(String(init!.body));
    return Response.json(record ? { example: record, masked: { cn: "[name 1]", department: "Legal", memberOf: { count: 4, rows: ["[group 1]"] } } } : invented);
  });
  Object.assign(p, { systems: [{ name: "staff", connector: "ldap", people }], sel: "staff", sample: null, preview: null, ai: false, recordIdx: 0 });
  await runPreview();
  home = mount(PrivacyPreview, { target: document.body });
  flushSync();
  return document.body;
}
const settle = async () => {
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
};
const press = async (label: string) => {
  [...document.querySelectorAll("button")].find((b) => b.textContent!.trim() === label)!.click();
  await settle();
};
const said = () => document.querySelector("[role=status]")!.textContent!.replace(/\s+/g, " ").trim();
/** What a field shows, without what is swept away. */
const field = (name: string) => {
  const dd = [...document.querySelectorAll("dt")].find((d) => d.textContent === name)!.nextElementSibling!.cloneNode(true) as HTMLElement;
  dd.querySelectorAll("[aria-hidden]").forEach((x) => x.remove());
  return dd.textContent!.trim();
};
const sample = (over: Partial<Sample>) => Response.json({ people: true, took_ms: 312, records: [], ...over });

afterEach(() => {
  if (home) unmount(home);
  home = undefined;
  stopPreview();
  vi.unstubAllGlobals();
});

test("one person is read and shown as they are and as the AI gets them", async () => {
  await open();
  expect(said()).toBe("An invented person Until one of yours is read");
  let give = (_: Response) => {};
  answer = () => new Promise((ok) => (give = ok));
  await press("See it on one of your records");
  expect(said()).toMatch(/^Asking staff for one person/);
  give(sample({ records: [person("Ana Popescu"), person("Omar Haddad")] }));
  await settle();
  expect(said()).toBe("Read from staff in 0.3 s One of your people. Not kept, and not sent to any AI");
  expect([field("cn"), field("jpegPhoto"), field("memberOf")]).toEqual(["Ana Popescu", "a photo, 6 KB", "Everyone, Legal, Sales and 1 more"]);
  await press("Your AI");
  expect([field("cn"), field("department"), field("jpegPhoto"), field("memberOf")]).toEqual(["[name 1]", "Legal", "not sent", "[group 1] and 3 more"]);
  await press("On this computer");
  await press("Somebody else");
  expect(field("cn")).toBe("Omar Haddad");
  expect(asked.filter((path) => path.endsWith("/sample"))).toHaveLength(1);
});

test("without an answer the invented person stays, with what happened and what to do", async () => {
  await open();
  answer = () => sample({ problem: "staff did not answer in 10 seconds", advice: "Nothing is wrong with your settings.", details: "LDAP Result Code 200" });
  await press("See it on one of your records");
  expect(said()).toBe("staff did not answer in 10 seconds So this is still an invented person. Nothing is wrong with your settings.");
  expect(field("name")).toBe("Ada Example");
  expect(document.querySelector("details")!.open).toBe(false);
  expect(document.querySelector("details p")!.textContent).toBe("LDAP Result Code 200");
  expect([...document.querySelectorAll("a")].find((a) => a.textContent === "See what is wrong")!.getAttribute("href")).toBe("#connections/staff");
  answer = () => new Response('{"error":"It broke."}', { status: 500 });
  await press("Ask again");
  expect(said()).toMatch(/^staff could not be asked/);
  answer = () => sample({ records: [person("Ana Popescu")] });
  await press("Ask again");
  expect(field("cn")).toBe("Ana Popescu");
});

test("a system without people shows one of its records", async () => {
  await open(false);
  answer = () => sample({ people: false, records: [person("example.org"), person("example.com")] });
  await press("See it on one of your records");
  expect(said()).toContain("One of its records.");
  await press("Another one");
  expect(field("cn")).toBe("example.com");
});

test("a changed choice shows what the AI gets", async () => {
  await open();
  expect(field("name")).toBe("Ada Example");
  changed();
  flushSync();
  expect(field("name")).toBe("[name 1]");
  expect(field("password")).toBe("left out");
});
