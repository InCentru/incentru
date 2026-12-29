// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { MOVED, onPage, parse, PARTS, SCREENS } from "../src/lib/router";
import { appLink, keepAfter, readLink, takeAfter } from "../src/lib/session";

test("each address shows its screen", () => {
  const shown = (hash: string) => {
    const r = parse(hash);
    return [r.name, r.arg, r.hash];
  };
  expect(shown("")).toEqual(["tasks", null, "#tasks"]);
  expect(shown("#nonsense/x")).toEqual(["tasks", null, "#tasks"]);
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
  for (const old of ["#activity/waiting", "#waiting"]) expect(shown(old)).toEqual(["approvals", null, "#approvals"]);
  expect(shown("#activity/routines")).toEqual(["activity", "routines", "#activity/routines"]);
  expect(shown("#approvals")).toEqual(["approvals", null, "#approvals"]);
  expect(shown("#approvals/abcd2345")).toEqual(["approvals", "abcd2345", "#approvals/abcd2345"]);
  expect(shown("#sessions/abcd2345/12")).toEqual(["sessions", "abcd2345/12", "#sessions/abcd2345/12"]);
  expect(shown("#find/50%")).toEqual(["find", "50%", "#find"]);
  expect(shown("#task/recipe%3Asomeone_leaving")).toEqual(["task", "recipe:someone_leaving", "#task/recipe%3Asomeone_leaving"]);
  expect(shown("#run/0a1b2c3d")).toEqual(["run", "0a1b2c3d", "#run/0a1b2c3d"]);
  expect(shown("#routine/new")).toEqual(["routine", "new", "#routine/new"]);
  expect(shown("#routines")).toEqual(["routines", null, "#routines"]);
});

test("a link to a page on a server names the server and the page", () => {
  const id = "abcdefgh234567ab";
  expect(parse(`#on/${id}/approvals/k3m9p2xq`)).toEqual({ name: "on", arg: `${id}/approvals/k3m9p2xq`, hash: `#on/${id}/approvals/k3m9p2xq` });
  expect(onPage(`${id}/sessions/abcd2345/1`)).toEqual({ server: id, page: "#sessions/abcd2345/1" });
  expect(onPage(`${id}/task/written:abcd2345`)).toEqual({ server: id, page: "#task/written:abcd2345" });
  expect(onPage("here/approvals/k3m9p2xq")).toEqual({ server: "here", page: "#approvals/k3m9p2xq" });
  for (const bad of ["", "/x", `/${id}`, "/ABCDEFGH234567AB/home", "/abcd/home", `/${id}/nowhere`, `/${id}/on/${id}/home`]) {
    expect(parse("#on" + bad).hash, bad).toBe("#tasks");
  }
  expect(parse(`#on/${id}/settings`, true).hash).toBe("#approvals");
});

test("a link to a page on a server opens the app and outlives signing in", () => {
  const hash = "#on/abcdefgh234567ab/sessions/abcd2345/1";
  expect(appLink(hash)).toBe("incentru://on/abcdefgh234567ab/sessions/abcd2345/1");
  expect(appLink("#on/here/approvals/abcd2345")).toBe("");
  expect(readLink("#t=x&page=on/here/task/written:abcd2345")).toEqual({ token: "x", page: "#on/here/task/written:abcd2345" });
  location.hash = hash;
  keepAfter();
  expect(takeAfter()).toBe(hash);
  expect(takeAfter()).toBeNull();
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
  for (const name of names) expect({ ...SCREENS, ...MOVED }, name).toHaveProperty(name);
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

// Every screen version 0.4.4 had, which links in answers of AI tools and in notifications name.
const LAST = ("home find people reviews review person thing copy tasks task run task-list list own-task open-task checkups checkup routines routine "
  + "activity approvals sessions systems connections connect add-sites clients client health settings privacy ai-tools data server cloud safety notifications start").split(" ");
const NOW: Record<string, string> = { home: "tasks" };

test("every address of the last version still opens its screen, on a server too", () => {
  for (const name of LAST) {
    const to = NOW[name] || name;
    const arg = name === "home" || name === "systems" ? "" : "/abcd2345";
    expect(parse(`#${name}${arg}`).name, name).toBe(to);
    for (const where of ["abcdefgh234567ab", "here"]) {
      expect(onPage(`${where}/${name}${arg}`), name).toEqual({ server: where, page: `#${name}${arg}` });
      expect(parse(`#on/${where}/${name}${arg}`).name, name).toBe("on");
    }
  }
  expect(parse("#what-ai-sees").name).toBe("privacy");
  expect(parse("#machine").name).toBe("settings");
});
