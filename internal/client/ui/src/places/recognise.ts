// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Adding the systems found at an address: what is ticked, what one press does and the words on
// it. Kept apart from the screen so it can be tested.

import { tn } from "../lib/i18n";
import { canSignIn } from "../lib/signin";
import { freeName, siteName, WEBSITE } from "./systems";

/** FoundSystem is one system to add from an address, as POST /api/recognise gives it. */
export interface FoundSystem {
  key: string;
  name: string;
  logo?: string;
  /** Whether its integration is on this computer; otherwise it is brought first. */
  here?: boolean;
  /** The settings the address fills in. */
  set: Record<string, unknown>;
  /** The type of its sign-in, when one approval on the site's page is all that is left to do. */
  sign_in?: string;
  /** What that sign-in can and can't do, in a sentence. */
  sign_in_note?: string;
  /** Systems of the same group are served by the same approval. */
  group?: string;
  /** Why its button can't work at this site. */
  problem?: string;
  /** The name of the system already added for this address. */
  have?: string;
}

export interface Found {
  address: string;
  moved?: boolean;
  says: string;
  systems: FoundSystem[];
}

/** looksLikeAddress says whether what was typed is a web address rather than words to search for. */
export function looksLikeAddress(typed: string): boolean {
  const s = typed.trim();
  if (!s || /\s/.test(s)) return false;
  if (/^https?:\/\/[^/]/i.test(s)) return true;
  const host = s.split(/[/?#]/)[0];
  return /^(localhost|\d{1,3}(\.\d{1,3}){3}|([\p{L}\p{N}]([\p{L}\p{N}-]*[\p{L}\p{N}])?\.)+\p{L}[\p{L}\p{N}-]+)(:\d{1,5})?$/iu.test(host);
}

/** Way is what adding a system takes: nothing more, one approval on the site's page, or its form. */
export type Way = "now" | "approve" | "form";

export function way(s: FoundSystem): Way {
  if (s.key === WEBSITE) return "now";
  const button = !!s.sign_in && !s.problem && canSignIn({ sign_in_type: s.sign_in, sign_in_anywhere: s.sign_in === "nextcloud" });
  return button ? "approve" : "form";
}

/** ticked are the systems one press adds unless the person unticks them: all that need no form and are not there yet. */
export const ticked = (systems: FoundSystem[]): string[] => systems.filter((s) => !s.have && way(s) !== "form").map((s) => s.key);

/** Press is what one press does. */
export interface Press {
  now: FoundSystem[];
  /** The systems one approval serves, the one that signs in first. A second approval takes another press: a browser opens one page for each. */
  approve: FoundSystem[];
}

export function press(systems: FoundSystem[], picked: string[]): Press {
  const chosen = systems.filter((s) => picked.includes(s.key) && !s.have);
  const sign = chosen.filter((s) => way(s) === "approve");
  return { now: chosen.filter((s) => way(s) === "now"), approve: sign.filter((s) => s.group === sign[0].group) };
}

/** pressWords are the words on the button. */
export function pressWords(p: Press): string {
  const n = p.now.length + p.approve.length;
  if (p.approve.length) return tn(n, "Sign in and add it", "Sign in and add {n} systems", { n });
  return tn(n || 1, "Add it", "Add {n} systems", { n });
}

/** nameFor is the name a system gets: a website is called by its host, others by what they are. */
export function nameFor(s: FoundSystem, address: string, taken: string[]): string {
  if (s.key !== WEBSITE) return freeName(s.key, taken);
  let host = "";
  try {
    host = new URL(address).hostname.replace(/^\[|\]$/g, "");
  } catch {
    /* no host to call it by */
  }
  return freeName(siteName(host), taken);
}
