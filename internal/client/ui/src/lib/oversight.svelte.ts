// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the person's organisation collects of their AI sessions. The selected server supplies its own terms.

import { api, get } from "./api";

export interface Oversight {
  on: boolean;
  org: string;
  since: string;
  reason: string;
  /** Who may look at the records. */
  look: string[];
  keep_days: number;
  longer_because?: string;
  /** Identifies the terms: the app says which ones it showed. */
  terms: string;
  shown?: string;
}

export const oversight = $state<{ now: Oversight | null }>({ now: null });

let request = 0;
const take = (id: number, v: Oversight) => {
  if (id === request) oversight.now = v.on ? v : null;
};

export async function refreshOversight(): Promise<void> {
  take(++request, await get<Oversight>("/api/oversight"));
}

/** shown records that the person had these terms on screen, once. */
export async function shown(o: Oversight): Promise<void> {
  if (o.shown) return;
  take(++request, await api<Oversight>("POST", "/api/oversight/shown", { terms: o.terms }));
}
