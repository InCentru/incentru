// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Which incentru the app shows: the one on this computer, or a server the app is paired with.
// While a server is chosen, every request about systems, tasks, routines and the rest goes to it
// through this computer's incentru; requests about this app itself stay here.

import { N_ } from "./i18n";
import { SCREENS } from "./router";
import { phone } from "./session";
import type { Me } from "./types";

/** PairedServer is a server this app is paired with, as /api/servers lists it. */
export interface PairedServer {
  id: string;
  name: string;
  address: string;
  /** The server's key, in groups of four, to compare with what the server shows. */
  fingerprint: string;
  paired: string;
  last_seen?: string;
  reachable: boolean;
  /** How the app last reached the server: "direct" on the same network, or "relay". */
  via?: string;
  /** The host of the relay that reaches the server from other networks, when it has one. */
  relay?: string;
  /** "approve" when the server lets this app only see and decide changes. */
  rights?: string;
}

/** Chosen is the server shown, or null for this computer. */
export type Chosen = { id: string; name: string; rights?: string } | null;

// The choice lasts as long as the window: a new window starts on this computer.
const KEY = "incentru.server";

function read(): Chosen {
  try {
    const v = JSON.parse(sessionStorage.getItem(KEY) || "null");
    return v && typeof v.id === "string" && typeof v.name === "string"
      ? { id: v.id, name: v.name, rights: typeof v.rights === "string" ? v.rights : undefined }
      : null;
  } catch {
    return null;
  }
}

export const viewing = $state({
  server: read() as Chosen,
  /** The paired servers, once listed; empty until then. */
  servers: [] as PairedServer[],
});

/** onServer says a server is shown rather than this computer. */
export const onServer = () => viewing.server !== null && !phone();

/**
 * serverApprovesOnly says the server shown lets this app only see and decide changes, so the app
 * shows only those screens. The server enforces this itself; this only shapes the screens.
 */
export const serverApprovesOnly = () => {
  const shown = viewing.server;
  if (!shown || phone()) return false;
  return (viewing.servers.find((s) => s.id === shown.id)?.rights ?? shown.rights) === "approve";
};

/** approvalsOnly says the app shows only the changes waiting for approval and their details. */
export const approvalsOnly = () => phone() || serverApprovesOnly();

/** rights are what the person may do in the incentru shown, by the rules about who may do what. */
export const rights = $state({ now: {} as Partial<Me> });
// The server enforces the rules on every request; these only leave out what would be refused.
/** manages says they may change what the machine has: its systems, locks and settings. */
export const manages = () => !rights.now.rules || !!rights.now.manages;
/** keeps says they may use what is kept for the machine's own person: copies, reviews, own tasks. */
export const keeps = () => manages() || !!rights.now.here;
/** isTheirs says it is their own computer, with the runs of their own AI tools. */
export const isTheirs = () => !rights.now.rules || !!rights.now.here;
/** mayUse says the rules name them at all. */
export const mayUse = () => manages() || !!rights.now.named;
/** mayOpen says whether the person may see a screen. The settings of this app stay theirs. */
export function mayOpen(name: string): boolean {
  if (approvalsOnly() || name === "server" || name === "on" || (name === "settings" && !onServer())) return true;
  if (!mayUse()) return false;
  if (name === "settings") return manages();
  switch (SCREENS[name].needs) {
    case "manages": return manages();
    case "keeps": return keeps();
    case "theirs": return isTheirs();
  }
  return true;
}
/** whoseRights is where to ask what the person may do in the incentru shown. */
export const whoseRights = () => (viewing.server ? `/api/servers/${encodeURIComponent(viewing.server.id)}/api/me` : "/api/me");

/** ON_SERVER is what a button says it can't do while a server is shown. */
export const ON_SERVER = N_("Do this on the server itself.");

/** choose shows a server, or this computer when server is null. */
export function choose(server: Chosen): void {
  viewing.server = server && { id: server.id, name: server.name, rights: server.rights };
  try {
    if (server) sessionStorage.setItem(KEY, JSON.stringify(viewing.server));
    else sessionStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}

// These are about this app and this computer's own session, so they never go to a server.
const OWN = /^\/api\/(servers|session|me|link|settings\/language)(?=[/?]|$)/;

/** routed is where a request for path goes: to the chosen server, or here. */
export function routed(path: string): string {
  const server = viewing.server;
  if (!server || phone() || !path.startsWith("/api/") || OWN.test(path)) return path;
  return `/api/servers/${encodeURIComponent(server.id)}${path}`;
}
