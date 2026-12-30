// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { mount } from "svelte";
import App from "./App.svelte";
import "./app.css";
import { get, onSignedOut } from "./lib/api";
import { languages, t, lang, useLanguage } from "./lib/i18n";
import { elsewhere, getSession, keepAfter, phone, readLink, setScope, setSession, takeAfter } from "./lib/session";
import { app, clearCache, drawFromCache, go, learnRights, loadServers, toast, view } from "./lib/store.svelte";
import { manages, onServer, rights, viewing } from "./lib/target.svelte";
import type { Me, Overview } from "./lib/types";

/** gate shows the page that says how to open the Client, with what went wrong. */
function gate(error = ""): void {
  keepAfter();
  app.gateError = error;
  app.phase = "out";
  // The incentru app's window signs itself in again.
  window.incentruApp?.signIn();
}

function signOut(error = ""): void {
  setSession(null);
  clearCache();
  gate(error);
}

/** useLink signs in with a one-time link, and reports whether the app can go on. */
async function useLink(): Promise<boolean> {
  const link = readLink(location.hash);
  if (!link) return true;
  history.replaceState(null, "", location.pathname + link.page);
  let res: Response, data: { session?: string; error?: string } | null = null;
  try {
    res = await fetch("/api/session", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept-Language": lang() },
      body: JSON.stringify({ token: link.token }),
    });
  } catch (e) {
    gate(`${t("Can't reach incentru. Is it still running?")} ${(e as Error).message}`);
    return false;
  }
  try {
    data = await res.json();
  } catch {
    /* not JSON */
  }
  if (!res.ok || !data?.session) {
    const error = elsewhere() && res.status === 403 ? t("This link or code was used already or has expired.")
      : data?.error || t("This link can't be used. Open a new one from incentru.");
    // Any page can link here with a made-up link, so a bad one never ends the session there is.
    if (getSession()) {
      toast(error, true);
      return true;
    }
    signOut(error);
    return false;
  }
  setSession(data.session);
  const after = takeAfter();
  if (after) history.replaceState(null, "", location.pathname + after);
  return true;
}

async function start(): Promise<void> {
  onSignedOut(() => signOut());
  await useLanguage(languages.saved());
  mount(App, { target: document.body });
  // A new one-time link opened over this page only changes what follows the #: load the page
  // again, so it signs in with it.
  window.addEventListener("hashchange", () => {
    if (readLink(location.hash)) location.reload();
    else if (app.phase === "in") go();
  });
  if (!(await useLink())) return;
  if (!getSession()) return gate();
  try {
    const me = await get<Me>("/api/me");
    setScope(me.scope || "");
    if (!viewing.server) rights.now = me;
    else learnRights().catch(() => {});
    if ((me.language || "") !== languages.saved()) {
      languages.keep(me.language || "");
      await useLanguage(me.language || "");
    }
  } catch (e) {
    if (getSession()) gate((e as Error).message);
    return;
  }
  drawFromCache();
  // incentru with nothing set up starts with its questions, unless the address asks for a page.
  if (!location.hash && manages() && !onServer()) {
    const o = await get<Overview>("/api/overview").catch(() => null);
    if (o && !o.first_run_closed && !o.connections) history.replaceState(null, "", location.pathname + "#start");
  }
  app.phase = "in";
  go();
  // The menu offers the paired servers; a server shown that can't be listed is left.
  if (!phone()) loadServers().catch(() => viewing.server && view(null));
}

start();
