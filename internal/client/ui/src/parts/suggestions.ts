// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { get } from "../lib/api";
import type { Suggestion } from "../lib/suggest";
import { onServer } from "../lib/target.svelte";

export type Offer = Suggestion;

/** How long a page waits for its offers before it opens without them. */
const patience = 1000;

/** offers reads at most two offers, for a page to show together with the rest: offers that come
 *  too late are left out, because they would move what the person is already reading. */
export async function offers(connection = "", field = ""): Promise<Offer[]> {
  if (onServer()) return [];
  const read = get<Offer[] | null>("/api/suggestions" + (connection ? "?connection=" + encodeURIComponent(connection) : "")).catch(() => null);
  const late = new Promise<null>((done) => setTimeout(() => done(null), patience));
  return ((await Promise.race([read, late])) || []).filter((e) => !field || e.field === field).slice(0, 2);
}
