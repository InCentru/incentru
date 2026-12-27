// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Whether a newer incentru is out, and installing it. The answer is one for the whole app, so
// however many places show it, incentru asks once.

import { get, post } from "./api";
import { t } from "./i18n";
import { onServer, ON_SERVER, viewing } from "./target.svelte";

/** UpdateCheck is what /api/machine/check-update found. */
export interface UpdateCheck {
  newer: boolean;
  latest: string;
  current: string;
  how?: string;
  command?: string;
  can_apply?: boolean;
}

/** Update is where looking for an update, or installing one, stands. "lost" is an update after which incentru did not start again. */
export interface Update {
  state: "unknown" | "checking" | "found" | "installing" | "restarting" | "installed" | "failed" | "lost";
  check?: UpdateCheck;
  /** The version installed. */
  version?: string;
  text?: string;
}

export const update = $state({ now: { state: "unknown" } as Update });

/** The server the answer is about, or "" for this computer. */
let about = "";
let looking: Promise<void> | undefined;

const place = () => viewing.server?.id || "";
const busy = () => ["checking", "installing", "restarting"].includes(update.now.state);

/** ask looks for a newer version now. */
export async function ask(): Promise<void> {
  const from = place();
  if (from === about && busy()) return looking;
  about = from;
  update.now = { state: "checking" };
  looking = post<UpdateCheck>("/api/machine/check-update").then(
    (check): Update => ({ state: "found", check }),
    (e: Error): Update => ({ state: "failed", text: e.message }),
  ).then((found) => {
    if (about === from) update.now = found;
  });
  return looking;
}

let quietly: Promise<void> | undefined;

/** look asks once, and only when incentru may look for updates by itself. */
export function look(): Promise<void> {
  if (place() !== about) {
    about = place();
    update.now = { state: "unknown" };
    quietly = undefined;
  }
  if (update.now.state !== "unknown") return Promise.resolve();
  const from = about;
  quietly ??= get<{ update_check?: boolean }>("/api/machine")
    .then((m) => (m.update_check === false || about !== from || update.now.state !== "unknown" ? undefined : ask()), () => undefined)
    .finally(() => (quietly = undefined));
  return quietly;
}

/** install installs the newer version, waits for incentru to start again and loads the page anew. */
export async function install(): Promise<void> {
  if (update.now.state === "checking") await looking;
  if (busy()) return;
  const from = (about = place());
  // Once another server is shown, what happens here is not about it.
  const say = (now: Update) => {
    if (about === from) update.now = now;
  };
  say({ state: "installing", check: update.now.check });
  let r: { version: string; restarting?: boolean; note?: string };
  try {
    r = await post("/api/machine/update");
  } catch (e) {
    say({ state: "failed", text: (e as Error).message });
    return;
  }
  if (!r.restarting) {
    say({ state: "installed", version: r.version, text: r.note });
    return;
  }
  say({ state: "restarting", text: r.note });
  for (let i = 0; i < 60; i++) {
    await new Promise((done) => setTimeout(done, 1000));
    try {
      const m = await get<{ version: string }>("/api/machine");
      if (m.version === r.version) {
        location.reload();
        return;
      }
    } catch {
      /* incentru is restarting */
    }
  }
  say({ state: "lost" });
}

/** Needed is what to say of an integration this incentru can't run yet, and what its button does. */
export interface Needed {
  line: string;
  button?: "update" | "check" | "retry";
  /** How to update by hand, when incentru can't do it here. */
  how?: string;
  command?: string;
  bad?: boolean;
}

/** needsNewer says what an integration that needs a newer incentru waits for. */
export function needsNewer(u: Update): Needed {
  const line = t("It needs a newer incentru.");
  switch (u.state) {
    case "unknown":
      return { line, button: "check" };
    case "checking":
      return { line: t("Checking for a newer version…") };
    case "installing":
      return { line: t("Downloading and checking the update…") };
    case "restarting":
      return { line: t("Starting incentru again…") };
    case "installed":
      return { line: [t("The update is installed."), u.text].filter(Boolean).join(" ") };
    case "lost":
      return { line: t("incentru did not start again. Open it again from your apps."), bad: true };
    case "failed":
      return { line: [line, u.text].filter(Boolean).join(" "), button: "retry", bad: true };
  }
  if (!u.check?.newer) return { line: t("Comes with the next version of incentru.") };
  if (onServer()) return { line, how: t(ON_SERVER) };
  if (u.check.can_apply) return { line, button: "update" };
  return { line, how: u.check.how, command: u.check.command };
}
