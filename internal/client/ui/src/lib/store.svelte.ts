// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What every screen shares: where the person is, what the menu shows, and the answers the screens
// draw from.

import { tick } from "svelte";
import { get, post, put } from "./api";
import * as cache from "./cache";
import { chosenClient, EVERY, systemsOf, type Systems } from "./clients";
import { t } from "./i18n";
import { need, partOf } from "./parts.svelte";
import { parse, SCREENS, type Route } from "./router";
import { phone } from "./session";
import { approvalsOnly, choose, mayOpen, rights, viewing, whoseRights, type Chosen, type PairedServer } from "./target.svelte";
import type { AccessRow, FindItem, FindResult, FindStart, Me, Overview, TaskShown } from "./types";
import { holds } from "./unsaved";

/** Side is what the pane beside a page shows. title and line are what is known of it already. */
export interface Side {
  kind: "person" | "thing" | "system" | "task" | "routine" | "doing";
  id: string;
  title: string;
  line?: string;
  /** The check that runs, or ran, while the pane shows it. It only looks. */
  check?: Check;
}

/** Check is what a first look at a task or a routine found. */
export interface Check {
  busy: boolean;
  bad?: boolean;
  says: string[];
  results?: TaskShown[];
}

export const app = $state({
  /** "" while starting, "in" once signed in, "out" for the page that says how to open the Client. */
  phase: "" as "" | "in" | "out",
  gateError: "",
  route: { name: "tasks", arg: null, hash: "#tasks" } as Route,
  /** Goes up each time a screen must be drawn anew, also when the address stays the same. */
  routeId: 0,
  /** The address of the screen before this one, or "" when the app opened here. In memory only. */
  from: "",
  /** The title the screen shows, for the window's title. */
  title: "",
  /** Find lies over the page of route, which stays as it is underneath. */
  over: false,
  /** What the pane beside the page shows, or null. It may name a person, so it stays in memory. */
  side: null as Side | null,
  toast: null as { text: string; bad: boolean } | null,
});

// answers are kept whole while the window is open; cache.ts picks what outlives it. The object is
// replaced, never changed, so $state.raw is enough.
let held = $state.raw<cache.Answers>({});
export const answers = () => held;
export function keep(part: cache.Answers): void {
  held = { ...held, ...part };
  cache.save(held);
}
export const drawFromCache = () => {
  held = cache.load();
  picked = pickedBefore();
};

// The client whose systems Tasks, Waiting for you, Activity and Systems show. Only its id is kept on the
// disk, and only for this computer: a server's clients are others.
const CLIENT = "incentru.client.v1";
let picked = $state("");
function pickedBefore(): string {
  try {
    return (cache.allowed() && localStorage.getItem(CLIENT)) || EVERY;
  } catch {
    return EVERY;
  }
}
/** client is the choice: a client's id, or one of EVERY and NONE. */
export const client = (): string => chosenClient(picked, held.clients);
/** shownSystems are the systems of the client chosen, or null for every system. */
export const shownSystems = (): Systems => systemsOf(held.connections, client());
export function showClient(choice: string): void {
  picked = choice;
  if (!cache.allowed()) return;
  try {
    if (choice) localStorage.setItem(CLIENT, choice);
    else localStorage.removeItem(CLIENT);
  } catch {
    /* storage unavailable */
  }
}

/**
 * Finding is the search and what it found, so that coming back from a page finds it as it was. It
 * holds people's names, so it stays in memory.
 */
class Finding {
  text = $state("");
  /** The text the results answer; another one than text means they must be asked for again. */
  asked = $state("");
  all = $state.raw<FindResult | null>(null);
  /** Every row of the longest list so far: the people, or the things when there are only those. */
  rows = $state.raw<FindItem[]>([]);
  /** The row chosen, by its id. */
  chosen = $state("");
  /** The people ticked, in the order they were. */
  ticked = $state.raw<FindItem[]>([]);
  /** What is shown before anything is typed, as it was the last time. */
  start = $state.raw<FindStart | null>(null);

  clear() {
    this.text = this.asked = this.chosen = "";
    this.all = null;
    this.rows = this.ticked = [];
  }
}
export const finding = new Finding();

