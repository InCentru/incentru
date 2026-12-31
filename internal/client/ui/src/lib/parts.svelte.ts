// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The app is one script with Tasks and what every page shares, and one part for each group of the
// other pages. A part is loaded when one of its pages is opened, or before that while the window
// is idle.
//
// The names of the parts say nothing of their version. A window that was open while incentru was
// updated asks for the parts of its own build, which incentru no longer has; the window then loads
// again, once, and shows the same page.

import type { Component } from "svelte";
import type { Route } from "./router";
import { unsaved } from "./unsaved";

type Page = { default: Component<any> };
const PARTS = {
  find: (): Promise<Page> => import("../pages/Find.svelte"),
  run: (): Promise<Page> => import("../pages/Run.svelte"),
  activity: (): Promise<Page> => import("../pages/Activity.svelte"),
  systems: (): Promise<Page> => import("../pages/Systems.svelte"),
  people: (): Promise<Page> => import("../pages/People.svelte"),
  editors: (): Promise<Page> => import("../pages/Editors.svelte"),
  settings: (): Promise<Page> => import("../pages/Settings.svelte"),
  session: (): Promise<Page> => import("../pages/Session.svelte"),
  checkups: (): Promise<Page> => import("../pages/CheckUps.svelte"),
  script: (): Promise<Page> => import("../pages/FromScript.svelte"),
  first: (): Promise<Page> => import("../pages/First.svelte"),
  // What the list of tasks shows only once it is asked for.
  pane: (): Promise<Page> => import("../parts/TaskPane.svelte"),
  ready: (): Promise<Page> => import("../parts/ReadyRoutines.svelte"),
  // What a person's or a thing's page shows once it is there.
  differences: (): Promise<Page> => import("../parts/Differences.svelte"),
  // What stands beside any page.
  side: (): Promise<Page> => import("../parts/SideContent.svelte"),
};
export type Part = keyof typeof PARTS;

/** OF says which part has a screen. The screens that are not here are in the first script. */
const OF: Record<string, Part> = {
  task: "run", beside: "run", "task-list": "run", list: "run", run: "run", "open-task": "run", copy: "run",
  activity: "activity", approvals: "activity", sessions: "activity",
  systems: "systems", connections: "systems", connect: "systems", "add-sites": "systems", clients: "systems", client: "systems",
  find: "find", people: "people", reviews: "people", review: "people",
  routine: "editors", "own-task": "script",
  settings: "settings", safety: "settings", notifications: "settings", privacy: "settings", "ai-tools": "settings",
  data: "settings", server: "settings", cloud: "settings", health: "settings",
  checkups: "checkups", checkup: "checkups", script: "script", start: "first",
};

/** partOf is the part a page is in, or undefined for one in the first script. */
export const partOf = (route: Pick<Route, "name" | "arg">): Part | undefined =>
  route.name === "sessions" && route.arg ? "session" : OF[route.name];

/**
 * Why a page can't be shown: incentru does not answer, the page can't be loaded, or it can only be
 * loaded with the whole window, which holds work that is not saved.
 */
export type Trouble = "away" | "broken" | "unsaved";

export const parts = $state({ trouble: {} as Partial<Record<Part, Trouble>> });
let loaded = $state.raw<Partial<Record<Part, Component<any>>>>({});
/** pageOf is a part's component, once it is loaded. */
export const pageOf = (part: Part): Component<any> | undefined => loaded[part];

const coming = new Map<Part, Promise<void>>();

/** fetchPart loads a part. A part that could not be loaded is asked for again the next time. */
function fetchPart(part: Part): Promise<void> {
  let on = coming.get(part);
  if (!on) {
    on = PARTS[part]().then((page) => {
      loaded = { ...loaded, [part]: page.default };
      if (again() === part) again("");
    }).finally(() => coming.delete(part));
    coming.set(part, on);
  }
  return on;
}

// The part the window was loaded again for, so it does that once.
const AGAIN = "incentru.again";
/** again reads the part, or keeps it when given one. It is null when the window can't keep it. */
function again(part?: string): string | null {
  try {
    if (part !== undefined) sessionStorage.setItem(AGAIN, part);
    return sessionStorage.getItem(AGAIN) || "";
  } catch {
    return null;
  }
}

/** answers says whether incentru can be reached. Without it, a window loaded again would be empty. */
const answers = (): Promise<boolean> =>
  fetch("/", { method: "HEAD", cache: "no-store" }).then((r) => r.ok, () => false);

const needed = new Map<Part, Promise<void>>();

/**
 * need loads the part of the page that is open. It returns undefined when the page can be drawn at
 * once. current says whether the person is still on a page of that part once the answer is there.
 */
export function need(part: Part, current: () => boolean): Promise<void> | undefined {
  if (loaded[part]) return undefined;
  let on = needed.get(part);
  if (!on) {
    delete parts.trouble[part];
    on = fetchPart(part).catch(() => failed(part, current)).finally(() => needed.delete(part));
    needed.set(part, on);
  }
  return on;
}

async function failed(part: Part, current: () => boolean): Promise<void> {
  const there = await answers();
  if (!current()) return;
  if (!there) parts.trouble[part] = "away";
  else if (unsaved()) parts.trouble[part] = "unsaved";
  // Loaded again for this part already, or a window that can't remember that it was.
  else if (again() === part || again(part) !== part) parts.trouble[part] = "broken";
  else location.reload();
}

/** loadAgain loads the window again, unless incentru does not answer. */
export async function loadAgain(part: Part): Promise<void> {
  if (await answers()) location.reload();
  else parts.trouble[part] = "away";
}

/**
 * loadAhead loads parts one after another while the window has nothing else to do. It stops at the
 * first that can't be loaded: opening its page says what is wrong. It returns how to stop it.
 */
export function loadAhead(which: Part[]): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout>;
  let idle = 0;
  const left = which.filter((part) => !loaded[part]);
  const next = () => {
    const part = left.shift();
    if (!stopped && part) fetchPart(part).then(wait, () => {});
  };
  // WebKit has no requestIdleCallback.
  const wait = () => {
    if (stopped || !left.length) return;
    if ("requestIdleCallback" in window) idle = requestIdleCallback(next, { timeout: 2000 });
    else timer = setTimeout(next, 200);
  };
  timer = setTimeout(wait, 500);
  return () => {
    stopped = true;
    clearTimeout(timer);
    window.cancelIdleCallback?.(idle);
  };
}

/** partsFor are the parts that have a page open(name) allows, those most likely opened next first. */
export const partsFor = (open: (name: string) => boolean): Part[] =>
  (Object.keys(PARTS) as Part[]).filter((part) => part === "pane" || part === "ready" || part === "side" ? open("tasks") : Object.keys(OF).some((name) => (OF[name] === part || (part === "session" && name === "sessions")) && open(name)));
