// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Dark or light. The app looks like the computer until the person chooses; the choice is kept on
// this computer, and public/theme.js sets it before the page is drawn.

export type Theme = "dark" | "light";

const KEY = "incentru.theme";
const light = window.matchMedia?.("(prefers-color-scheme: light)");

function read(): Theme | "" {
  try {
    const kept = localStorage.getItem(KEY);
    return kept === "dark" || kept === "light" ? kept : "";
  } catch {
    return "";
  }
}

let chosen = $state<Theme | "">(read());
let computer = $state<Theme>(light?.matches ? "light" : "dark");
light?.addEventListener?.("change", (e) => (computer = e.matches ? "light" : "dark"));

export const theme = {
  /** The choice, or "" while the app looks like the computer. */
  get chosen() {
    return chosen;
  },
  /** What is on the screen now. */
  get now(): Theme {
    return chosen || computer;
  },
};

/** setTheme keeps a choice, or goes back to looking like the computer with "". */
export function setTheme(to: Theme | ""): void {
  chosen = to;
  if (to) document.documentElement.dataset.theme = to;
  else delete document.documentElement.dataset.theme;
  try {
    if (to) localStorage.setItem(KEY, to);
    else localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable: the choice lasts as long as the page */
  }
}

/** flipTheme changes to the other one. */
export const flipTheme = () => setTheme(theme.now === "dark" ? "light" : "dark");
