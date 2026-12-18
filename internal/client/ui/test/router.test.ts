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

test("every chip has a screen", () => {
  for (const part of Object.values(PARTS).flat()) expect(SCREENS).toHaveProperty(part.name);
});

test("links from the tray and the advice open their screens", () => {
  expect(parse("#settings/locks").name).toBe("safety");
  expect(parse("#settings/update")).toMatchObject({ name: "settings", arg: "update" });
  expect(parse("#machine").name).toBe("settings");
  expect(parse("#what-ai-sees").name).toBe("privacy");
  for (const name of ["safety", "notifications", "privacy", "ai-tools", "data", "cloud", "health", "start"]) expect(parse("#" + name).name).toBe(name);
  expect(parse("#start/quick")).toMatchObject({ name: "start", arg: "quick" });
});
