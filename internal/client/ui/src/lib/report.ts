// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The words under a report's figure.

import type { ReportFigure } from "./types";

/** figureLine says what a figure was in the period before and how it moved, such as
 * "was 9 · +3 (+33%)", or "" when nothing is compared. */
export function figureLine(f: ReportFigure, t: (text: string, args?: Record<string, string | number>) => string): string {
  if (!f.was) return "";
  const was = t("was {value}", { value: f.was });
  return f.change ? `${was} · ${f.change}` : was;
}