/** Looking is what the table of who has access is narrowed to. It stays in memory too. */
class Looking {
  text = $state("");
  system = $state("");
  /** Customers, subscribers and contacts are shown too. */
  outside = $state(false);
  /** The people ticked for a task, in the order they were. */
  ticked = $state.raw<AccessRow[]>([]);

  clear() {
    this.text = this.system = "";
    this.ticked = [];
    this.outside = false;
  }
}
export const looking = new Looking();
// The names searched for and the people ticked are in no address.
holds(() => looking.ticked.length > 0 || (app.over && !!finding.text) || finding.ticked.length > 0);

/** inSystem is the search for all that is in a system. */
export const inSystem = (system: string): string => `${t("system")}: ${system}`;

/** find looks for text, on Find. */
export function find(text: string): void {
  finding.clear();
  finding.text = text;
  location.hash = "#find";
}


let cleared = 0;
export function clearCache(): void {
  cleared++;
  held = {};
  app.side = null;
  if (under) under.side = null;
  showClient(EVERY);
  finding.clear();
  finding.start = null;
  looking.clear();
  cache.clear();
}

/** learnRights asks what the person may do in the incentru shown. */
export async function learnRights(): Promise<void> {
  const before = cleared;
  const got = await get<Me>(whoseRights());
  if (before === cleared) rights.now = got;
}

/**
 * view shows a server's incentru, or this computer's when server is null, starting at Tasks or at
 * page, an address. What the screens showed belongs to the other one, so it is dropped.
 */
export function view(server: Chosen, page = ""): void {
  choose(server);
  cleared++;
  rights.now = {};
  learnRights().catch(() => {});
  held = cache.load();
  picked = pickedBefore();
  finding.clear();
  finding.start = null;
  looking.clear();
  app.side = null;
  uncover();
  if (page) {
    replace(page);
    app.from = ""; // that screen was the other one's
  } else if (location.hash === "#tasks") void go();
  else location.hash = "#tasks";
}

/** replace shows page in place of the address there is, which Back then skips. */
export function replace(page: string): void {
  history.replaceState(history.state, "", location.pathname + page);
  void go();
}

/**
 * loadServers lists the servers this app is paired with. When the server shown is no longer one
 * of them, the app shows this computer again.
 */
export async function loadServers(): Promise<PairedServer[]> {
  const got = await get<{ servers: PairedServer[] | null }>("/api/servers");
  return listed(got.servers || []);
}

/** listed keeps the paired servers as the server answered with them. */
export function listed(servers: PairedServer[]): PairedServer[] {
  const before = approvalsOnly();
  viewing.servers = servers;
  const shown = viewing.server;
  if (shown) {
    const still = servers.find((s) => s.id === shown.id);
    if (!still) view(null, app.route.name === "on" ? app.route.hash : "");
    else if (still.name !== shown.name || still.rights !== shown.rights) choose(still);
  }
  // The server may have given this app other rights: show the screens they allow.
  if (approvalsOnly() !== before) void go();
  return servers;
}

/**
 * ask asks for one part and keeps the answer, unless everything was cleared while it was on its
 * way: a slow answer must not bring back what was deleted.
 */
export async function ask<K extends keyof cache.Answers>(part: K, path: string): Promise<NonNullable<cache.Answers[K]>> {
  const before = cleared;
  const got = await get<NonNullable<cache.Answers[K]>>(path);
  if (before === cleared) keep({ [part]: got });
  return got;
}

export const overview = (): Overview | undefined => held.overview;
/** waitingNow is how many things wait for the person. An older incentru on a server counts only the changes. */
export const waitingNow = (): number => held.overview?.waiting ?? held.overview?.approvals_pending ?? 0;
export const refreshOverview = (): Promise<Overview> => ask("overview", "/api/overview");

/** whileOpen does something again every ten seconds while someone looks at the app. */
export function whileOpen(again: () => void): () => void {
  const timer = setInterval(() => {
    if (document.visibilityState === "visible" && app.phase === "in") again();
  }, 10000);
  return () => clearInterval(timer);
}

/** loadPage loads the part of the app that has the screen shown, unless it is there or the person may not open it. */
export function loadPage(): Promise<void> | undefined {
  if (app.over) return mayOpen("find") ? need("find", () => app.over) : undefined;
  const part = partOf(app.route);
  return part && mayOpen(app.route.name) ? need(part, () => partOf(app.route) === part) : undefined;
}

