// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the foot of the menu says about the AI tool in use.

import { t } from "./i18n";
import type { Overview } from "./types";

const FEW = 2;

/** seesWords says in a few words what the AI sees now, or "" when an older incentru does not tell. */
export function seesWords(sees: Overview["ai_sees"]): string {
  if (!sees) return "";
  if (sees.none) return t("sees no values");
  const fields = sees.fields || [];
  return fields.length && fields.length <= FEW ? t("sees only {fields}", { fields: fields.join(", ") }) : t("sees some values");
}

export interface AILine {
  dot: "ok" | "warn" | "none";
  name: string;
  words: string;
  href: string;
}

/** aiLine is the AI tool in use, what it sees now, and the page about that. */
export function aiLine(o?: Overview): AILine | null {
  if (!o) return null;
  if (!o.ai_used && !o.ai_connected) return { dot: "none", name: t("No AI tool"), words: t("the app works without one"), href: "#ai-tools" };
  const name = !o.ai_tool || o.ai_tool === "your AI tool" ? t("Your AI tool") : o.ai_tool;
  if (o.paused) return { dot: "warn", name, words: t("paused"), href: "#privacy" };
  return { dot: "ok", name, words: seesWords(o.ai_sees), href: "#privacy" };
}
