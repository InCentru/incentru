// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The keys that copy safely from any app: read from a key press, and said in words.

import { t } from "./i18n";
import type { ShortcutsView } from "./types";

const held = ["Ctrl", "Alt", "Shift", "Cmd"] as const;

/** keysOf writes a key press as the Client keeps it, such as Ctrl+Alt+Shift+C, or "" when it can't be a shortcut. */
export function keysOf(e: Pick<KeyboardEvent, "ctrlKey" | "altKey" | "shiftKey" | "metaKey" | "key" | "code">): string {
  const on = [e.ctrlKey, e.altKey, e.shiftKey, e.metaKey];
  const mods = held.filter((_, i) => on[i]);
  // Held keys can change what a key types: then its place on the keyboard says which it is.
  const key = /^[a-z]$/i.test(e.key) ? e.key.toUpperCase() : (/^(?:Key|Digit)([A-Z0-9])$/.exec(e.code)?.[1] ?? e.code);
  if (/^F([1-9]|1[0-2])$/.test(key) ? mods.length < 1 : !/^[A-Z0-9]$/.test(key) || mods.length < 2) return "";
  return [...mods, key].join("+");
}

/** keyNames is keys as this computer's keyboard names them; platform is such as darwin/arm64. */
export function keyNames(keys: string, platform: string): string {
  const names: Record<string, string> = platform.startsWith("darwin")
    ? { Alt: "Option" }
    : { Cmd: platform.startsWith("windows") ? "Win" : "Super" };
  return keys.split("+").map((k) => names[k] ?? k).join("+");
}

/** shortcutWords says whether the shortcuts work, and what to do when they don't. */
export function shortcutWords(v: ShortcutsView, platform: string): string {
  if (!v.on) return t("Off. Turn it on to copy text in any app, press the keys, and paste it without names.");
  switch (v.state) {
    case "on":
      return t("On. Copy text in any app, press the keys, then paste.");
    case "taken":
      return t("Another app uses these keys. Choose others.");
    case "refused":
    case "unsupported":
      return platform.startsWith("linux")
        ? t("This desktop doesn't allow it. Use the menu, or set a shortcut for {command} in its keyboard settings.", { command: "incentru-tray --copy safe" })
        : t("This computer doesn't allow it. Use the menu.");
  }
  return t("Asking this computer for the keys…");
}
