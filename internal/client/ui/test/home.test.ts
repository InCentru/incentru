// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { homeView } from "../src/places/home";
import { example } from "./example";

const morning = new Date(2026, 0, 5, 9);

test("what needs the person, counted as the tray counts it", () => {
  const v = homeView(example(), morning);
  expect(v.title).toBe("Good morning. 2 things need you.");
  expect(v.needs.map((n) => [n.key, n.dot])).toEqual([["changes", "warn"], ["system-signin/Helpdesk", "bad"]]);
  expect(v.needs[0]).toMatchObject({
    title: "1 change waits for your OK", lines: ["Turn off Priya Nair in Staff · Example AI asked"],
    button: { label: "Review it", href: "#approvals/abcd2345" },
  });
  expect(v.empty).toBe(false);
});

test("each system in words", () => {
  expect(homeView(example(), morning).systems.map((s) => [s.name, s.dot, s.words])).toEqual([
    ["Staff", "ok", "Working · 214 people"],
    ["Helpdesk", "bad", "Needs you: sign in again"],
  ]);
  expect(homeView({ ...example(), health: undefined }, morning).systems[0].words).toBe("Not checked yet");
});

test("today's line leaves out incentru's own requests", () => {
  expect(homeView(example(), morning).today).toBe("Today your AI tools made 5 requests. 1 of them asked for a change.");
  expect(homeView({ activity: { today: { tools: null } } }, morning).today).toBe("Nothing has happened yet today.");
  const own = (changes: number) => homeView({ activity: { today: { tools: [{ tool: "incentru Client", requests: 4, changes }] } } }, morning).today;
  expect(own(0)).toBe("Nothing has happened yet today.");
  expect(own(3)).toBe("You or a routine made changes today.");
});

test("nothing is claimed before it is known", () => {
  expect(homeView({}, morning).title).toBe("Good morning.");
  const quiet = { ...example(), approvals: undefined, health: { areas: [] } };
  quiet.overview.approvals_pending = 0;
  expect(homeView(quiet, new Date(2026, 0, 5, 20)).title).toBe("Good evening. Nothing needs you right now.");
});

test("the systems' tasks come first, with or without an AI tool", () => {
  const a = example();
  a.overview.ai_used = false;
  expect(homeView(a, morning).jobs.map((j) => j.href)).toEqual(["#task/recipe%3Asomeone_leaving", "#copy", "#connect", "#systems"]);
  expect(homeView({ ...a, tasks: undefined }, morning).jobs.map((j) => j.key)).toEqual(["copy", "add", "check"]);
});

test("a task an AI tool asks for says who it is for", () => {
  const a = example();
  a.approvals.changes = [{
    id: "t1", ai_tool: "example", ai_tool_name: "Example AI", tool: "run_task", state: "pending",
    summary: "Someone is leaving: 7 changes in 5 systems", names: ["priya.nair@example.org"],
  }];
  expect(homeView(a, morning).needs[0].lines).toEqual(["Someone is leaving: 7 changes in 5 systems · For priya.nair@example.org · Example AI asked"]);
});

test("a change a routine asks for names the routine", () => {
  const a = example();
  a.approvals.changes = [{ id: "r1", ai_tool: "", routine: "Nightly cleanup", state: "pending", summary: "Remove old accounts: 2 changes in 1 system" }];
  expect(homeView(a, morning).needs[0].lines).toEqual(["Remove old accounts: 2 changes in 1 system · Nightly cleanup asked"]);
});

