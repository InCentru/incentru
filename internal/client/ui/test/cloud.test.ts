// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { expect, test, vi } from "vitest";
import Cloud from "../src/places/Cloud.svelte";
import { clearCache } from "../src/lib/store.svelte";

test("sharing system names starts off and can be turned off again after joining", async () => {
  let enrolled = false;
  let shared = false;
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    if (path === "/api/overview") return Response.json({ enrolled });
    if (path === "/api/join") {
      shared = JSON.parse(String(init.body)).tell_systems;
      enrolled = true;
    }
    if (path === "/api/node/systems" && init.method === "PUT") shared = JSON.parse(String(init.body)).on;
    return Response.json({ systems_told: shared });
  });
  const page = mount(Cloud, { target: document.body });
  try {
    await vi.waitFor(() => expect(document.querySelector("#join")).toBeTruthy());
    const checkbox = document.querySelector<HTMLInputElement>('input[aria-describedby="systems-help"]')!;
    expect(checkbox.checked).toBe(false);
    checkbox.click();
    const key = document.querySelector<HTMLInputElement>('input[type="password"]')!;
    key.value = "example";
    key.dispatchEvent(new Event("input"));
    flushSync();
    document.querySelector<HTMLButtonElement>('section[aria-labelledby="join"] button')!.click();
    const buttons = () => document.querySelectorAll<HTMLButtonElement>('section[aria-labelledby="share-systems"] button');
    await vi.waitFor(() => expect(buttons()[0]?.getAttribute("aria-pressed")).toBe("true"));
    expect(shared).toBe(true);
    buttons()[1]!.click();
    await vi.waitFor(() => expect(buttons()[1]?.getAttribute("aria-pressed")).toBe("true"));
    expect(shared).toBe(false);
  } finally {
    await unmount(page);
    clearCache();
    vi.unstubAllGlobals();
  }
});
