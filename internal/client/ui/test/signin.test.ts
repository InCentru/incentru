// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError } from "../src/lib/api";
import { setScope } from "../src/lib/session";
import { canSignIn, signIn, Stopped } from "../src/lib/signin";
import type { ConnectorInfo } from "../src/lib/systemtypes";
import { choose } from "../src/lib/target.svelte";
import SystemForm from "../src/parts/SystemForm.svelte";

type Answer = { status?: number; body: unknown };
let asked: { url: string; body?: unknown }[] = [];
let answers: Record<string, Answer[]> = {};
const win = { location: { href: "" }, close: vi.fn() };

beforeEach(() => {
  vi.useFakeTimers();
  setScope("");
  choose(null);
  asked = [];
  answers = {};
  win.location.href = "";
  win.close.mockClear();
  vi.stubGlobal("BroadcastChannel", class { onmessage = null; close() {} });
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    asked.push({ url, body: init.body ? JSON.parse(String(init.body)) : undefined });
    const list = answers[url] ?? [];
    const a = (list.length > 1 ? list.shift() : list[0]) ?? { body: {} };
    return new Response(JSON.stringify(a.body), { status: a.status ?? 200, headers: { "Content-Type": "application/json" } });
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("a Nextcloud is asked until the person approved", async () => {
  answers = {
    "/api/sign-in/start": [{ body: { url: "https://cloud.example.org/flow", state: "s1", ask: true } }],
    "/api/sign-in/finish": [{ body: { waiting: true } }, { status: 502, body: { error: "Can't reach it" } }, { body: { handle: "h1" } }],
  };
  const done = signIn("nextcloud", "", { base_url: "https://cloud.example.org" }, win as unknown as Window);
  await vi.advanceTimersByTimeAsync(6500);
  expect(await done).toBe("h1");
  expect(win.location.href).toBe("https://cloud.example.org/flow");
  expect(asked.filter((a) => a.url === "/api/sign-in/finish")).toHaveLength(3);
});

test("a WordPress site's answer is finished with its state alone", async () => {
  answers = {
    "/api/sign-in/start": [{ body: { url: "https://example.org/wp-admin/authorize-application.php", state: "s2" } }],
    "/api/sign-in/s2": [{ body: { waiting: true } }, { body: { state: "s2", code: "", error: "", description: "" } }],
    "/api/sign-in/finish": [{ body: { handle: "h2" } }],
  };
  const done = signIn("wordpress", "", {}, win as unknown as Window, { also: ["woocommerce"] });
  await vi.advanceTimersByTimeAsync(2500);
  expect(await done).toBe("h2");
  expect(asked[0].body).toEqual({ connector: "wordpress", connection: "", set: {}, with: ["woocommerce"] });
  expect(asked.at(-1)!.body).toEqual({ state: "s2", code: "" });
});

test("the person can stop waiting", async () => {
  for (const ask of [true, false]) {
    answers = {
      "/api/sign-in/start": [{ body: { url: "https://example.org/x", state: "s3", ask } }],
      "/api/sign-in/s3": [{ body: { waiting: true } }],
      "/api/sign-in/finish": [{ body: { waiting: true } }],
    };
    const stop = new AbortController();
    const done = signIn("wordpress", "", {}, win as unknown as Window, { signal: stop.signal }).catch((e) => e);
    await vi.advanceTimersByTimeAsync(3000);
    stop.abort();
    await vi.advanceTimersByTimeAsync(3000);
    expect(await done).toBeInstanceOf(Stopped);
  }
});

test("a site without the button says so and closes the tab", async () => {
  answers = { "/api/sign-in/start": [{ status: 400, body: { error: "Too old", by_hand: true } }] };
  const e = await signIn("wordpress", "", {}, win as unknown as Window).catch((e) => e);
  expect(e).toBeInstanceOf(ApiError);
  expect(e.byHand).toBe(true);
  expect(win.close).toHaveBeenCalled();
});

test("the button needs this computer unless the system says otherwise", () => {
  vi.stubGlobal("location", { hostname: "192.0.2.7" });
  expect(canSignIn({ sign_in_type: "wordpress" })).toBe(false);
  expect(canSignIn({ sign_in_type: "nextcloud", sign_in_anywhere: true })).toBe(true);
  vi.stubGlobal("location", { hostname: "127.0.0.1" });
  expect(canSignIn({ sign_in_type: "wordpress" })).toBe(true);
});

test("a form signed in with the button needs none of the fields the button fills", async () => {
  answers = {
    "/api/sign-in/start": [{ body: { url: "https://example.org/x", state: "s4", ask: true } }],
    "/api/sign-in/finish": [{ body: { handle: "h4" } }],
  };
  const connector = {
    key: "wordpress", name: "WordPress", version: "1", verified: true, capabilities: [], actions: [],
    sign_in: "Sign in with WordPress", sign_in_type: "wordpress", sign_in_fields: ["username", "app_password"],
    fields: [
      { name: "base_url", type: "url", required: true, secret: false, default: "https://example.org" },
      { name: "username", type: "string", required: true, secret: false },
      { name: "app_password", type: "string", required: true, secret: true },
    ],
  } as unknown as ConnectorInfo;
  const form = mount(SystemForm, { target: document.body, props: { connector, mode: "new" } });
  expect(form.validate()).toBe(false);
  const done = form.signInNow(win as unknown as Window);
  await vi.advanceTimersByTimeAsync(2500);
  expect(await done).toBe(true);
  expect(form.validate()).toBe(true);
  expect(form.draft()).toEqual({ set: {}, secrets: {}, unset: [], sign_in: "h4" });
  await unmount(form);
});
