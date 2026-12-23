// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { useLanguage } from "../src/lib/i18n";
import { clearCache } from "../src/lib/store.svelte";
import Activity from "../src/places/Activity.svelte";
import { sessionWords, usageText, usageWords } from "../src/places/usage";

const usage = { days: 30, tasks: 2, routines: 25, tokens: 24000, per_job: 890 };
let screen: object | undefined;

afterEach(async () => {
  if (screen) unmount(screen);
  screen = undefined;
  clearCache();
  vi.unstubAllGlobals();
  await useLanguage("en");
});

test("the jobs done without AI, in English", () => {
  const w = usageWords(usage);
  expect(w.line).toBe("In the last 30 days, incentru did 27 jobs without AI. Asking an AI tool each time would have used about 24,000 tokens.");
  expect(w.more[0]).toBe("2 tasks you ran. 25 jobs by routines, each routine counted once a day at most.");
  expect(w.more[1]).toContain("This is an estimate: 890 tokens for each job");
  expect(usageWords({ ...usage, tasks: 1, routines: 0, tokens: 890 }).more[0]).toBe("1 task you ran.");
  expect(usageText(usage).split("\n")).toEqual([w.line, ...w.more]);
});

test("a session's text", () => {
  const w = sessionWords({ read: 99000, sent: 12000, start: 8100 });
  expect(w.line).toBe("incentru read about 99,000 characters from your systems. About 12,000 reached your AI.");
  expect(w.more[0]).toContain("about 8,100 characters");
});

test("the same in Romanian", async () => {
  vi.stubGlobal("fetch", async () => new Response(readFileSync("../../i18n/ro.json", "utf8")));
  await useLanguage("ro");
  expect(usageWords(usage).line).toBe("În ultimele 30 de zile, incentru a făcut 27 de treburi fără AI. Dacă ai fi cerut de fiecare dată unui instrument AI, s-ar fi folosit cam 24.000 de tokeni.");
  expect(usageWords({ ...usage, tasks: 1, routines: 3 }).more[0]).toBe("O sarcină rulată de tine. 3 treburi făcute de rutine, fiecare rutină numărată cel mult o dată pe zi.");
  expect(sessionWords({ read: 99000, sent: 12000, start: 8100 }).line).toBe("incentru a citit cam 99.000 de caractere din sistemele tale. La AI au ajuns cam 12.000.");
});

async function activity(answer: unknown): Promise<string[]> {
  const asked: string[] = [];
  vi.stubGlobal("fetch", async (path: string) => {
    asked.push(path);
    return new Response(JSON.stringify(path === "/api/ai-usage" ? answer : path.startsWith("/api/approvals") ? { changes: [] } : null));
  });
  screen = mount(Activity, { target: document.body });
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  return asked;
}

test("Activity shows the line on Everything only, and nothing when there is nothing to say", async () => {
  await activity(usage);
  expect(document.body.querySelector(".usage summary")?.textContent).toContain("27 jobs without AI");
  [...document.body.querySelectorAll("button")].find((b) => b.textContent?.trim() === "By you")!.click();
  flushSync();
  expect(document.body.querySelector(".usage")).toBeNull();
  unmount(screen!);
  await activity(null);
  expect(document.body.querySelector(".usage")).toBeNull();
});

test("a paired phone is not asked for it", async () => {
  window.incentruScope = "approvals";
  try {
    expect(await activity(usage)).not.toContain("/api/ai-usage");
    expect(document.body.querySelector(".usage")).toBeNull();
  } finally {
    delete window.incentruScope;
  }
});
