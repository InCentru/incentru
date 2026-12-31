// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What incentru is doing now, on the machine shown. One request waits for the next change while the
// window is in sight, and every page reads the same answer.

import { api } from "./api";
import { locale, t, tn } from "./i18n";
import type { Doing, Work } from "./types";
import { when } from "./when";

const AGAIN = 10_000;
/** The shortest time between two requests, whatever the answers are. */
const PAUSE = 500;

export const doing = $state({ view: null as Doing | null });

/** followDoing keeps doing.view up to date until the function it returns is called. */
export function followDoing(): () => void {
  let over = false;
  let asking: AbortController | undefined;
  let timer: ReturnType<typeof setTimeout>;

  async function next() {
    clearTimeout(timer);
    if (over || asking || document.hidden) return;
    const mine = (asking = new AbortController());
    let wait = PAUSE;
    try {
      const after = doing.view?.revision;
      const got = await api<Doing>("GET", "/api/doing" + (after ? "?after=" + encodeURIComponent(after) : ""), undefined, false, mine.signal);
      if (mine.signal.aborted) return;
      doing.view = got;
    } catch {
      if (mine.signal.aborted) return;
      // What ran when the answers stopped may be over: better to say nothing than something old.
      doing.view = null;
      wait = AGAIN;
    } finally {
      if (asking === mine) asking = undefined;
    }
    if (!over) timer = setTimeout(next, wait);
  }
  function seen() {
    if (document.hidden) {
      asking?.abort();
      asking = undefined;
      clearTimeout(timer);
    } else void next();
  }
  document.addEventListener("visibilitychange", seen);
  void next();
  return () => {
    over = true;
    asking?.abort();
    clearTimeout(timer);
    document.removeEventListener("visibilitychange", seen);
    doing.view = null;
  };
}

export const stopWork = (id: string) => api("POST", "/api/doing/stop", { id });

const n = (x: number) => x.toLocaleString(locale());

/** farWords is how far the work is: a number so far, or of how many when that is known. */
export function farWords(w: Work): string {
  if (w.kind === "integrations" || !w.count) return "";
  if (w.total) {
    const vars = { n: n(w.count), of: n(w.total) };
    if (w.of === "step") return t("step {n} of {of}", vars);
    if (w.of === "row") return t("row {n} of {of}", vars);
    return t("{n} of {of}", vars);
  }
  switch (w.of) {
    case "person": return tn(w.count, "{n} person so far", "{n} people so far", { n: n(w.count) });
    case "group": return tn(w.count, "{n} group so far", "{n} groups so far", { n: n(w.count) });
  }
  return t("{n} so far", { n: n(w.count) });
}

/** shortWords is the work in the few words the menu has room for. */
export const shortWords = (w: Work): string => (w.kind === "list" && w.system ? t("Reading {system}", { system: w.system }) : w.what);

/** hour is the time of day of a moment today, and how long ago any other was. */
export function hour(iso: string | undefined, now = new Date()): string {
  const at = new Date(iso || NaN);
  if (isNaN(at.getTime())) return "";
  return at.toDateString() === now.toDateString() ? at.toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit" }) : when(iso, now);
}

/** dueWords is when something comes next: the time, with the day when it is not today. */
export function dueWords(iso: string | undefined, now = new Date()): string {
  const at = new Date(iso || NaN);
  if (isNaN(at.getTime())) return "";
  const time = at.toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit" });
  return at.getTime() - now.getTime() < 86_400_000 ? time : at.toLocaleDateString(locale(), { day: "numeric", month: "short" });
}

/** line is what the foot of the menu says: the work that began last, or that nothing runs. */
export function line(v: Doing): { runs: boolean; what: string; far: string } {
  const now = v.now || [];
  const last = now[now.length - 1];
  if (!last) return { runs: false, what: t("Nothing running"), far: v.read ? t("all read {when}", { when: hour(v.read) }) : "" };
  const more = now.length > 1 ? t("and {n} more", { n: now.length - 1 }) : "";
  return { runs: true, what: shortWords(last), far: [farWords(last) || last.step, more].filter(Boolean).join(" · ") };
}

/** yours is the work the person waits for on a page: of one of these kinds, and on this system when it is known. */
export function yours(kinds: string[], system?: string): Work | undefined {
  return doing.view?.now?.filter((w) => kinds.includes(w.kind) && w.asked_by === "you" && (!system || !w.system || w.system === system)).pop();
}
