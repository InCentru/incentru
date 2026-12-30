// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The app's addresses. They stay behind the #, because one-time links, the tray and incentru://
// links use them. This table is the only place that says which screen an address shows.

import { N_ } from "./i18n";

export type Place = "tasks" | "waiting" | "activity" | "systems" | "settings";

export interface Screen {
  /** The place lit in the menu. */
  place: Place;
  title: string;
  /** Who it is for when there are rules about who may do what: see target.svelte.ts. */
  needs?: "manages" | "keeps" | "theirs";
}

export const SCREENS: Record<string, Screen> = {
  find: { place: "systems", title: N_("Find") },
  people: { place: "systems", title: N_("Who has access") },
  reviews: { place: "systems", title: N_("Access reviews"), needs: "keeps" },
  review: { place: "systems", title: N_("Access review"), needs: "keeps" },
  // An address and a window's title stay in the browser's history, on the disk: these two never
  // name who or what the page shows.
  person: { place: "systems", title: N_("Person") },
  thing: { place: "systems", title: N_("Details") },
  copy: { place: "tasks", title: N_("Copy safely"), needs: "keeps" },
  tasks: { place: "tasks", title: N_("Tasks") },
  script: { place: "tasks", title: N_("Start from a script"), needs: "keeps" },
  task: { place: "tasks", title: N_("Task") },
  beside: { place: "tasks", title: N_("Beside the script"), needs: "keeps" },
  run: { place: "tasks", title: N_("Task") },
  "task-list": { place: "tasks", title: N_("Do it for a list") },
  list: { place: "tasks", title: N_("List") },
  "own-task": { place: "tasks", title: N_("Your task"), needs: "keeps" },
  "open-task": { place: "tasks", title: N_("Open a task from a file"), needs: "keeps" },
  checkups: { place: "tasks", title: N_("Check-ups"), needs: "keeps" },
  checkup: { place: "tasks", title: N_("Check-up"), needs: "keeps" },
  routines: { place: "tasks", title: N_("Tasks") },
  "by-hand": { place: "tasks", title: N_("Tasks") },
  routine: { place: "tasks", title: N_("Routine") },
  activity: { place: "activity", title: N_("Activity") },
  approvals: { place: "waiting", title: N_("Waiting for you") },
  sessions: { place: "activity", title: N_("Activity"), needs: "theirs" },
  systems: { place: "systems", title: N_("Systems") },
  connections: { place: "systems", title: N_("Systems") },
  connect: { place: "systems", title: N_("Add a system"), needs: "manages" },
  "add-sites": { place: "systems", title: N_("Add many websites"), needs: "manages" },
  clients: { place: "systems", title: N_("Clients"), needs: "manages" },
  client: { place: "systems", title: N_("Client"), needs: "manages" },
  health: { place: "settings", title: N_("Help"), needs: "manages" },
  settings: { place: "settings", title: N_("Settings") },
  privacy: { place: "settings", title: N_("Privacy"), needs: "manages" },
  "ai-tools": { place: "settings", title: N_("AI tools"), needs: "manages" },
  data: { place: "settings", title: N_("Your data"), needs: "manages" },
  server: { place: "settings", title: N_("Server and team") },
  cloud: { place: "settings", title: "InCentru Cloud", needs: "manages" },
  safety: { place: "settings", title: N_("Safety"), needs: "manages" },
  notifications: { place: "settings", title: N_("How to reach you"), needs: "manages" },
  start: { place: "tasks", title: N_("Setup"), needs: "manages" },
  // A page of a paired server, or of this computer, whichever the app shows now: see onPage.
  on: { place: "tasks", title: N_("On a server") },
};

// Other names for the same screens, which links may use.
export const MOVED: Record<string, string> = { home: "tasks", waiting: "approvals", "what-ai-sees": "privacy", machine: "settings" };

/** NEEDS_ARG are the screens that show nothing without the name of what they are about. */
export const NEEDS_ARG = new Set(["review", "person", "thing", "task", "beside", "run", "task-list", "list", "own-task", "checkup", "routine", "connections", "client", "on"]);