test("what a routine found waits on Home until it is seen", () => {
  const run = (id: string, found: { system: string; says: string }[]) => ({
    id, routine: "morning-check", name: "Morning check", trigger: "schedule", started: "2026-01-05T08:00:00Z",
    headline: "", state: "found", state_words: "", found: found.map((f) => ({ ...f, count: 1 })),
  });
  const one = run("0123456789abcdef", [{ system: "Example Website", says: "The certificate of Example Website runs out in 9 days" }]);
  const v = homeView({ ...example(), findings: [one] }, morning);
  expect(v.title).toBe("Good morning. 3 things need you.");
  expect(v.needs.map((n) => n.key)).toEqual(["changes", "routine:0123456789abcdef", "system-signin/Helpdesk"]);
  expect(v.needs[1]).toMatchObject({
    dot: "warn", title: "Morning check found something", lines: ["The certificate of Example Website runs out in 9 days"],
    button: { label: "Open Example Website", href: "#connections/Example%20Website" }, seen: "0123456789abcdef",
  });
  const two = run("fedcba9876543210", [{ system: "Staff", says: "a" }, { system: "Helpdesk", says: "b" }]);
  expect(homeView({ ...example(), findings: [two] }, morning).needs[1].button)
    .toEqual({ label: "See the routine", href: "#routine/morning-check" });
});

test("a website that is down is one card: the routine's, or the health check's without it", () => {
  const down = (watched: boolean) => ({
    ...example(), approvals: undefined, overview: { ...example().overview, approvals_pending: 0 },
    health: { areas: [{ id: "systems", items: [{
      id: "system-unreachable", subject: "Website", problem: true, watched, text: "incentru can't reach Website.", fix: { label: "Try again", action: "test_system" },
    }] }] },
  });
  const run = {
    id: "0123456789abcdef", routine: "site-down", name: "Tell me when the website is down", trigger: "found", started: "2026-01-05T08:00:00Z",
    headline: "", state: "found", state_words: "", found: [{ system: "Website", says: "example.org is down", count: 1 }],
  };
  expect(homeView({ ...down(true), findings: [run] }, morning).needs.map((n) => n.key)).toEqual(["routine:0123456789abcdef"]);
  expect(homeView(down(true), morning).title).toBe("Good morning. Nothing needs you right now.");
  expect(homeView(down(false), morning).needs.map((n) => n.key)).toEqual(["system-unreachable/Website"]);
});

test("a job no task does is offered as a new task, and one an AI tool wrote to be saved", () => {
  const steps = homeView({ ...example(), offer: { key: "steps:1", times: 3, title: "List orders, Add a note", systems: ["Shop"], steps: ["action:Shop:list"], request: "Write it" } }, morning).offer!;
  expect(steps).toMatchObject({ button: "Make a task", href: "#own-task/new" });
  const written = homeView({ ...example(), offer: { key: "written:1", times: 3, title: "Orders this week", systems: ["Shop"], written: "written:ab" } }, morning).offer!;
  expect(written).toMatchObject({ button: "See and save the task", href: "#own-task/written%3Aab" });
});

test("a job AI tools did several times is offered, and does not count as something that needs you", () => {
  const plain = homeView(example(), morning);
  expect(plain.offer).toBeNull();
  const task = { key: "task:Shop:spam_accounts", times: 6, title: "Find spam accounts", systems: ["Shop"], task: "task:Shop:spam_accounts" };
  const v = homeView({ ...example(), offer: task }, morning);
  expect(v.title).toBe(plain.title);
  expect(v.offer).toMatchObject({
    title: "Your AI did this 6 times in the last 30 days",
    lines: ["Find spam accounts · Shop", "A task can do this without using AI. You choose what it does, and see any change before it's made."],
    button: "Open the task", href: "#task/task%3AShop%3Aspam_accounts",
  });
  const routine = { name: "Tickets past their due date", when: { schedule: { every: "weekdays", at: "09:00" } }, do: [] };
  const check = homeView({ ...example(), offer: { key: "a:b", times: 5, title: routine.name, systems: ["Helpdesk"], routine } }, morning).offer!;
  expect(check.button).toBe("Set up a routine");
  expect(check.href).toBe("#routine/new");
  expect(check.lines[1]).toContain("tell you when it finds something");
  const report = homeView({ ...example(), offer: { ...task, routine } }, morning).offer!;
  expect(report).toMatchObject({ button: "Set up a routine", href: "#routine/new" });
  expect(report.lines[1]).toBe("incentru can do it by itself, without using AI.");
});
