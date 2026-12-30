// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The rows of Settings, each with its current value in words. They are worked out here, apart from
// the screen, so the words can be tested.

import { N_, t, tn } from "../lib/i18n";
import { newerWords } from "../lib/updateall.svelte";
import { keyNames, shortcutWords } from "../lib/shortcuts";
import type { ReachSettings, ReachWay, ShortcutsView } from "../lib/types";

/** What Settings asks the Client for. Each answer may be missing while it loads or if it failed. */
export interface SettingsAnswers {
  overview?: { paused?: boolean; masking?: string; enrolled?: boolean; agent_name?: string; ai_tool?: string };
  tools?: { name: string; configured?: boolean }[];
  locks?: {
    locks: { name: string; value: string; fixed?: string }[];
    mine: { read_only?: boolean; approve_changes?: boolean };
  };
  reach?: ReachSettings;
  machine?: { background?: boolean; background_problem?: string; desktop?: boolean; platform?: string; update_check?: boolean };
  shortcuts?: ShortcutsView;
  data?: { total: number };
  /** How many integrations have a newer version. */
  integrations?: number;
  /** The servers this app is paired with. */
  servers?: number;
  /** The name of the language chosen, or "" when the app follows the computer. */
  language?: string;
  systemLanguage?: string;
}

/** A row opens a screen, or turns something on and off in place. */
export interface SettingsRow {
  key: string;
  name: string;
  value: string;
  href?: string;
  /** For a switch: whether it is on. */
  on?: boolean;
  /** For a switch that something else set: the reason it can't be changed here. */
  fixed?: string;
  /** For keys that can be changed in place: which of the two shortcuts. */
  keys?: "safe" | "back";
}

export interface SettingsGroup {
  title: string;
  rows: SettingsRow[];
}

const wayName = (w: ReachWay) => (w.kind === "email" ? t("email") : w.kind === "phone" ? t("your phone") : w.name || t("a chat"));

/** reachWords says in one line how the person hears about what can't wait, and the rest. */
export function reachWords(r: ReachSettings): string {
  const by = (which: "urgent" | "rest") =>
    [...(r.here[which] ? [t("this computer")] : []), ...r.ways.filter((w) => w[which]).map(wayName)].join(", ");
  const urgent = by("urgent");
  const rest = by("rest");
  if (!urgent && !rest) return t("Off. Nothing tells you when something is wrong.");
  if (urgent === rest) return t("By {ways}", { ways: urgent });
  if (!urgent) return t("What can't wait: nowhere. The rest: {rest}", { rest });
  if (!rest) return t("What can't wait: {urgent}", { urgent });
  return t("What can't wait: {urgent}. The rest: {rest}", { urgent, rest });
}

/** size says how big a number of bytes is, in words. */
export function size(bytes: number): string {
  if (bytes < 1024) return t("{n} bytes", { n: bytes });
  const units = [N_("{n} kB"), N_("{n} MB"), N_("{n} GB")];
  let n = bytes / 1024;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return t(units[i], { n: n >= 10 ? Math.round(n) : Math.round(n * 10) / 10 });
}

function lockRow(a: SettingsAnswers, key: "approve_changes" | "read_only", name: string, onWords: string, offWords: string): SettingsRow {
  const lock = a.locks?.locks.find((l) => l.name === key);
  const set = !!lock?.fixed;
  const on = set ? !!lock?.value : !!a.locks?.mine[key];
  return {
    key,
    name,
    value: a.locks ? (on ? onWords : offWords) : "",
    on,
    fixed: set ? t("Set by your organisation") : undefined,
  };
}

/** APP are the rows about the app itself, which stay without managing incentru. */
export const APP = ["server", "language", "theme", "shortcuts", "keys-safe", "keys-back"];

