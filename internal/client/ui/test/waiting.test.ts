// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { needs, offer, today, unfinished } from "../src/places/waiting";
import { example } from "./example";

test("problems the person can fix wait, and those that are their own choice don't", () => {
  expect(needs(example()).map((n) => [n.key, n.dot])).toEqual([["system-signin/Helpdesk", "bad"]]);
  expect(needs({})).toEqual([]);
});

test("today's line leaves out incentru's own requests", () => {
  expect(today(example())).toBe("Today your AI tools made 5 requests. 1 of them asked for a change.");
  expect(today({ activity: { today: { tools: null } } })).toBe("Nothing has happened yet today.");
  const own = (changes: number) => today({ activity: { today: { tools: [{ tool: "incentru Client", requests: 4, changes }] } } });
  expect(own(0)).toBe("Nothing has happened yet today.");
  expect(own(3)).toBe("You or a routine made changes today.");
});

test("the setup is unfinished until its questions are answered or skipped", () => {
  const a = example();
  expect(unfinished(a)).toBe(false);
  a.overview = { ...a.overview, first_run_closed: false, ai_used: false };
  expect(unfinished(a)).toBe(true);
  expect(unfinished({ ...a, connections: [] })).toBe(false);
});

test("what a routine found waits until it is seen", () => {
  const run = (id: string, found: { system: string; says: string }[]) => ({
    id, routine: "morning-check", name: "Morning check", trigger: "schedule", started: "2026-01-05T08:00:00Z",
    headline: "", state: "found", state_words: "", found: found.map((f) => ({ ...f, count: 1 })),
  });
  const one = run("0123456789abcdef", [{ system: "Example Website", says: "The certificate of Example Website runs out in 9 days" }]);
  const v = needs({ ...example(), findings: [one] });
  expect(v.map((n) => n.key)).toEqual(["routine:0123456789abcdef", "system-signin/Helpdesk"]);
  expect(v[0]).toMatchObject({
    dot: "warn", title: "Morning check found something", lines: ["The certificate of Example Website runs out in 9 days"],
    button: { label: "Open Example Website", href: "#connections/Example%20Website" }, seen: "0123456789abcdef",
  });
  const two = run("fedcba9876543210", [{ system: "Staff", says: "a" }, { system: "Helpdesk", says: "b" }]);
  expect(needs({ ...example(), findings: [two] })[0].button)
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
  expect(needs({ ...down(true), findings: [run] }).map((n) => n.key)).toEqual(["routine:0123456789abcdef"]);
  expect(needs(down(true))).toEqual([]);
  expect(needs(down(false)).map((n) => n.key)).toEqual(["system-unreachable/Website"]);
});

test("a job no task does is offered as a new task, and one an AI tool wrote to be saved", () => {
  const steps = offer({ ...example(), offer: { key: "steps:1", times: 3, title: "List orders, Add a note", systems: ["Shop"], steps: ["action:Shop:list"], request: "Write it" } })!;
  expect(steps).toMatchObject({ button: "Make a task", href: "#own-task/new" });
  const written = offer({ ...example(), offer: { key: "written:1", times: 3, title: "Orders this week", systems: ["Shop"], written: "written:ab" } })!;
  expect(written).toMatchObject({ button: "See and save the task", href: "#own-task/written%3Aab" });
});

test("a job AI tools did several times is offered, and does not count as something that needs you", () => {
  expect(offer(example())).toBeNull();
  const task = { key: "task:Shop:spam_accounts", times: 6, title: "Find spam accounts", systems: ["Shop"], task: "task:Shop:spam_accounts" };
  const a = { ...example(), offer: task };
  expect(needs(a)).toEqual(needs(example()));
  expect(offer(a)).toMatchObject({
    title: "Your AI did this 6 times in the last 30 days",
    lines: ["Find spam accounts · Shop", "A task can do this without using AI. You choose what it does, and see any change before it's made."],
    button: "Open the task", href: "#task/task%3AShop%3Aspam_accounts",
  });
  const routine = { name: "Tickets past their due date", when: { schedule: { every: "weekdays", at: "09:00" } }, do: [] };
  const check = offer({ ...example(), offer: { key: "a:b", times: 5, title: routine.name, systems: ["Helpdesk"], routine } })!;
  expect(check.button).toBe("Set up a routine");
  expect(check.href).toBe("#routine/new");
  expect(check.lines[1]).toContain("tell you when it finds something");
  const report = offer({ ...example(), offer: { ...task, routine } })!;
  expect(report).toMatchObject({ button: "Set up a routine", href: "#routine/new" });
  expect(report.lines[1]).toBe("incentru can do it by itself, without using AI.");
});
