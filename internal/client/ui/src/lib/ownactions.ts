// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The actions a person adds to the integration of a system, and the form they are made with.

import { t } from "./i18n";
import type { TaskForm } from "./types";

/** Plain is what an action does, worked out from the action itself. */
export interface Plain {
  title: string;
  description: string;
  changes: boolean;
  /** The requests it sends, as "POST /tickets/{ticket}/reopen". */
  calls: string[];
  asks?: string[];
  gives?: string[];
  undo?: string;
  undo_never?: boolean;
}

export interface OwnActions {
  can: boolean;
  /** The added actions can be saved as an integration of their own. With key_header it then holds the name of the API key header. */
  can_save?: boolean;
  key_header?: boolean;
  integration: string;
  base?: string;
  /** Other systems of the same integration, which get the actions too. */
  also?: string[];
  actions: { key: string; plain: Plain; same?: string; used_by?: string[] }[];
  broken?: { key: string; why: string }[];
  missing?: Missing[];
  drafts?: Draft[];
  undo_with: UndoChoice[];
}

/** Missing is something an AI tool had no action for. */
export interface Missing {
  id: string;
  need: string;
  why?: string;
  times: number;
  last: string;
  tool?: string;
}

/** Draft is an action an AI tool proposed, waiting for an answer. */
export interface Draft {
  approval: string;
  plain: Plain;
  need?: string;
  tool?: string;
  expires: string;
}

export interface UndoChoice {
  key: string;
  title: string;
  needs: string[];
}

export interface Problem {
  /** Where in the form, such as "address" or "asks.0.help"; "" for the form as a whole. */
  field: string;
  text: string;
}

export interface Check {
  key: string;
  plain?: Plain;
  problems?: Problem[];
}

export interface Trial {
  id: string;
  form: TaskForm;
}

export interface Ask {
  help: string;
  type: string;
  /** The values of a choice, one on each line. */
  options: string;
  optional: boolean;
}

export interface Give {
  name: string;
  at: string;
  type: string;
  holds: string;
}

/** Filled is the form as the person fills it in. */
export interface Filled {
  title: string;
  description: string;
  changes: boolean;
  method: string;
  address: string;
  /** By name: what a name in braces asks for. It is kept when the name is taken out, in case it comes back. */
  asks: Record<string, Ask>;
  sends: { field: string; type: string; value: string }[];
  sends_as: string;
  list: boolean;
  list_at: string;
  gives: Give[];
  undo: string;
  /** By the undo action's input: the name of what it gets. */
  undo_with: Record<string, string>;
}

export const newGive = (): Give => ({ name: "", at: "", type: "text", holds: "text" });
export const newAsk = (): Ask => ({ help: "", type: "text", options: "", optional: false });

export const blank = (need = ""): Filled => ({
  title: "", description: need, changes: false, method: "POST", address: "", asks: {}, sends: [], sends_as: "json",
  list: false, list_at: "", gives: [newGive()], undo: "", undo_with: {},
});

/** asked are the names in braces in the address and in what is sent, in the order they are written. */
export function asked(f: Filled): string[] {
  const texts = [f.address, ...(f.changes ? f.sends.map((s) => s.value) : [])];
  return [...new Set(texts.flatMap((s) => [...s.matchAll(/\{([^{}]+)\}/g)].map((m) => m[1])))];
}

/** left are the inputs of the undo action that nothing of the same name goes in. */
export const left = (f: Filled, choices: UndoChoice[]): string[] =>
  (choices.find((c) => c.key === f.undo)?.needs || []).filter((n) => !asked(f).includes(n));

/** sending is the form as the Client reads it. */
export function sending(f: Filled, choices: UndoChoice[]) {
  const { asks, undo_with, ...rest } = f;
  return {
    ...rest,
    method: f.changes ? f.method : "GET",
    asks: asked(f).map((name) => ({ name, ...newAsk(), ...asks[name], options: (asks[name]?.options || "").split("\n") })),
    sends: f.changes ? f.sends : [],
    list: !f.changes && f.list,
    gives: f.gives.filter((g) => g.name || g.at),
    undo: f.changes ? f.undo : "",
    undo_with: f.changes ? left(f, choices).filter((n) => undo_with[n]).map((field) => ({ field, from: undo_with[field] })) : [],
  };
}

/** request is what a person gives their AI tool, so that it writes the action. */
export function request(system: string, need: string): string {
  const what = need.trim().replace(/[.\s]+$/, "");
  return what
    ? t("Use incentru's add_action to add an action to {system} that does this: {what}. I look at it in incentru before it is kept.", { system, what })
    : t("Use incentru's add_action to add an action to {system}. Ask me what it should do. I look at it in incentru before it is kept.", { system });
}
