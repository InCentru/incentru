// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What this browser may do: the session from a one-time link, and how far it reaches.

const SESSION = "incentru-session";
// AFTER keeps a link to an AI conversation or a waiting change that was opened without a session,
// to go to once a one-time link is used.
const AFTER = "incentru.after";
// PHONE remembers that this browser could only approve changes, so the page it shows once signed
// out says where to get a new code.
const PHONE = "incentru.phone";

declare global {
  interface Window {
    /** "" for everything, "approvals" for a phone that may only approve changes. */
    incentruScope?: string;
    /** Set by the incentru app's own window. */
    incentruApp?: { signIn(): void; open(url: string): void; front?(): void };
  }
}

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function write(key: string, value: string | null): void {
  try {
    if (value) localStorage.setItem(key, value);
    else localStorage.removeItem(key);
  } catch {
    /* storage unavailable */
  }
}

// The session is kept in localStorage, so a link to the Client opened in another tab is signed in
// while this Client runs; each start of the Client issues a new one.
export const getSession = () => read(SESSION);
export const setSession = (v: string | null) => write(SESSION, v);

/**
 * phone says this device was signed in with a code from "Approve from your phone": it gets only
 * the waiting changes, with no menu. The server enforces the same limit on every request.
 */
export const phone = () => window.incentruScope === "approvals";
export const wasPhone = () => read(PHONE) === "1";

export function setScope(scope: string): void {
  window.incentruScope = scope;
  write(PHONE, phone() ? "1" : null);
  document.body.classList.toggle("phone", phone());
}

/** elsewhere says this page was opened from another device, at the Client's other address. */
export const elsewhere = () => location.hostname !== "127.0.0.1" && location.hostname !== "localhost";

export function keepAfter(): void {
  if (/^#(on\/[a-z2-7]{16}\/)?(sessions|approvals)\//.test(location.hash)) write(AFTER, location.hash);
}
export function takeAfter(): string | null {
  const h = read(AFTER);
  write(AFTER, null);
  return h && /^#(on\/[a-z2-7]{16}\/)?(sessions\/[a-z2-7]{8}(\/\d+)?|approvals\/[a-z2-7]{8})$/.test(h) ? h : null;
}

/** appLink is the link that opens the page the address names in the incentru app, or "" when it names none. */
export function appLink(hash: string): string {
  return /^#(on\/[a-z2-7]{16}\/)?(?!on\/)[a-z][a-z-]{0,30}(\/[a-z0-9][a-z0-9_:-]{0,63}){0,3}$/.test(hash) ? "incentru://" + hash.slice(1) : "";
}

/** readLink takes a one-time link's token and the page it names from the part after the #. */
export function readLink(hash: string): { token: string; page: string } | null {
  const m = /(?:^#|&)t=([^&]*)/.exec(hash);
  if (!m) return null;
  const page = /&page=([a-z0-9-]+(?:\/[a-z0-9_:-]+)*)(?:&|$)/.exec(hash);
  let token = m[1];
  try {
    token = decodeURIComponent(token);
  } catch {
    /* not written by incentru: refused like any other wrong link */
  }
  return { token, page: page ? "#" + page[1] : "" };
}
