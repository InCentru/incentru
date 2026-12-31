// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Requests to the Client on this computer, with the session and the language shown. While a
// server is chosen, they go on to it: see target.svelte.ts.

import { lang, t } from "./i18n";
import { getSession } from "./session";
import { routed } from "./target.svelte";

/** ApiError is a problem in words a person can read; detail is the technical part, if any. */
export class ApiError extends Error {
  detail?: string;
  /** The answer's status, when there was an answer. */
  status?: number;
  /** byHand says the one-button sign-in can't work with this system, so the person types the sign-in details. */
  byHand?: boolean;
}

// Pages keep only the words of a problem, so the technical part is found by them. In memory only.
const details = new Map<string, string>();
/** detailOf is the technical part of the last problem with these words, or "". */
export const detailOf = (words: string): string => details.get(words) || "";

let signedOut = () => {};
/** onSignedOut sets what happens when the Client no longer knows this session. */
export const onSignedOut = (fn: () => void) => {
  signedOut = fn;
};

const headers = () => ({ Authorization: "Bearer " + getSession(), "Accept-Language": lang() });

async function send(path: string, init: RequestInit, here = false): Promise<Response> {
  try {
    return await fetch(here ? path : routed(path), init);
  } catch (e) {
    throw new ApiError(`${t("Can't reach incentru. Is it still running?")} ${(e as Error).message}`);
  }
}

/** api asks the Client, or the chosen server through it; here asks the Client on this computer even while a server is chosen. */
export async function api<T = unknown>(method: string, path: string, body?: unknown, here = false, signal?: AbortSignal): Promise<T> {
  const init: RequestInit = { method, headers: headers(), ...(signal && { signal }) };
  if (method !== "GET") {
    init.headers = { ...headers(), "Content-Type": "application/json" };
    init.body = JSON.stringify(body ?? {});
  }
  const res = await send(path, init, here);
  let data = null;
  try {
    data = await res.json();
  } catch {
    /* not JSON */
  }
  if (res.status === 401) {
    signedOut();
    throw new ApiError("unauthorised");
  }
  if (!res.ok) {
    const err = new ApiError(data?.error || t("Something went wrong. Try again."));
    err.status = res.status;
    // The same words can come again for another reason, or for none that is known.
    details.delete(err.message);
    if (data?.detail) {
      err.detail = data.detail;
      details.set(err.message, data.detail);
    }
    if (data?.by_hand) err.byHand = true;
    throw err;
  }
  return data as T;
}

export const get = <T>(path: string) => api<T>("GET", path);
/** getHere asks the Client on this computer, never a chosen server. */
export const getHere = <T>(path: string) => api<T>("GET", path, undefined, true);
export const post = <T>(path: string, body?: unknown) => api<T>("POST", path, body);
export const put = <T>(path: string, body?: unknown) => api<T>("PUT", path, body);

/** apiText reads a plain text answer, such as a file to save. */
export async function apiText(path: string): Promise<string> {
  const res = await send(path, { headers: headers() });
  if (!res.ok) throw new ApiError(t("Something went wrong. Try again."));
  return res.text();
}
