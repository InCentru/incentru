// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The app's words. They are written in English, and the English text is the key to its
// translation in /i18n/<lang>.json. A text may hold {name} placeholders, filled from vars. Never
// build a sentence from pieces: each whole sentence is one text, so a translation can order its
// words. Give t its text as a literal in double quotes, so the tests find it.

type Forms = Record<string, string>;
export type Vars = Record<string, string | number>;

const NAMES: Record<string, string> = { en: "English", ro: "Română" };
const KEY = "incentru.language";

let current = "en";
let catalog: Record<string, string | Forms> = {};
let plural = new Intl.PluralRules("en");

const has = (o: object, k: string) => Object.prototype.hasOwnProperty.call(o, k);

function fill(s: string, vars?: Vars): string {
  return vars ? s.replace(/\{(\w+)\}/g, (hole, k) => (has(vars, k) ? String(vars[k]) : hole)) : s;
}

function find(key: string): string {
  const e = has(catalog, key) ? catalog[key] : undefined;
  return (typeof e === "string" ? e : e?.other) || key;
}

/** t is a text in the language shown. */
export const t = (key: string, vars?: Vars): string => fill(find(key), vars);

/** tn is a text about n things: one is the English for one thing, other for any other number. */
export function tn(n: number, one: string, other: string, vars?: Vars): string {
  const e = has(catalog, other) ? catalog[other] : undefined;
  let s = n === 1 ? one : other;
  if (typeof e === "string") s = e;
  else if (e) s = e[plural.select(n)] || e.other || s;
  return fill(s, { n, ...vars });
}

/** tx is t for a sentence with other things than text in it, in the translation's order. */
export function tx<T>(key: string, vars: Record<string, T>): (string | T)[] {
  return find(key)
    .split(/(\{\w+\})/)
    .filter(Boolean)
    .map((part) => {
      const m = /^\{(\w+)\}$/.exec(part);
      return m && has(vars, m[1]) ? vars[m[1]] : part;
    });
}

/** N_ marks a text to translate where it is shown, for texts defined before a language loads. */
export const N_ = (key: string): string => key;

/** lang is the language shown, such as "ro". */
export const lang = (): string => current;

/** locale writes dates the way this computer does, when it speaks the language shown. */
export const locale = (): string =>
  navigator.language?.toLowerCase().split("-")[0] === current ? navigator.language : current;

/** system is the first of the browser's languages that the app speaks. */
function system(): string {
  for (const l of navigator.languages?.length ? navigator.languages : [navigator.language || "en"]) {
    const base = l.toLowerCase().split("-")[0];
    if (has(NAMES, base)) return base;
  }
  return "en";
}

// The choice from Settings is kept in this browser too, so the page shown before signing in uses
// it: "" follows the computer.
function saved(): string {
  try {
    return localStorage.getItem(KEY) || "";
  } catch {
    return "";
  }
}
function keep(choice: string): void {
  try {
    if (choice) localStorage.setItem(KEY, choice);
    else localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}
export const languages = { names: NAMES, system, saved, keep };

/** useLanguage loads a language's translations; "" is the computer's language. */
export async function useLanguage(choice: string): Promise<void> {
  const next = has(NAMES, choice) ? choice : system();
  if (next !== current) {
    let loaded: typeof catalog = {};
    if (next !== "en") {
      try {
        const res = await fetch(`/i18n/${next}.json`);
        if (res.ok) loaded = await res.json();
      } catch {
        /* stays in English */
      }
    }
    current = next;
    catalog = loaded;
    plural = new Intl.PluralRules(next);
  }
  document.documentElement.lang = current;
}
