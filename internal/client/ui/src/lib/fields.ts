// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A detail that is always the same, as a task keeps it and as its field shows it.

import { filled, sent } from "./picked";
import type { FindItem, TaskInput } from "./types";

/** toItem turns a picked person or thing, as a task keeps it, into what the picker shows. */
function toItem(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(toItem);
  if (!v || typeof v !== "object") return v;
  const m = v as Record<string, unknown>;
  const text = (x: unknown) => (x === undefined ? "" : String(x));
  const id = text(m.person ?? m.id);
  const item: FindItem = { kind: m.person !== undefined ? "person" : text(m.kind), id, title: text(m.title) || id };
  if (m.system) item.system = text(m.system);
  if (Array.isArray(m.accounts)) item.accounts = m.accounts.map(text);
  return item;
}

/** toField turns a kept value into what the detail's field shows. */
export function toField(i: TaskInput, v: unknown): unknown {
  if (i.pick) return toItem(v);
  if (i.type === "list" && !i.options?.length && Array.isArray(v)) return v.join("\n");
  return v && typeof v === "object" && !Array.isArray(v) ? JSON.stringify(v) : v;
}

/** toValue turns what a detail's field holds into the value kept. */
export function toValue(i: TaskInput, v: unknown): unknown {
  if (!filled(v)) return undefined;
  if (i.pick) return typeof v === "object" ? sent(i, v) : v;
  if (i.type === "number") return Number(String(v).replace(",", "."));
  if (i.type === "list" && typeof v === "string") return v.split("\n").map((x) => x.trim()).filter(Boolean);
  return v;
}

/** takesDate says a detail can be a date counted from the day the task runs. */
export const takesDate = (i: TaskInput): boolean => i.type === "date" || i.type === "datetime" || (i.type === "text" && !i.pick && !i.query);

/** takesAll says a detail can take every value found, not only the first. */
export const takesAll = (i: TaskInput): boolean => !!i.many || i.type === "list";
