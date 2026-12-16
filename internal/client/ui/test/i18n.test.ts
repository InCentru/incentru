// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { afterEach, expect, test, vi } from "vitest";
import { t, tn, tx, useLanguage } from "../src/lib/i18n";

afterEach(async () => {
  vi.unstubAllGlobals();
  await useLanguage("en");
});

test("a text in the language chosen, with its plural forms and word order", async () => {
  const catalog = {
    "Hello {name}": "Salut {name}",
    "{n} changes": { one: "{n} modificare", few: "{n} modificări", other: "{n} de modificări" },
    "Run {command} in {place}": "În {place}, rulează {command}",
  };
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify(catalog)));
  await useLanguage("ro");
  expect(document.documentElement.lang).toBe("ro");
  expect(t("Hello {name}", { name: "Lena" })).toBe("Salut Lena");
  expect([1, 3, 25].map((n) => tn(n, "{n} change", "{n} changes"))).toEqual(["1 modificare", "3 modificări", "25 de modificări"]);
  expect(tx("Run {command} in {place}", { command: 1, place: 2 })).toEqual(["În ", 2, ", rulează ", 1]);
  expect(t("Not translated")).toBe("Not translated");
});

test("English needs no file", () => {
  expect(tn(1, "{n} change", "{n} changes")).toBe("1 change");
  expect(tn(0, "{n} change", "{n} changes")).toBe("0 changes");
});
