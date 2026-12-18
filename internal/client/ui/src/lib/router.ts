// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The app's addresses. They stay behind the #, because one-time links, the tray and incentru://
// links use them. This table is the only place that says which screen an address shows.

import { N_ } from "./i18n";

export type Place = "home" | "find" | "tasks" | "activity" | "systems" | "settings";

export interface Screen {
  /** The place lit in the menu. */
  place: Place;
  title: string;
  /** The screen of web/old that draws it, when it is one of those. */
  old?: string;
}

export const SCREENS: Record<string, Screen> = {
  home: { place: "home", title: N_("Home") },
  find: { place: "find", title: N_("Find") },
  // An address and a window's title stay in the browser's history, on the disk: these two never
  // name who or what the page shows.
  person: { place: "find", title: N_("Person") },
  thing: { place: "find", title: N_("Details") },
  copy: { place: "home", title: N_("Copy safely") },
  tasks: { place: "tasks", title: N_("Tasks") },
  task: { place: "tasks", title: N_("Task") },
  run: { place: "tasks", title: N_("Task") },
  routines: { place: "tasks", title: N_("Routines") },
  routine: { place: "tasks", title: N_("Routine") },
  activity: { place: "activity", title: N_("Activity"), old: "activity" },
  approvals: { place: "activity", title: N_("Approvals"), old: "approvals" },
  sessions: { place: "activity", title: N_("AI conversations"), old: "sessions" },
  systems: { place: "systems", title: N_("Systems") },
  connections: { place: "systems", title: N_("Systems") },
  connect: { place: "systems", title: N_("Add a system") },
  health: { place: "settings", title: N_("Help"), old: "health" },
  settings: { place: "settings", title: N_("Settings"), old: "settings" },
  privacy: { place: "settings", title: N_("Privacy"), old: "privacy" },
  "ai-tools": { place: "settings", title: N_("AI tools"), old: "ai-tools" },
  data: { place: "settings", title: N_("Your data"), old: "data" },
  server: { place: "settings", title: N_("Server and team") },
  cloud: { place: "settings", title: "InCentru Cloud", old: "cloud" },
  start: { place: "home", title: N_("Setup"), old: "start" },
};

// Other names for the same screens, which links may use.
const MOVED: Record<string, string> = { "what-ai-sees": "privacy", machine: "settings" };

/** PARTS are the chips above the screens of a place that has several. */
export const PARTS: Partial<Record<Place, { name: string; label: string }[]>> = {
  tasks: [
    { name: "tasks", label: N_("Do it now") },
    { name: "routines", label: N_("Runs by itself") },
  ],
  activity: [
    { name: "activity", label: N_("Everything") },
    { name: "approvals", label: N_("Waiting for you") },
    { name: "sessions", label: N_("AI conversations") },
  ],
  settings: [
    { name: "settings", label: N_("This computer") },
    { name: "privacy", label: N_("What your AI may see") },
    { name: "ai-tools", label: N_("AI tools") },
    { name: "data", label: N_("Your data") },
    { name: "server", label: N_("Server and team") },
    { name: "cloud", label: "InCentru Cloud" },
    { name: "health", label: N_("Help") },
  ],
};

export interface Route {
  name: string;
  arg: string | null;
  /** The address as it should read. */
  hash: string;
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
  if (!Object.hasOwn(SCREENS, name)) return { name: "home", arg: null, hash: "#home" };
  const arg = rest.join("/");
  // A link may carry a search, which is often someone's name: it is read, and leaves the address.
  if (name === "find") return { name, arg: arg ? decode(arg) : null, hash: "#find" };
  if (name === "connections" && !arg) name = "systems";
  if (name === "systems" && arg) name = "connections";
  return { name, arg: arg ? decode(arg) : null, hash: "#" + [name, ...rest].join("/") };
}

/** to is the address of a screen. */
export const to = (name: string, arg?: string) => "#" + name + (arg ? "/" + encodeURIComponent(arg) : "");
