// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Signing in through a system's own page instead of pasting an access key. incentru prepares the
// sign-in and takes what the page sends back; the browser only ever holds a reference to it.
// While a server is chosen, the server prepares the sign-in, finishes it and keeps what it
// gives; this computer only receives the browser coming back from the system's page.
//
// A WordPress site and a Nextcloud make a password for incentru. Neither password reaches this
// page: it only learns that the person approved.

import { ApiError, getHere, post } from "./api";
import { t } from "./i18n";

interface Started {
  url: string;
  state: string;
  /** Nothing comes back through the browser: incentru is asked until the person approved. */
  ask?: boolean;
}

interface Back {
  state?: string;
  code?: string;
  error?: string;
  description?: string;
  waiting?: boolean;
}

interface DesktopApp {
  open?: (url: string) => void;
  front?: () => void;
}

/** SignsIn is what the button needs to know of a system. */
interface SignsIn {
  sign_in_type?: string;
  sign_in_anywhere?: boolean;
}

interface Options {
  /** More systems the same approval serves, such as the shop of a WordPress site. */
  also?: string[];
  /** Stops waiting for the person. */
  signal?: AbortSignal;
}

/** Stopped is what signIn throws when the person stopped waiting. */
export class Stopped extends Error {}

const WAIT = 10 * 60 * 1000;

const app = (): DesktopApp | undefined => (window as unknown as { incentruApp?: DesktopApp }).incentruApp;

/** canSignIn says whether the button works here: most systems send the browser back to this computer, so the page must be open on it. */
export function canSignIn(system?: SignsIn): boolean {
  return !!system?.sign_in_anywhere || ["127.0.0.1", "::1", "[::1]", "localhost"].includes(location.hostname);
}

/** makesPassword says whether the system makes a password for incentru, where others give an access key. */
export const makesPassword = (system: SignsIn): boolean => ["wordpress", "nextcloud"].includes(system.sign_in_type ?? "");

/** whatToDo is what the person does on the page that opened. */
export function whatToDo(system: SignsIn): string {
  if (system.sign_in_type === "wordpress") return t("Approve on the WordPress page, then come back here. That page stays as it is; you can close it.");
  if (system.sign_in_type === "nextcloud") return t("Allow it on the Nextcloud page, then come back here.");
  return app()?.open ? t("Finish signing in in your browser…") : t("Finish signing in on the page that opened…");
}

/** openWindow opens the tab for the sign-in page; call it inside the click, while the browser allows it. The desktop app needs none. */
export function openWindow(): Window | null {
  return app()?.open ? null : window.open("about:blank", "_blank");
}

/** signIn signs in to a system and returns a handle to what the sign-in gave, to send when the settings are saved. connection names a saved system signing in again, whose settings the sign-in then uses; it is empty for a new one. */
export async function signIn(
  connector: string,
  connection: string,
  set: Record<string, unknown>,
  win: Window | null,
  options: Options = {},
): Promise<string> {
  const { signal } = options;
  const desktop = app();
  const fail = (e: unknown) => {
    win?.close();
    throw e;
  };
  let started: Started;
  try {
    started = await post<Started>("/api/sign-in/start", { connector, connection, set, with: options.also });
  } catch (e) {
    return fail(e);
  }
  if (signal?.aborted) return fail(new Stopped());
  const open = () => {
    if (desktop?.open) desktop.open(started.url);
    else if (win) win.location.href = started.url;
    else window.open(started.url, "_blank");
  };
  if (started.ask) {
    open();
    const handle = await askUntilApproved(started.state, signal);
    desktop?.front?.();
    return handle;
  }
  const back = await new Promise<Back>((resolve, reject) => {
    let over = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const channel = new BroadcastChannel("incentru-sign-in");
    const end = (fn: () => void) => {
      if (over) return;
      over = true;
      clearTimeout(timer);
      channel.close();
      signal?.removeEventListener("abort", stop);
      fn();
    };
    const stop = () => end(() => reject(new Stopped()));
    signal?.addEventListener("abort", stop);
    channel.onmessage = (m) => {
      const d = (m.data || {}) as Back;
      if (d.state === started.state) end(() => resolve(d));
    };
    const until = Date.now() + WAIT;
    const ask = async () => {
      if (over) return;
      if (Date.now() > until) {
        end(() => reject(new ApiError(t("The sign-in took too long. Try again."))));
        return;
      }
      try {
        // The browser comes back to this computer, also while a server is chosen.
        const r = await getHere<Back>("/api/sign-in/" + encodeURIComponent(started.state));
        if (!r.waiting) {
          end(() => resolve(r));
          return;
        }
      } catch {
        /* asked again in a second */
      }
      if (!over) timer = setTimeout(ask, 1000);
    };
    timer = setTimeout(ask, 1000);
    open();
  });
  desktop?.front?.();

  if (back.error) {
    if (back.error === "access_denied") throw new ApiError(t("You cancelled the sign-in."));
    const err = new ApiError(t("The sign-in did not finish. Try again."));
    err.detail = back.error + (back.description ? ": " + back.description : "");
    throw err;
  }
  const r = await post<{ handle: string }>("/api/sign-in/finish", { state: back.state ?? started.state, code: back.code });
  return r.handle;
}

/** askUntilApproved asks every two seconds whether the person approved, and returns the handle. */
async function askUntilApproved(state: string, signal?: AbortSignal): Promise<string> {
  const until = Date.now() + WAIT;
  let missed = 0;
  while (Date.now() < until) {
    await new Promise((resolve) => setTimeout(resolve, 2000));
    if (signal?.aborted) throw new Stopped();
    try {
      const r = await post<{ handle?: string; waiting?: boolean }>("/api/sign-in/finish", { state });
      if (r.handle) return r.handle;
      missed = 0;
    } catch (e) {
      // A chosen server may be out of reach for a moment.
      if (++missed === 3) throw e;
    }
  }
  throw new ApiError(t("The sign-in took too long. Try again."));
}
