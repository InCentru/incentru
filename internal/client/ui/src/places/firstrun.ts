// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The quick start's choices: the kinds of system someone looks after, the systems that fit each,
// the AI tools to offer and what the first checks found. Kept apart from the screen so it can be
// tested.

import { N_, t, tn } from "../lib/i18n";
import type { HealthItem, RoutineRun } from "../lib/types";
import { WEBSITE } from "./systems";

/** Kind is a tile of "What do you look after?". */
export interface Kind {
  key: string;
  name: string;
  hint: string;
  /** The name as it reads inside a sentence, when it should not start with a capital there. */
  inSentence?: string;
  /** The integrations that fit, best first. */
  keys: string[];
  /** Integrations of these categories fit too, after those named in keys. */
  categories: string[];
}

export const KINDS: Kind[] = [
  { key: "site", name: N_("A website"), inSentence: N_("a website"), hint: N_("WordPress or any site: updates, backups, uptime"), keys: [WEBSITE], categories: [] },
  { key: "shop", name: N_("An online shop"), inSentence: N_("an online shop"), hint: N_("Orders, refunds, stock and customers"), keys: ["woocommerce"], categories: ["shop"] },
  { key: "google", name: N_("Google Workspace"), hint: N_("Mail, Drive, calendars and staff accounts"), keys: ["google_workspace"], categories: [] },
  { key: "microsoft", name: N_("Microsoft 365"), hint: N_("Mail, OneDrive, Teams and staff accounts"), keys: ["microsoft_365"], categories: [] },
  { key: "files", name: N_("Shared files"), inSentence: N_("shared files"), hint: N_("Nextcloud, shared drives and file servers"), keys: ["nextcloud", "files"], categories: ["documents"] },
  { key: "help", name: N_("A helpdesk"), inSentence: N_("a helpdesk"), hint: N_("Zendesk, Freshdesk and others"), keys: ["zendesk", "freshdesk"], categories: ["helpdesk"] },
  { key: "devices", name: N_("Laptops and devices"), inSentence: N_("laptops and devices"), hint: N_("Who has what, warranties, licences"), keys: ["snipe_it"], categories: ["assets"] },
  { key: "other", name: N_("Something else"), inSentence: N_("something else"), hint: N_("Chat, code, a database, a spreadsheet…"), keys: [], categories: [] },
];

export const OTHER = "other";

/** The parts of an integration the quick start needs. */
export interface Fits {
  key: string;
  name?: string;
  category?: string;
}

/** Step is a kind picked, with the integrations that fit it here, best first. */
export interface Step<C extends Fits = Fits> {
  kind: Kind;
  options: C[];
}

/** steps are the sign-ins of question 2, one for each kind picked that has an integration here. */
export function steps<C extends Fits>(picked: string[], connectors: C[]): Step<C>[] {
  const out: Step<C>[] = [];
  for (const kind of KINDS) {
    if (!picked.includes(kind.key) || kind.key === OTHER) continue;
    const named = kind.keys.flatMap((k) => connectors.filter((c) => c.key === k));
    const more = connectors.filter((c) => c.category && kind.categories.includes(c.category) && !named.includes(c));
    const options = [...named, ...more];
    if (options.length) out.push({ kind, options });
  }
  return out;
}

/** names joins a few names into one phrase: "A", "A and B", "A, B and C". */
export function names(list: string[]): string {
  if (list.length <= 1) return list[0] || "";
  return t("{list} and {last}", { list: list.slice(0, -1).join(", "), last: list[list.length - 1] });
}

/** nextLine says which systems come after this one, if any. */
export function nextLine(rest: Step[]): string {
  if (!rest.length) return "";
  return t("Next: {systems}. You can also add them later from Systems.", { systems: names(rest.map((s) => t(s.kind.name))) });
}

/** signedLine says what a system just connected holds, from the counts its check found. */
export function signedLine(name: string, counts: { label: string; n: number }[] | null | undefined): string {
  const found = (counts || []).filter((c) => c.n > 0).slice(0, 3).map((c) => `${c.n.toLocaleString()} ${c.label.toLocaleLowerCase()}`);
  return found.length ? t("{name} is connected. Found {what}.", { name, what: names(found) }) : t("{name} is connected.", { name });
}

/** The parts of an AI tool from GET /api/mcp the quick start needs. */
export interface Tool {
  id: string;
  name: string;
  installed?: boolean;
  can_write?: boolean;
  configured?: boolean;
}

export const NO_AI = "none";
export const OTHER_AI = "other";

export interface AIOption {
  id: string;
  name: string;
  hint: string;
}

/** aiOptions are the answers to "Do you use an AI tool?": none first, then the tools found here. */
export function aiOptions(tools: Tool[]): AIOption[] {
  const found = tools.filter((x) => x.installed && x.can_write);
  return [
    { id: NO_AI, name: t("No, not now"), hint: t("Everything works without AI. You can add one later in Settings.") },
    ...found.map((x) => ({
      id: x.id,
      name: x.name,
      hint: x.configured ? t("Found on this computer. Already set up.") : t("Found on this computer. incentru adds itself to it."),
    })),
    { id: OTHER_AI, name: t("Another AI tool"), hint: t("Any tool that can use MCP. Settings shows how to add incentru to it.") },
  ];
}

/** setupTool is the tool to add incentru to when the quick start finishes, if any. */
export function setupTool(choice: string, tools: Tool[]): Tool | undefined {
  if (choice === NO_AI || choice === OTHER_AI) return undefined;
  return tools.find((x) => x.id === choice && x.installed && x.can_write && !x.configured);
}

/** findings are what the first checks and the health check found, one line each. */
export function findings(runs: RoutineRun[], health: HealthItem[]): string[] {
  const out: string[] = [];
  for (const run of runs) {
    if (run.found?.length) out.push(...run.found.map((f) => f.says));
    else if (run.state === "found" && run.headline) out.push(run.headline);
  }
  out.push(...health.map((item) => item.text));
  return [...new Set(out)];
}

/** doneTitle is the title of the last screen. */
export function doneTitle(found: number, systems: number): string {
  if (!systems) return t("You're set.");
  return found ? tn(found, "You're set. incentru already found 1 thing.", "You're set. incentru already found {n} things.") : t("You're set. Nothing needs you right now.");
}