// What the page under Find was like: it is put back when Find closes.
let under: { title: string; side: Side | null; at: number; focus: HTMLElement | null } | null = null;
function uncover(): void {
  app.over = false;
  under = null;
}

/** cover puts Find over the page. */
function cover(): void {
  if (app.over) return;
  under = { title: app.title, side: app.side, at: window.scrollY, focus: document.activeElement as HTMLElement | null };
  app.over = true;
  app.side = null;
  app.title = t(SCREENS.find.title);
  void loadPage();
  window.scrollTo(0, 0);
}

/** back shows the page under Find again, with what was open there. */
async function back(): Promise<void> {
  const was = under;
  uncover();
  app.side = was?.side || null;
  app.title = was?.title || t(SCREENS[app.route.name].title);
  await tick();
  window.scrollTo(0, was?.at || 0);
  if (!app.side) (was?.focus?.isConnected && was.focus !== document.body ? was.focus : document.getElementById("title"))?.focus({ preventScroll: true });
}

/** leaveFind goes back to where the person was: Tasks, when the app opened with Find. */
export function leaveFind(): void {
  if (history.state?.first) replace("#tasks");
  else history.back();
}

/** go shows the screen at the window's address. */
export async function go(): Promise<void> {
  const before = app.over ? "#find" : app.route.hash;
  // Before the first page there is none of the app to go back to.
  if (!app.routeId) history.replaceState({ ...history.state, first: true }, "");
  let next = parse(location.hash, phone());
  // A link to another server is followed also from a server that only allows approvals.
  if (next.name !== "on") next = parse(location.hash, approvalsOnly());
  if (next.hash !== location.hash) history.replaceState(history.state, "", location.pathname + next.hash);
  if (next.name === "find") {
    if (next.arg !== null) finding.text = next.arg;
    // With no page under it yet, that is Tasks.
    if (!app.routeId) app.routeId++;
    if (app.over) void loadPage();
    else cover();
    return;
  }
  if (app.over && under && next.hash === app.route.hash) return back();
  uncover();
  if (before !== next.hash && !before.startsWith("#on/")) app.from = app.routeId ? before : "";
  app.route = next;
  if (before !== next.hash) app.side = null;
  app.title = t(SCREENS[next.name].title);
  const id = ++app.routeId;
  const loading = loadPage();
  // After moving to another screen, someone using a keyboard or a screen reader starts at its
  // title.
  const moved = id > 1 && before !== next.hash;
  const top = async () => {
    await tick();
    document.getElementById("title")?.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  };
  if (moved) await top();
  if (!loading) return;
  await loading;
  await tick();
  // The title that had the focus is gone with the stand-in page. Someone who moved on meanwhile, to
  // the menu or to Find or do, stays there.
  const on = document.activeElement;
  if (moved && app.routeId === id && (!on || on === document.body)) await top();
}
/** redraw draws the same screen again, with new answers. */
export const redraw = () => {
  app.routeId++;
};

/** tryCompany adds the made-up company's systems, with invented people and tickets. */
export async function tryCompany(): Promise<void> {
  await post("/api/demo/start");
  clearCache();
  void refreshOverview().catch(() => {});
}

/** search opens Find with nothing typed, or goes to its box when it is open. */
export function search(): void {
  if (approvalsOnly()) return;
  if (app.over) {
    const box = document.getElementById("find") as HTMLInputElement | null;
    box?.focus();
    box?.select();
    return;
  }
  finding.clear();
  location.hash = "#find";
}
/** openSide shows a person, a thing or anything else beside the page. */
export function openSide(what: Side): void {
  app.side = what;
}

let timer: ReturnType<typeof setTimeout>;
/** toast shows a short message; a bad one stays longer and is read out at once. */
export function toast(text: string, bad = false): void {
  app.toast = { text, bad };
  clearTimeout(timer);
  timer = setTimeout(() => (app.toast = null), bad ? 10000 : 5000);
}

/** setPaused pauses or resumes AI access and draws the screen again. */
export async function setPaused(paused: boolean): Promise<void> {
  await put("/api/pause", { paused });
  toast(paused ? t("AI access is paused.") : t("AI access is on again."));
  await refreshOverview();
  redraw();
}
