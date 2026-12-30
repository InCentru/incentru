// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Where a table of a task is read, and what else in the task changes when that is replaced.

import type { OwnSource, OwnTable, OwnTaskFile } from "./types";

/** Place is an action of a system on this computer that a table is read with. */
export interface Place {
  /** The system's name and its integration. */
  name: string;
  integration: string;
  action: string;
  input: Record<string, unknown>;
  list: string;
}

/** simple says every detail of a source is always the same, so a form can show it. */
export const simple = (from: OwnSource | undefined): boolean =>
  !!from?.action && !from.result && Object.values(from.input || {}).every((v) => v.always !== undefined);

/** says is whether a word stands in one of the texts or keys of what a task holds. */
function says(x: unknown, word: string): boolean {
  if (typeof x === "string") return x.split(/[^\p{L}\p{N}_]+/u).includes(word);
  if (Array.isArray(x)) return x.some((y) => says(y, word));
  return !!x && typeof x === "object" && Object.entries(x).some(([k, v]) => says(k, word) || says(v, word));
}

const plain = (s: string): string => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");

/** namesFor are the columns of a list that fit the table's own, by the table's keys. */
export function namesFor(table: OwnTable, columns: string[]): Record<string, string> {
  const out: Record<string, string> = {};
  const taken = new Set<string>();
  for (const c of table.columns) {
    for (const name of [c.name, c.key, c.label]) {
      const found = name && columns.find((x) => !taken.has(x) && (x === name || plain(x) === plain(name)));
      if (!found) continue;
      taken.add((out[c.key] = found));
      break;
    }
  }
  return out;
}

/**
 * readFrom is the task with the table read from the place, and its columns taken by the names given.
 * A question or a system that only the old source used goes with it: a task holds none it does not use.
 */
export function readFrom(task: OwnTaskFile, key: string, place: Place, names: Record<string, string>): OwnTaskFile {
  const was = task.tables?.find((x) => x.key === key)?.from;
  const systems = { ...task.systems };
  let slot = Object.keys(systems).find((k) => systems[k].name === place.name && systems[k].integration === place.integration);
  if (!slot) {
    let n = 1;
    while (systems["s" + n]) n++;
    systems[(slot = "s" + n)] = { integration: place.integration, name: place.name };
  }
  const input = Object.fromEntries(Object.entries(place.input).map(([k, v]) => [k, { always: v }]));
  const from: OwnSource = { system: slot, action: place.action, ...(Object.keys(input).length ? { input } : {}), ...(place.list ? { list: place.list } : {}) };
  const tables = task.tables?.map((x) => x.key !== key ? x : {
    ...x,
    from,
    columns: x.columns.map(({ name: _, ...c }) => (names[c.key] && names[c.key] !== c.key ? { ...c, name: names[c.key] } : c)),
  });
  const rest = [tables, task.steps, task.result];
  if (was?.system && was.system !== slot && !says(rest, was.system)) delete systems[was.system];
  const inputs = task.inputs?.filter((i) => !says(was?.input, i.key) || says(rest, i.key));
  return { ...task, systems, tables, ...(inputs ? { inputs: inputs.length ? inputs : undefined } : {}) };
}
