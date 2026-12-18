// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { parse, PARTS, SCREENS } from "../src/lib/router";

test("each address shows its screen", () => {
  const shown = (hash: string) => {
    const r = parse(hash);
    return [r.name, r.arg, r.hash];
  };
  expect(shown("")).toEqual(["home", null, "#home"]);
  expect(shown("#nonsense/x")).toEqual(["home", null, "#home"]);
  expect(shown("#find/Priya%20Nair")).toEqual(["find", "Priya Nair", "#find"]);
  expect(shown("#person/0a1b2c3d4e5f6071")).toEqual(["person", "0a1b2c3d4e5f6071", "#person/0a1b2c3d4e5f6071"]);
  expect(shown("#connections")).toEqual(["systems", null, "#systems"]);
  expect(shown("#connections/Staff")).toEqual(["connections", "Staff", "#connections/Staff"]);
  expect(shown("#systems/Staff")).toEqual(["connections", "Staff", "#connections/Staff"]);
  expect(shown("#connect")).toEqual(["connect", null, "#connect"]);
  expect(shown("#connect/website")).toEqual(["connect", "website", "#connect/website"]);
  expect(shown("#health")).toEqual(["health", null, "#health"]);
  expect(shown("#what-ai-sees/Staff")).toEqual(["privacy", "Staff", "#privacy/Staff"]);
  expect(shown("#machine/update")).toEqual(["settings", "update", "#settings/update"]);
  expect(shown("#activity/waiting")).toEqual(["activity", "waiting", "#activity/waiting"]);
  expect(shown("#approvals")).toEqual(["approvals", null, "#approvals"]);
  expect(shown("#approvals/abcd2345")).toEqual(["approvals", "abcd2345", "#approvals/abcd2345"]);
  expect(SCREENS.activity.old).toBeUndefined();
  expect(shown("#sessions/abcd2345/12")).toEqual(["sessions", "abcd2345/12", "#sessions/abcd2345/12"]);
  expect(shown("#find/50%")).toEqual(["find", "50%", "#find"]);
  expect(shown("#task/recipe%3Asomeone_leaving")).toEqual(["task", "recipe:someone_leaving", "#task/recipe%3Asomeone_leaving"]);
  expect(shown("#run/0a1b2c3d")).toEqual(["run", "0a1b2c3d", "#run/0a1b2c3d"]);
  expect(shown("#routine/new")).toEqual(["routine", "new", "#routine/new"]);
  expect(shown("#routines")).toEqual(["routines", null, "#routines"]);
});

test("a phone sees only the waiting changes", () => {
  expect(parse("#approvals/abcd2345", true).arg).toBe("abcd2345");
  for (const hash of ["", "#home", "#settings", "#approvals/../x"]) expect(parse(hash, true).hash).toBe("#approvals");
});

test("every screen an incentru:// link may open is here", () => {
  const go = readFileSync("../../applink/applink.go", "utf8");
  const list = /var Screens = map\[string\]bool\{([^}]*)\}/.exec(go)![1];
  const names = [...list.matchAll(/"([a-z-]+)": true/g)].map((m) => m[1]);
  expect(names.length).toBeGreaterThan(10);
  for (const name of names) expect(SCREENS, name).toHaveProperty(name);
});

test("every old screen is served and every chip has a screen", () => {
  const registered = ["what-ai-sees", "ai-tools", "machine", "data", "cloud", "connect", "start", "health"]
    .map((f) => readFileSync(`../web/old/screens/${f}.js`, "utf8")).join("\n");
  for (const { old } of Object.values(SCREENS)) {
    if (old) expect(registered).toMatch(new RegExp(`Screens(\\.${old}|\\["${old}"\\]) =`));
  }
  for (const part of Object.values(PARTS).flat()) expect(SCREENS).toHaveProperty(part.name);
});
