// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import type { ReachSettings } from "../src/lib/types";
import { expect, test } from "vitest";
import type { ReadyRoutine, TaskSummary } from "../src/lib/types";
import { aiOptions, fitting, guideFor, holds, jobs, names, nextTasks, NO_AI, setupTool, WORDS } from "../src/places/firstrun";
import { settingsRows } from "../src/places/settings";
import { picks } from "../src/places/systems";

const connector = (key: string, name: string, category: string) => ({ key, name, category });
const all = picks([connector("website", "Website", "website"), connector("ldap", "LDAP", "directory"), connector("sso", "Sign-in", "identity"), connector("desk", "Desk", "helpdesk")],
  [{ key: "sheets", name: "Sheets", category: "database", latest: "1.0.0" }], [], () => false);

test("a word lists the systems it stands for, also those of the marketplace", () => {
  expect(fitting(all, "site").map((p) => p.key)).toEqual(["website"]);
  expect(fitting(all, "people").map((p) => p.key)).toEqual(["ldap", "sso"]);
  expect(fitting(all, "data").map((p) => p.key)).toEqual(["sheets"]);
  expect(fitting(all, "other")).toHaveLength(all.length);
  expect(WORDS).toHaveLength(7);
});

test("what a system holds is said in two counts at most", () => {
  expect(holds([{ label: "People", n: 214 }, { label: "Orders", n: 0 }, { label: "Shared drives", n: 3 }, { label: "Groups", n: 9 }])).toBe("214 people, 3 shared drives");
  expect(holds(null)).toBe("");
  expect(names(["a", "b", "c"])).toBe("a, b and c");
});

test("none is the last answer, and only a tool found here is set up", () => {
  const tools = [
    { id: "editor", name: "An editor", installed: true, can_write: true },
    { id: "absent", name: "Absent", installed: false, can_write: true },
    { id: "done", name: "Done", installed: true, can_write: true, configured: true },
  ];
  expect(aiOptions(tools).map((o) => o.id)).toEqual(["editor", "done", "other", NO_AI]);
  expect(setupTool(NO_AI, tools)).toBeUndefined();
  expect(setupTool("other", tools)).toBeUndefined();
  expect(setupTool("editor", tools)?.id).toBe("editor");
  expect(setupTool("done", tools)).toBeUndefined();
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

const task = (id: string, system: string, more: Partial<TaskSummary> = {}): TaskSummary =>
  ({ id, title: id, systems: [system], changes: false, report: true, steps: 1, ...more });

test("the tasks offered answer now, on the systems just added", () => {
  const tasks = [task("refund", "site", { changes: true }), task("look-up", "site", { picks: ["person"] }), task("up", "old"), task("up", "site"), task("certificate", "site"), task("links", "site")];
  expect(nextTasks(tasks, ["site"]).map((x) => x.id)).toEqual(["up", "certificate"]);
  expect(nextTasks(tasks, [])).toEqual([]);
});

test("a routine is offered when it needs no answers and the person did not turn it off", () => {
  const r = (key: string, more: Partial<ReadyRoutine> = {}): ReadyRoutine => ({ key, checks: key === "check_up" ? [] : [key], name: key, description: "", when: "every day", available: true, on: false, ...more });
  const ready = [r("morning_check"), r("check_up"), r("site_down", { id: "site-down" }), r("weekly", { id: "weekly", on: true }), r("absent", { available: false }),
    r("asks", { inputs: [{ key: "to", label: "To", type: "emails", required: true }] })];
  const offered = (on: boolean) => jobs(ready.map((x) => (x.key === "site_down" ? { ...x, on } : x)), [task("up", "site")], ["site"]).map((j) => [j.kind, j.id, j.has]);
  expect(offered(false)).toEqual([["routine", "morning_check", undefined], ["task", "up", undefined]]);
  expect(offered(true)).toEqual([["routine", "site_down", "site-down"], ["routine", "morning_check", undefined], ["task", "up", undefined]]);
});

test("a system's guide is the one that names its kind", () => {
  const guides = [{ title: "Office", url: "https://example.org/office", kinds: ["google", "microsoft"] }, { title: "Desk", url: "https://example.org/desk", kinds: ["help"] }];
  expect(guideFor(guides, "microsoft_365", "directory")?.title).toBe("Office");
  expect(guideFor(guides, "desk", "helpdesk")?.title).toBe("Desk");
  expect(guideFor(guides, "ldap", "directory")).toBeUndefined();
});

test("the first five choices keep direct answers and rank routines by matching checks", () => {
  const ready = Array.from({ length: 7 }, (_, i) => ({
    key: String(i), name: "Check", description: "All possible checks", when: "every day", available: true, on: false,
    checks: Array.from({ length: i }, (_, j) => String(j)),
  }));
  const choices = jobs(ready, [task("list", "people")], ["people"]);
  expect(choices.map((j) => j.id)).toEqual(["6", "5", "4", "3", "list"]);
  expect(choices[0].line).toBe("0, 1, 2, 3, 4, 5");
});
