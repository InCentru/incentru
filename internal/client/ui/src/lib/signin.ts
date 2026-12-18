// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Signing in through a system's own page instead of pasting an access key. incentru prepares the
// sign-in and takes what the page sends back; the browser only ever holds a reference to it.

import { ApiError, get, post } from "./api";
import { t } from "./i18n";
import { ON_SERVER, onServer } from "./target.svelte";

interface Started {
  url: string;
  state: string;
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
}

const app = (): DesktopApp | undefined => (window as unknown as { incentruApp?: DesktopApp }).incentruApp;

/** canSignIn says whether the page is open on this computer, the only place the system's sign-in page can send the browser back to. */
export function canSignIn(): boolean {
  return ["127.0.0.1", "::1", "[::1]", "localhost"].includes(location.hostname);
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
): Promise<string> {
  const desktop = app();
  const fail = (e: unknown) => {
    win?.close();
    throw e;
  };
  // The system's page sends the browser back to the machine the sign-in started on.
  if (onServer()) return fail(new ApiError(t(ON_SERVER)));
  let started: Started;
  try {
    started = await post<Started>("/api/sign-in/start", { connector, connection, set });
  } catch (e) {
    return fail(e);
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
      fn();
    };
    channel.onmessage = (m) => {
      const d = (m.data || {}) as Back;
      if (d.state === started.state) end(() => resolve(d));
    };
    const until = Date.now() + 10 * 60 * 1000;
    const ask = async () => {
      if (over) return;
      if (Date.now() > until) {
        end(() => reject(new ApiError(t("The sign-in took too long. Try again."))));
        return;
      }
      try {
        const r = await get<Back>("/api/sign-in/" + encodeURIComponent(started.state));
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
    if (desktop?.open) desktop.open(started.url);
    else if (win) win.location.href = started.url;
    else window.open(started.url, "_blank");
  });

  if (back.error) {
    if (back.error === "access_denied") throw new ApiError(t("You cancelled the sign-in."));
    const err = new ApiError(t("The sign-in did not finish. Try again."));
    err.detail = back.error + (back.description ? ": " + back.description : "");
    throw err;
  }
  const r = await post<{ handle: string }>("/api/sign-in/finish", { state: back.state ?? started.state, code: back.code });
  return r.handle;
}
