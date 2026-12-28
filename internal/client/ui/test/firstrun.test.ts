// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import type { ReachSettings } from "../src/lib/types";
import { expect, test } from "vitest";
import type { ReadyRoutine, TaskSummary } from "../src/lib/types";
import {
  aiOptions, doneTitle, findings, foundLines, guideFor, KINDS, NO_AI, nextLine, nextTasks, offered, setupTool, signedLine, steps, toTurnOn,
} from "../src/places/firstrun";
import { settingsRows } from "../src/places/settings";

const connectors = [
  { key: "website", name: "Website", category: "website" },
  { key: "google_workspace", name: "Google Workspace", category: "directory" },
  { key: "zendesk", name: "Zendesk", category: "helpdesk" },
  { key: "desk", name: "Desk", category: "helpdesk" },
  { key: "files", name: "File storage", category: "documents" },
  { key: "nextcloud", name: "Nextcloud", category: "documents" },
];

test("each kind picked becomes a sign-in, with the systems that fit it", () => {
  const got = steps(["help", "google", "site", "devices", "other", "files"], connectors);
  expect(got.map((s) => [s.kind.key, s.options.map((o) => o.key)])).toEqual([
    ["site", ["website"]],
    ["google", ["google_workspace"]],
    ["files", ["nextcloud", "files"]],
    ["help", ["zendesk", "desk"]],
    ["devices", []], // nothing fits it here: the screen says it can't be added right now
  ]);
  expect(nextLine(got.slice(1, 4))).toBe("Next: Google Workspace, Shared files and A helpdesk. You can also add them later from Systems.");
  expect(nextLine([])).toBe("");
  expect(signedLine("google", [{ label: "People", n: 214 }, { label: "Shared drives", n: 3 }])).toBe("google is connected. Found 214 people and 3 shared drives.");
  expect(signedLine("directory", [{ label: "People", n: 36000, more: true }, { label: "Groups", n: 5006 }])).toBe("directory is connected. Found more than 36,000 people and 5,006 groups.");
});

test("no AI comes first, and only a tool found here is set up", () => {
  const tools = [
    { id: "editor", name: "An editor", installed: true, can_write: true },
    { id: "absent", name: "Absent", installed: false, can_write: true },
    { id: "done", name: "Done", installed: true, can_write: true, configured: true },
  ];
  expect(aiOptions(tools).map((o) => o.id)).toEqual([NO_AI, "editor", "done", "other"]);
  expect(setupTool(NO_AI, tools)).toBeUndefined();
  expect(setupTool("other", tools)).toBeUndefined();
  expect(setupTool("editor", tools)?.id).toBe("editor");
  expect(setupTool("done", tools)).toBeUndefined();
});

test("the last screen lists what the first checks and the health check found", () => {
  const run = { id: "1", routine: "r", name: "Sharing", trigger: "", started: "", headline: "", state: "found", state_words: "",
    found: [{ system: "files", says: "3 files can be opened by anyone with the link", count: 3 }] };
  const health = [{ id: "two-step", problem: true, text: "4 people have no 2-step sign-in" }];
  const got = findings([run], health);
  expect(got).toEqual(["3 files can be opened by anyone with the link", "4 people have no 2-step sign-in"]);
  expect(doneTitle(got.length, 1)).toBe("You're set. incentru already found 2 things.");
  expect(doneTitle(0, 1)).toBe("You're set. Nothing needs you right now.");
  expect(doneTitle(0, 0)).toBe("You're set.");
});

const quietReach: ReachSettings = { here: { urgent: false, rest: false }, ways: [], quiet_from: "", quiet_to: "", summary_at: "08:30" };

test("Settings words a fresh install and a set-up one", () => {
  const automatic = (update_check?: boolean) => settingsRows({ machine: { update_check } }).flatMap((x) => x.rows).find((r) => r.key === "update-check");
  expect(automatic()).toBeUndefined();
  expect(automatic(true)).toMatchObject({ on: true, value: expect.stringMatching(/^On\./) });
  expect(automatic(false)).toMatchObject({ on: false, value: expect.stringMatching(/^Off\./) });
  const fresh = settingsRows({ tools: [], reach: { ...quietReach }, locks: { locks: [], mine: {} } });
  const row = (g: ReturnType<typeof settingsRows>, key: string) => g.flatMap((x) => x.rows).find((r) => r.key === key)!;
  expect(row(fresh, "ai-tools").value).toBe("None yet. Add one, or use incentru without AI.");
  expect(row(fresh, "approve_changes").on).toBe(false);
  expect(row(fresh, "notifications").value).toMatch(/^Off/);

  const set = settingsRows({
    overview: { paused: true },
    tools: [{ name: "An editor", configured: true }],
    reach: { ...quietReach, ways: [{ kind: "email", connection: "m1", urgent: true, rest: true }] },
    locks: { locks: [{ name: "read_only", value: "on", fixed: "Set on this computer." }], mine: { approve_changes: true } },
  });
  expect(row(set, "ai-tools").value).toBe("An editor is connected. Add another, or none at all.");
  expect(row(set, "pause").on).toBe(true);
  expect(row(set, "read_only")).toMatchObject({ on: true, fixed: "Set by your organisation" });
  expect(row(set, "approve_changes").on).toBe(true);
  expect(row(set, "notifications").value).toBe("By email");
});

