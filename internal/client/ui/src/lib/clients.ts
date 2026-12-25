// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Which client's systems the screens show. A client is somebody the person looks after systems for.

import type { Answers } from "./cache";
import type { Connection, Customer } from "./types";

/** EVERY shows every system, NONE those under no client; anything else is a client's id. */
export const EVERY = "";
export const NONE = "none";

/** Systems are the names of the systems shown, or null for every one. */
export type Systems = ReadonlySet<string> | null;

/** chosenClient is the choice as it can be: a client that is gone shows every system again. */
export function chosenClient(choice: string, clients: Customer[] | undefined): string {
  if (choice === EVERY || !clients) return choice;
  if (!clients.length) return EVERY;
  return choice === NONE || clients.some((c) => c.id === choice) ? choice : EVERY;
}

/** systemsOf are the systems the choice shows. Until the systems are known it shows none of them. */
export function systemsOf(connections: Connection[] | undefined, choice: string): Systems {
  if (choice === EVERY) return null;
  return new Set((connections || []).filter((c) => (choice === NONE ? !c.client : c.client === choice)).map((c) => c.name));
}

/** inClient says something about these systems shows. What is about no system shows only among every one. */
export const inClient = (systems: Systems, names: (string | undefined)[] | null | undefined): boolean =>
  !systems || (names || []).some((n) => n !== undefined && systems.has(n));

/** narrow is the answers about the systems shown, and what is about incentru itself. */
export function narrow(a: Answers, systems: Systems): Answers {
  if (!systems) return a;
  const has = (name?: string) => name !== undefined && systems.has(name);
  return {
    ...a,
    // Until the waiting changes are known, whose they are is not.
    overview: a.overview && (a.approvals ? a.overview : { ...a.overview, approvals_pending: 0 }),
    connections: a.connections?.filter((c) => has(c.name)),
    health: a.health && {
      ...a.health,
      areas: (a.health.areas || []).map((r) => ({ ...r, items: (r.items || []).filter((i) => !i.subject || r.id !== "systems" || has(i.subject)) })),
    },
    index: a.index && { ...a.index, systems: (a.index.systems || []).filter((s) => has(s.system)) },
    tasks: a.tasks?.filter((k) => inClient(systems, k.systems)).map((k) => ({ ...k, systems: (k.systems || []).filter(has) })),
    actions: a.actions?.filter((x) => has(x.system)),
    approvals: a.approvals && { ...a.approvals, changes: (a.approvals.changes || []).filter((c) => has(c.connection)) },
    findings: a.findings?.map((r) => ({ ...r, found: (r.found || []).filter((f) => has(f.system)) })).filter((r) => r.found.length),
    offer: a.offer && inClient(systems, a.offer.systems) ? a.offer : null,
  };
}