/** PARTS are the chips above the screens of a place that has several. */
export const PARTS: Partial<Record<Place, { name: string; label: string }[]>> = {
  tasks: [
    { name: "tasks", label: N_("All") },
    { name: "routines", label: N_("By themselves") },
    { name: "by-hand", label: N_("When you run them") },
  ],
  systems: [
    { name: "systems", label: N_("Connected") },
    { name: "people", label: N_("Who has access") },
  ],
};

/** UP is the screen above another one, which its bar leads back to. */
export const UP: Record<string, string> = {
  find: "systems", reviews: "people", review: "reviews", person: "find", thing: "find", copy: "tasks",
  script: "tasks", task: "tasks", beside: "tasks", run: "tasks", "task-list": "tasks", list: "activity", "own-task": "tasks", "open-task": "tasks",
  checkups: "tasks", checkup: "checkups", routine: "routines", approvals: "approvals", sessions: "activity",
  connections: "systems", connect: "systems", "add-sites": "systems", clients: "systems", client: "clients",
  health: "settings", privacy: "settings", "ai-tools": "settings", data: "settings", server: "settings", cloud: "settings",
  safety: "settings", notifications: "settings",
};

export interface Route {
  name: string;
  arg: string | null;
  /** The address as it should read. */
  hash: string;
}

/** ACCESS are the filters of who has access. An address may name one, and nothing else. */
export const ACCESS = ["left", "admins", "no_two_step", "unused", "off_elsewhere", "not_in_main"];

/** HERE stands for this computer where a link to a page on a server has the server's id. */
export const HERE = "here";

/**
 * onPage reads the argument of an "on" address, <server id>/<page> or here/<page>. It is null when
 * that names no server or no screen.
 */
export function onPage(arg: string | null): { server: string; page: string } | null {
  const m = /^([a-z2-7]{16}|here)\/(([a-z-]+)(?:\/.+)?)$/.exec(arg || "");
  return m && m[3] !== "on" && (Object.hasOwn(SCREENS, m[3]) || Object.hasOwn(MOVED, m[3])) ? { server: m[1], page: "#" + m[2] } : null;
}

function decode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

/** parse says which screen an address shows. A phone sees only the waiting changes. */
export function parse(hash: string, onlyApprovals = false): Route {
  const [first = "", ...rest] = hash.replace(/^#\/?/, "").split("/").filter(Boolean);
  if (onlyApprovals && !/^#approvals(\/[a-z2-7]{8})?$/.test(hash)) return { name: "approvals", arg: null, hash: "#approvals" };
  let name = Object.hasOwn(MOVED, first) ? MOVED[first] : first;
  if (!Object.hasOwn(SCREENS, name)) return { name: "tasks", arg: null, hash: "#tasks" };
  const arg = rest.join("/");
  if (name === "on") return onPage(arg) ? { name, arg, hash: "#on/" + arg } : { name: "tasks", arg: null, hash: "#tasks" };
  // A link may carry a search, which is often someone's name: it is read, and leaves the address.
  if (name === "find") return { name, arg: arg ? decode(arg) : null, hash: "#find" };
  if (name === "people" && !ACCESS.includes(arg)) return { name, arg: null, hash: "#people" };
  if (first === "home" || first === "waiting" || (name === "activity" && arg === "waiting")) {
    if (name === "activity") name = "approvals";
    return { name, arg: null, hash: "#" + name };
  }
  if (name === "connections" && !arg) name = "systems";
  if (name === "systems" && arg) name = "connections";
  if (name === "settings" && arg === "locks") return { name: "safety", arg: null, hash: "#safety" };
  return { name, arg: arg ? decode(arg) : null, hash: "#" + [name, ...rest].join("/") };
}

/** to is the address of a screen. */
export const to = (name: string, arg?: string) => "#" + name + (arg ? "/" + encodeURIComponent(arg) : "");