test("a system only the marketplace has is offered, unless it can't be brought here", () => {
  const offers = offered([
    { key: "microsoft_365", name: "Microsoft 365", category: "directory", latest: "1.0.0" },
    { key: "zendesk", name: "Zendesk", category: "helpdesk", latest: "2.0.0" },
    { key: "freshdesk", category: "helpdesk", latest: "1.0.0" },
    { key: "broken", category: "helpdesk", latest: "1.0.0", problem: "bad" },
    { key: "gone", category: "helpdesk", latest: "1.0.0", withdrawn: "unsafe" },
    { key: "newer", category: "helpdesk" },
  ], connectors);
  const got = steps<{ key: string; category?: string }>(["microsoft", "help"], [...connectors, ...offers]);
  expect(got.map((x) => x.options.map((o) => o.key))).toEqual([["microsoft_365"], ["zendesk", "freshdesk", "desk"]]);
});

test("no tile promises to update or back up a website", () => {
  expect(KINDS.map((k) => k.hint).join(" ")).not.toMatch(/update|backup|calendar/i);
});

test("the last screen says what the first check of each system found", () => {
  const checked = { works: true, counts: [{ label: "sites", n: 1 }], tested: "", checks: [
    { title: "example.org answers in 0.6 seconds", ok: true }, { title: "The certificate for example.org ran out on 5 March", ok: false, fix: "Renew it." },
  ] };
  expect(foundLines({ name: "example.org", last_test: checked })).toEqual([
    { state: "ok", text: "example.org answers in 0.6 seconds" }, { state: "bad", text: "The certificate for example.org ran out on 5 March", fix: "Renew it." },
  ]);
  expect(foundLines({ name: "shop", last_test: { works: true, counts: [{ label: "Orders", n: 3 }], tested: "" } })).toEqual([
    { state: "ok", text: "shop is connected. Found 3 orders." }]);
  expect(foundLines({ name: "shop", last_test: { works: false, title: "It can't be reached.", hint: "Check the address.", counts: null, tested: "" } }))
    .toEqual([{ state: "bad", text: "It can't be reached. Check the address." }]);
  expect(doneTitle(0, 1, 1)).toBe("You're set. Here is what incentru found.");
});

test("the next steps are what answers now on the systems just added", () => {
  const k = (id: string, system: string, more: Partial<TaskSummary> = {}): TaskSummary =>
    ({ id, title: id, systems: [system], changes: false, report: true, steps: 1, ...more });
  const tasks = [
    k("recipe:report", "site", { family: "reports" }), k("refund", "site", { changes: true }), k("look-up", "site", { picks: ["person"] }),
    k("up", "old"), k("up", "site"), k("certificate", "site"), k("links", "site"),
  ];
  expect(nextTasks(tasks, ["site"]).map((x) => x.id)).toEqual(["up", "certificate"]);
  expect(nextTasks(tasks, [])).toEqual([]);
  const site = [k("task:site:up", "site"), k("task:site:certificate", "site"), k("task:site:links", "site")];
  expect(nextTasks(site, ["site"], ["site"]).map((x) => x.id)).toEqual(["task:site:links"]);
});

test("a check the person turned off stays off", () => {
  const r = (key: string, more: Partial<ReadyRoutine> = {}): ReadyRoutine => ({ key, name: key, description: "", available: true, on: false, ...more });
  const ready = [r("morning_check"), r("check_up"), r("site_down", { id: "site-down" }), r("weekly", { id: "weekly", on: true }), r("absent", { available: false }),
    r("leaving", { task: "recipe:someone_leaving" }), r("asks", { inputs: [{ key: "to", label: "To", type: "emails", required: true }] })];
  expect(toTurnOn(ready).map((x) => x.key)).toEqual(["morning_check", "check_up"]);
});

test("a tile's guide is the one that names it", () => {
  const guides = [
    { title: "Office", url: "https://example.org/office", kinds: ["google", "microsoft"] },
    { title: "Accounts", url: "https://example.org/accounts" },
  ];
  expect(guideFor(guides, "microsoft")?.title).toBe("Office");
  expect(guideFor(guides, "files")).toBeUndefined();
  expect(guideFor([], "google")).toBeUndefined();
});
