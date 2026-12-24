// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the check-up screens work out. Nothing here draws or asks for anything.

import { t } from "../lib/i18n";
import { to } from "../lib/router";
import type { CheckUpGroup, CheckUpSummary, CheckUpView, Connection } from "../lib/types";
import { plain } from "./actions";

/** CHECK_UP is the key of the ready-made routine that makes check-ups. */
export const CHECK_UP = "check_up";

const NEW = "new:";

/** newCheckUp is the address that starts a check-up of a system. */
export const newCheckUp = (system: string): string => to("checkup", NEW + system);

/** toStart is the system a check-up's address asks to check, or "" when it names a check-up. */
export const toStart = (arg: string | null): string => (arg?.startsWith(NEW) ? arg.slice(NEW.length) : "");

/** subject is what a check-up is about, as people know it. */
export const subject = (c: CheckUpSummary): string => c.system || c.address || "";

/** SHOWN is how many of a finding's items show before the rest is asked for. */
export const SHOWN = 5;

/** shownGroups are the groups with something in them. */
export const shownGroups = (v: CheckUpView): CheckUpGroup[] => v.groups.filter((g) => g.findings.length > 0);

/** nowLine says what a check-up that is still being made is doing. */
export function nowLine(v: CheckUpView): string {
  if (!v.website) return t("Checking the system…");
  return v.fix_now + v.worth_doing + v.fine ? t("Reading the pages, one at a time. This takes up to a minute.") : t("Looking at the website…");
}

/** Row is a system with its latest check-up, if it has one. */
export interface Row {
  name: string;
  logo?: string;
  connector: string;
  last?: CheckUpSummary;
}

/** rows are the systems, websites first, and others are the websites checked by their address. */
export function rows(connections: Connection[], list: CheckUpSummary[], website: string): { systems: Row[]; others: CheckUpSummary[] } {
  const systems = connections.map((c) => ({ name: c.name, logo: c.logo, connector: c.connector, last: list.find((x) => x.system === c.name) }));
  return {
    systems: [...systems.filter((s) => s.connector === website), ...systems.filter((s) => s.connector !== website)],
    others: list.filter((x) => !x.system),
  };
}

/** asksCheckUp says a search is about what a check-up tells. */
export function asksCheckUp(q: string): boolean {
  const asked = plain(q).trim();
  if (asked.length < 3) return false;
  const words = plain(t("check-up, checkup, what to fix, website check, security, SEO, spam, SPF, DMARC")).split(/\s*,\s*/);
  return words.some((w) => w.startsWith(asked));
}