/** settingsRows are the groups of Settings, with their values in words. */
export function settingsRows(a: SettingsAnswers): SettingsGroup[] {
  const tools = (a.tools || []).filter((x) => x.configured).map((x) => x.name);
  const paused = !!a.overview?.paused;

  const ai: SettingsRow[] = [
    {
      key: "ai-tools",
      name: t("Your AI tools"),
      href: "#ai-tools",
      value: !a.tools
        ? ""
        : tools.length === 1
          ? t("{name} is connected. Add another, or none at all.", { name: tools[0] })
          : tools.length
            ? t("{names} are connected.", { names: tools.join(", ") })
            : t("None yet. Add one, or use incentru without AI."),
    },
    {
      key: "privacy",
      name: t("What your AI may see"),
      href: "#privacy",
      value: a.overview?.masking ? t("{rule}. People's details become stand-ins such as [name 1].", { rule: a.overview.masking }) : "",
    },
    {
      key: "pause",
      name: t("Pause AI access"),
      on: paused,
      value: paused ? t("Paused. AI tools can't use your systems until you turn it back on.")
        : a.tools && !tools.length ? t("No AI tool is connected, so there is nothing to pause.")
          : t("AI is on. Pause it here or from the tray, any time."),
    },
  ];

  const safety: SettingsRow[] = [
    lockRow(a, "approve_changes", t("Ask me before every change"),
      t("On. Changes by AI tools and routines wait for your OK."),
      t("Off. Changes run without asking, except where a routine asks first.")),
    lockRow(a, "read_only", t("Look but don't touch"),
      t("On. Nothing can change your systems; you can still look."),
      t("Off. When on, nothing can change your systems; you can still look.")),
    { key: "safety", name: t("More safety rules"), href: "#safety", value: t("Where actions may reach, secrets, updates and more") },
  ];

  const m = a.machine;
  const telling: SettingsRow[] = [
    {
      key: "notifications",
      name: t("How to reach you"),
      href: "#notifications",
      value: a.reach ? reachWords(a.reach) : "",
    },
  ];

  const o = a.overview;
  const server: SettingsRow[] = [
    {
      key: "server",
      name: t("Run on a server"),
      href: "#server",
      value: a.servers
        ? tn(a.servers, "Paired with 1 server", "Paired with {n} servers")
        : t("Routines run day and night. Install incentru on a server, then pair this app."),
    },
    {
      key: "cloud",
      name: "InCentru Cloud",
      href: "#cloud",
      value: o?.enrolled
        ? t("Joined as {name}", { name: o.agent_name || t("this computer") })
        : t("For organisations: shared approvals, many servers, one record of everything."),
    },
  ];

  const data: SettingsRow[] = [
    { key: "backup", name: t("Back up or move"), href: "#data", value: t("Save your setup to a file locked with a passphrase, or bring one in") },
    {
      key: "kept",
      name: t("What incentru keeps"),
      href: "#data",
      value: a.data ? t("{size} on this computer. See it, choose how long, or delete everything.", { size: size(a.data.total) }) : "",
    },
  ];

  const here: SettingsRow[] = [
    {
      key: "language",
      name: t("Language"),
      value: a.language ? a.language : t("Same as this computer ({language})", { language: a.systemLanguage || "" }),
    },
    { key: "theme", name: t("Colours"), value: t("Kept on this computer.") },
  ];
  if (m?.desktop) {
    here.push({
      key: "background",
      name: t("Start when I sign in"),
      on: !!m.background,
      fixed: m.background_problem || undefined,
      value: m.background ? t("On. incentru starts in the background, so it can tell you when something needs you.") : t("Off. incentru runs only while you have it open."),
    });
  }
  if (m?.desktop && a.shortcuts) {
    const s = a.shortcuts;
    const platform = m.platform || "";
    here.push({ key: "shortcuts", name: t("Copy safely with a shortcut"), on: s.on, value: shortcutWords(s, platform) });
    if (s.on) {
      here.push(
        { key: "keys-safe", keys: "safe", name: t("Make what I copied safe"), value: s.shown_safe || keyNames(s.safe, platform) },
        { key: "keys-back", keys: "back", name: t("Put the names back in what I copied"), value: s.shown_back || keyNames(s.back, platform) },
      );
    }
  }
  here.push(
    { key: "update", name: t("Updates"), href: "#settings/update", value: a.integrations ? newerWords(a.integrations) : t("See whether a newer version is out") },
  );
  if (m?.update_check !== undefined) {
    here.push({
      key: "update-check",
      name: t("Check for updates automatically"),
      on: m.update_check,
      value: m.update_check
        ? t("On. incentru asks github.com for the newest version and the right time. It installs nothing by itself.")
        : t("Off. incentru looks for a newer version only when you open Updates."),
    });
  }
  here.push(
    { key: "help", name: t("Help"), href: "#health", value: t("Guides, and a way to report a problem") },
    { key: "again", name: t("Run the first questions again"), href: "#start/quick", value: t("Add systems and an AI tool. Nothing you have is removed.") },
  );

  return [
    { title: t("AI tools (optional)"), rows: ai },
    { title: t("Safety"), rows: safety },
    { title: t("Telling you"), rows: telling },
    { title: t("Server and team"), rows: server },
    { title: t("Your data"), rows: data },
    { title: t("This app"), rows: here },
  ];
}
