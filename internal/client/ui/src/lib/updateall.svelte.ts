// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Updating every integration at once. The incentru shown does the work, so it goes on when this
// window closes; here it is only started and followed. What is known is one for the whole app, so
// each place that shows it says the same.

import { api, get, post } from "./api";
import { t, tn } from "./i18n";
import { ask, refreshOverview, toast } from "./store.svelte";
import { manages, viewing } from "./target.svelte";

/** UpdateOffer is an integration with a newer version. */
export interface UpdateOffer {
  key: string;
  name: string;
  from: string;
  to: string;
  /** The connected systems that use it. */
  systems?: string[];
}

/** UpdateStay is an integration that updating everything leaves as it is. */
export interface UpdateStay {
  key: string;
  name: string;
  version: string;
  why: "needs_newer" | "withdrawn" | "chosen";
  newer?: string;
  reason?: string;
}

/** UpdateRun is one press of "Update everything"; without a state there is none. */
export interface UpdateRun {
  state?: "updating" | "testing" | "done";
  at?: number;
  of?: number;
  name?: string;
  done: UpdateOffer[];
  failed: (UpdateOffer & { message: string; detail?: string })[];
  broken: string[];
  problem?: string;
}

export interface UpdatesView {
  offers: UpdateOffer[];
  stays: UpdateStay[];
  problem?: string;
  run: UpdateRun;
}

const NONE: UpdatesView = { offers: [], stays: [], run: { done: [], failed: [], broken: [] } };
const PATH = "/api/integrations/updates";
const EVERY = 700; // between two looks at a run, in milliseconds

const place = () => viewing.server?.id || "";
const held = $state({ about: "", view: NONE });

/** updates is what is known of the incentru shown. */
export const updates = (): UpdatesView => (held.about === place() && manages() ? held.view : NONE);
export const goesOn = (run: UpdateRun): boolean => run.state === "updating" || run.state === "testing";
/** updating says a run goes on. */
export const updating = (): boolean => goesOn(updates().run);
/** updatedNow is the version the run brought an integration to, if it has. */
export const updatedNow = (key: string): string | undefined => updates().run.done.find((d) => d.key === key)?.to;

function take(from: string, view: UpdatesView): void {
  if (from !== place()) return; // another server is shown by now
  held.about = from;
  held.view = view;
}

/** lookForUpdates asks what can be updated. With refresh, incentru fetches the list of new versions now. */
export async function lookForUpdates(refresh = false): Promise<void> {
  if (!manages()) return;
  const from = place();
  try {
    take(from, await get<UpdatesView>(refresh ? PATH + "?refresh=1" : PATH));
  } catch {
    // An older incentru on a server doesn't know this, and then there is nothing to show.
    if (held.about !== from) take(from, NONE);
  }
  if (from === place() && updating()) void follow();
}

/** How many places show the run now. Without any, the person is told when it is done. */
let shown = 0;
export function showsRun(): () => void {
  shown++;
  return () => void shown--;
}
export const runIsShown = (): boolean => shown > 0;

let following: { place: string } | undefined;
async function follow(): Promise<void> {
  const from = place();
  if (following?.place === from) return;
  const mine = (following = { place: from });
  let missed = 0;
  while (following === mine && from === place()) {
    await new Promise((ok) => setTimeout(ok, EVERY * Math.min(1 + missed, 15)));
    let run: UpdateRun;
    try {
      run = await get<UpdateRun>(PATH + "/run");
      missed = 0;
    } catch {
      missed++; // incentru may be starting again, so it is asked less often until it answers
      continue;
    }
    if (following !== mine || from !== place()) break;
    held.view = { ...held.view, run };
    if (goesOn(run)) continue;
    following = undefined;
    if (!shown && run.state) toast(summary(run), !!run.problem || run.failed.length > 0);
    // What the systems now answer shows on Systems right away.
    refreshOverview().catch(() => {});
    ask("health", "/api/health").catch(() => {});
    ask("connectors", "/api/connectors").catch(() => {});
    await lookForUpdates();
    return;
  }
  if (following === mine) following = undefined;
}

/** updateEverything starts the run, or tries only the integration key again. While one goes on it starts nothing. */
export async function updateEverything(key = ""): Promise<void> {
  if (updating()) return;
  const from = place();
  try {
    const run = await post<UpdateRun>(PATH, { key });
    take(from, { ...updates(), run });
    if (from === place()) void follow();
  } catch (e) {
    toast((e as Error).message, true);
  }
}

/** closeRun drops what a run came to, once it was read. */
export async function closeRun(): Promise<void> {
  held.view = { ...held.view, run: NONE.run };
  await api("DELETE", PATH + "/run").catch(() => {});
}

/** newerWords says how many integrations have a newer version. */
export const newerWords = (n: number): string => tn(n, "{n} integration has a newer version", "{n} integrations have a newer version");

/** progress says where a run is. */
export function progress(run: UpdateRun): string {
  if (run.state === "testing") return t("Checking the systems that use them…");
  if (!run.at) return t("Getting the list of new versions…");
  return t("Updating {n} of {all}: {name}", { n: run.at, all: run.of || run.at, name: run.name || "" });
}

/** summary says in a sentence what a run came to. */
export function summary(run: UpdateRun): string {
  if (run.done.length) return tn(run.done.length, "{n} integration is updated.", "{n} integrations are updated.");
  return run.problem || (run.failed.length ? t("No integration was updated.") : t("Everything is up to date."));
}
