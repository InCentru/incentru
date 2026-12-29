// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The answers of the first start. They are kept for this window, so a reload comes back to the
// same question. A script is not among them: it may hold a password, so it stays in memory.

import { api } from "../../lib/api";
import { t } from "../../lib/i18n";
import { source, type ScriptView, type Source } from "../../lib/script";
import { holds } from "../../lib/unsaved";
import type { Job } from "../firstrun";

const KEY = "incentru.start";
const LARGEST = 131072;

export interface Added {
  name: string;
  /** What its first check counted, such as "12 people, 86 pages". */
  holds: string;
}
interface Saved {
  /** 0: what to look after, 1: the first task, 2: an AI tool. */
  step: number;
  added: Added[];
  job: Job | null;
  /** The AI tool's id, or "" until one is chosen. */
  ai: string;
}
const fresh = (): Saved => ({ step: 0, added: [], job: null, ai: "" });

function load(): Saved {
  try {
    const s = JSON.parse(sessionStorage.getItem(KEY) || "null") as Saved | null;
    if (s && typeof s.step === "number") {
      const all = { ...fresh(), ...s };
      // The script itself is gone after a reload.
      if (all.job?.kind === "script") Object.assign(all, { job: null, step: Math.min(all.step, 1) });
      return all;
    }
  } catch {
    /* storage unavailable */
  }
  return fresh();
}

export interface Script {
  src: Source;
  view: ScriptView;
}
class First {
  saved = $state<Saved>(fresh());
  script = $state.raw<Script | null>(null);
  /** The name of the file being read, or "". */
  reading = $state("");
  problem = $state("");
  /** Something is on its way: a look, a sign-in or a file. */
  busy = $state(false);
}
export const first = new First();
holds(() => !!(first.script || first.reading));

/** open brings back what was answered in this window. */
export const open = () => {
  first.saved = load();
  if (first.script && !first.saved.job && first.saved.step > 0) first.saved.step = 1;
  first.problem = "";
};
export function save(): void {
  const { step, added, job, ai } = first.saved;
  try {
    if (!step && !added.length && !job && !ai) sessionStorage.removeItem(KEY);
    else sessionStorage.setItem(KEY, JSON.stringify(first.saved));
  } catch {
    /* storage unavailable */
  }
}
/** forget empties the answers and lets go of the script. */
export function forget(): void {
  first.saved = fresh();
  first.script = null;
  first.problem = "";
  try {
    sessionStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}

/** read asks this computer's incentru which systems a script works with. The answer replaces the one before. */
export async function read(src: Source): Promise<void> {
  first.reading = src.Name;
  first.problem = "";
  try {
    first.script = { src, view: await api<ScriptView>("POST", "/api/scripts/read", src, true) };
    first.saved.job = { kind: "script", id: "", title: t("What {name} does", { name: src.Name }), line: "" };
  } catch (e) {
    first.problem = (e as Error).message;
  }
  first.reading = "";
}

/** take reads a file the person chose or dropped, and shows the first question with what is in it. */
export async function take(file?: File): Promise<void> {
  if (!file || first.reading) return;
  first.saved.step = 0;
  if (file.size > LARGEST) {
    first.problem = t("Choose a script no larger than 128 KB.");
    return;
  }
  await read(source(file.name, new Uint8Array(await file.arrayBuffer())));
}

export function removeScript(): void {
  first.script = null;
  first.problem = "";
  if (first.saved.job?.kind === "script") first.saved.job = null;
}
