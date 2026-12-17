// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// When something happened, and lists of names, the way the language shown writes them.

import { locale, t } from "./i18n";

const DAY = 86_400_000;
const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

/** when says how long ago iso was, or its date after two weeks; "" when there is no time. */
export function when(iso: string | undefined, now = new Date()): string {
  const at = new Date(iso || NaN);
  if (isNaN(at.getTime())) return "";
  const minutes = Math.floor((now.getTime() - at.getTime()) / 60_000);
  const days = Math.round((midnight(now) - midnight(at)) / DAY);
  const ago = new Intl.RelativeTimeFormat(locale(), { numeric: "auto" });
  if (minutes >= -1 && minutes < 1) return t("just now");
  if (minutes > 0 && minutes < 60) return ago.format(-minutes, "minute");
  if (minutes > 0 && minutes < 24 * 60) return ago.format(-Math.floor(minutes / 60), "hour");
  if (days > 0 && days <= 14) return ago.format(-days, "day");
  return at.toLocaleDateString(locale(), {
    day: "numeric", month: "long", year: at.getFullYear() === now.getFullYear() ? undefined : "numeric",
  });
}

/** names joins names into one text, such as "Staff and Helpdesk". */
export const names = (list: string[]): string => new Intl.ListFormat(locale()).format(list);
