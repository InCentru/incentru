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

const DATE = /^(\d{4})-(\d\d)-(\d\d)$/;
const TIME = /^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d(\.\d+)?)?(Z|[+-]\d\d:?\d\d)?$/;

/** local writes a text that is a date or a time the way the language shown does, and leaves any other text alone. */
export function local(text: string): string {
  const day = DATE.exec(text);
  // A date alone is a day, not a moment: it must not move with the time zone.
  const at = day ? new Date(Number(day[1]), Number(day[2]) - 1, Number(day[3])) : TIME.test(text) ? new Date(text) : null;
  if (!at || isNaN(at.getTime())) return text;
  return at.toLocaleString(locale(), day ? { dateStyle: "medium" } : { dateStyle: "medium", timeStyle: "short" });
}
