// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The screens in web/old are plain scripts. They load the first time one of them opens, once and in
// order, and find what they need from the app in window.incentruHost.

import { api, apiText } from "./api";
import { lang, languages, t, tn, tx } from "./i18n";
import { getSession } from "./session";
import { routed } from "./target.svelte";
import { app, clearCache, overview, redraw, refreshOverview, setPaused, toast } from "./store.svelte";

export interface OldHeader {
  title?: string;
  sub?: string;
  actions?: Node[];
}
interface Context {
  header(h: OldHeader): void;
  current(): boolean;
}
declare global {
  interface Window {
    incentruHost?: unknown;
    Screens?: Record<string, { render(arg: string | null, ctx: Context): Node | Promise<Node> }>;
    App?: { connectionsChanged(): void };
  }
}

const FILES = [
  "app", "screens/connection-form", "screens/connect", "screens/start", "screens/health",
  "screens/what-ai-sees", "screens/timeline", "screens/markdown", "screens/session-review", "screens/sessions",
  "screens/approvals", "screens/ai-tools", "screens/activity", "screens/machine", "screens/data", "screens/cloud",
];

/** headerTo receives the title, line and buttons of the screen shown now. */
let headerTo: (h: OldHeader) => void = () => {};

function add(node: HTMLLinkElement | HTMLScriptElement): Promise<void> {
  return new Promise((ok, failed) => {
    node.onload = () => ok();
    node.onerror = () => {
      node.remove();
      failed(new Error(t("Can't reach incentru. Is it still running?")));
    };
    document.head.append(node);
  });
}

let loading: Promise<void> | null = null;
function loadFiles(): Promise<void> {
  if (loading) return loading;
  window.incentruHost = {
    t, tn, tx, lang, languages, api, apiText, getSession, routed, toast, setPaused, refreshOverview, clearCache,
    overview: () => overview() || {},
    route: redraw,
    routeId: () => app.routeId,
    setHeader: (h: OldHeader) => headerTo(h),
  };
  const css = Object.assign(document.createElement("link"), { rel: "stylesheet", href: "/old/style.css" });
  const scripts = FILES.map((f) => Object.assign(document.createElement("script"), { src: `/old/${f}.js`, async: false }));
  loading = Promise.all([css, ...scripts].map(add)).then(() => {});
  loading.catch(() => (loading = null));
  return loading;
}

/**
 * render draws an old screen and returns its node, or null when the person moved on meanwhile.
 * setHeader gets the screen's title, line and buttons.
 */
export async function render(name: string, arg: string | null, setHeader: (h: OldHeader) => void): Promise<Node | null> {
  const id = app.routeId;
  const current = () => id === app.routeId;
  headerTo = (h) => {
    if (current()) setHeader(h);
  };
  await loadFiles();
  if (window.incentruScope !== "approvals") await refreshOverview();
  if (!current()) return null;
  const node = await window.Screens![name].render(arg, { header: headerTo, current });
  return current() ? node : null;
}
