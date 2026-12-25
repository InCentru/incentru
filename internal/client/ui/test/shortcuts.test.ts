// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { keyNames, keysOf, shortcutWords } from "../src/lib/shortcuts";
import type { ShortcutsView } from "../src/lib/types";
import { settingsRows } from "../src/places/settings";

const press = (key: string, code: string, ...held: string[]) =>
  keysOf({ key, code, ctrlKey: held.includes("ctrl"), altKey: held.includes("alt"), shiftKey: held.includes("shift"), metaKey: held.includes("cmd") });

const view = (v: Partial<ShortcutsView>): ShortcutsView => ({ on: true, safe: "Ctrl+Alt+Shift+C", back: "Ctrl+Alt+Shift+V", state: "on", ...v });

describe("shortcuts", () => {
  it("reads the keys pressed", () => {
    expect(press("C", "KeyC", "ctrl", "alt", "shift")).toBe("Ctrl+Alt+Shift+C");
    expect(press("q", "KeyA", "ctrl", "alt")).toBe("Ctrl+Alt+Q"); // the letter the keyboard types
    expect(press("ç", "KeyC", "ctrl", "alt", "cmd")).toBe("Ctrl+Alt+Cmd+C");
    expect(press("!", "Digit1", "ctrl", "shift")).toBe("Ctrl+Shift+1");
    expect(press("F5", "F5", "ctrl")).toBe("Ctrl+F5");
  });
  it("waits for enough keys", () => {
    for (const keys of [press("Control", "ControlLeft", "ctrl"), press("c", "KeyC", "ctrl"), press("F5", "F5"), press("F13", "F13", "ctrl", "alt"),
      press("Delete", "Delete", "ctrl", "alt"), press("Shift", "ShiftLeft", "ctrl", "shift")])
      expect(keys).toBe("");
  });
  it("names the keys as the keyboard does", () => {
    expect(keyNames("Ctrl+Alt+Cmd+C", "darwin/arm64")).toBe("Ctrl+Option+Cmd+C");
    expect(keyNames("Ctrl+Cmd+C", "windows/amd64")).toBe("Ctrl+Win+C");
    expect(keyNames("Ctrl+Cmd+C", "linux/amd64")).toBe("Ctrl+Super+C");
  });
  it("says what came of it", () => {
    expect(shortcutWords(view({ on: false, state: "" }), "linux/amd64")).toMatch(/^Off\./);
    expect(shortcutWords(view({}), "linux/amd64")).toMatch(/^On\./);
    expect(shortcutWords(view({ state: "taken" }), "windows/amd64")).toMatch(/Another app/);
    expect(shortcutWords(view({ state: "unsupported" }), "linux/amd64")).toMatch(/incentru-tray --copy safe/);
    expect(shortcutWords(view({ state: "refused" }), "darwin/arm64")).toMatch(/Use the menu\.$/);
    expect(shortcutWords(view({ state: "" }), "linux/amd64")).toMatch(/^Asking/);
  });
  it("shows in Settings only with the app", () => {
    const rows = (machine: object, shortcuts?: ShortcutsView) =>
      settingsRows({ machine, shortcuts }).flatMap((g) => g.rows).filter((r) => r.key === "shortcuts" || r.keys);
    expect(rows({ desktop: false }, view({}))).toEqual([]);
    expect(rows({ desktop: true })).toEqual([]);
    expect(rows({ desktop: true, platform: "linux/amd64" }, view({ on: false }))).toHaveLength(1);
    const on = rows({ desktop: true, platform: "darwin/arm64" }, view({ shown_back: "Press F5" }));
    expect(on.map((r) => r.value).slice(1)).toEqual(["Ctrl+Option+Shift+C", "Press F5"]);
  });
});
