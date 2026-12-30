// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The line drawings used as icons, on a 24 by 24 grid.

const PATHS = {
  home: "M4 10.5 12 4l8 6.5V19a1.5 1.5 0 0 1-1.5 1.5h-4v-6h-5v6h-4A1.5 1.5 0 0 1 4 19z",
  find: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM16.5 16.5 21 21",
  task: "M4 4h16v16H4zM8 12.5l2.8 2.8L16 9.5",
  activity: "M3 12h4l2.5-7 5 14 2.5-7h4",
  plug: "M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4",
  settings: "M4 7h9M17 7h3M4 17h3M11 17h9M15 5a2 2 0 1 1 0 4 2 2 0 0 1 0-4zM9 15a2 2 0 1 1 0 4 2 2 0 0 1 0-4z",
  check: "M20 11a8 8 0 0 0-14.9-3.5M4 4v4h4M4 13a8 8 0 0 0 14.9 3.5M20 20v-4h-4",
  look: "M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z",
  edit: "M4 20l1-4.5L16.5 4 20 7.5 8.5 19zM14 6.5l3.5 3.5",
  done: "M20 6.5 9.5 17 4 11.5",
  back: "M15 5l-7 7 7 7",
  chevron: "M9 5l7 7-7 7",
  start: "M5 12h14M13 6l6 6-6 6",
  plus: "M12 5v14M5 12h14",
  company: "M4 20V6l8-3v17M12 9h8v11M3 20h18M8 8v0M8 12v0M8 16v0M16 13v0M16 17v0",
  copy: "M9 9h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V10a1 1 0 0 1 1-1zM5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1",
  file: "M14 3H6v18h12V7zM14 3v4h4M9 13h6M9 17h4",
  box: "M12 3v11M8 10l4 4 4-4M4 15v4a1.5 1.5 0 0 0 1.5 1.5h13A1.5 1.5 0 0 0 20 19v-4",
} as const;

export type IconName = keyof typeof PATHS;
export const path = (name: IconName) => PATHS[name];
