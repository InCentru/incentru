// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The colours the person chose on this computer, set before anything is drawn, so the others never
// show first. Without a choice, the page looks like the computer. ui/src/lib/theme.svelte.ts keeps
// the choice.
try {
  const theme = localStorage.getItem("incentru.theme");
  if (theme === "dark" || theme === "light") document.documentElement.dataset.theme = theme;
} catch {
  /* storage unavailable */
}
