// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Approval, ApprovalDetail } from "../src/lib/approvals";
import { app, clearCache, refreshOverview } from "../src/lib/store.svelte";
import Waiting from "../src/places/Waiting.svelte";
import { example } from "./example";
import "./pages";

type Change = Approval & Partial<ApprovalDetail>;
let changes: Change[] = [];
let sent: { path: string; body: any }[] = [];
let read: string[] = [];
let asked: string[] = [];
let fails: Record<string, string> = {};
let narrow = false;
let drawn: object | undefined;

/** What the new run of the routine has come to. */
let afterReading: () => object;
/** What a check of the routine finds. */
let plan: object;
const soon = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString();
const change = (id: string, more: Partial<Change> = {}): Change => ({
  id, ai_tool: "example", ai_tool_name: "Example AI", tool: "staff_update", connection: "Staff", action: "update",
  requested: soon(-1), expires: soon(9), state: "pending", names: [], summary: `Change ${id}`, title: "Change a person",
  simple: true, input: "{}", input_ai: "{}", filled: 0, values_kept: true,
  preview: { target: id, undo: "yes", rows: [{ field: "Title", before: "Analyst", has_before: true, after: "Lead", change: true }] } as any,
  ...more,
} as Change);
const set = (id: string, more: Partial<Change>) => (changes = changes.map((c) => (c.id === id ? { ...c, ...more } : c)));

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  changes = [];
  sent = [];
  read = [];
  asked = [];
  fails = {};
  afterReading = () => ({ id: "run1", state: "waiting", headline: "It asks you." });
  narrow = false;
  app.route = { name: "approvals", hash: "#approvals" } as typeof app.route;
  vi.stubGlobal("matchMedia", () => ({ matches: narrow, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.split("?")[0];
    asked.push(path);
    const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
    if (init?.method === "POST") {
      const body = init.body ? JSON.parse(init.body as string) : undefined;
      sent.push({ path, body });
      if (path === "/api/approvals/decide") {
        return answer({ results: body.ids.map((id: string) => {
          if (fails[id]) return { id, error: fails[id] };
          set(id, { state: body.decision === "approve" ? "approved" : "rejected", decided: new Date().toISOString(), reason: body.reason });
          return { id, state: "approved" };
        }) });
      }
      if (path.endsWith("/check")) return answer(plan);
      return answer(path.endsWith("/run") ? { id: "run1", state: "running", headline: "Working on it…" } : {});
    }
    if (path === "/api/routine-runs/run1") return answer(afterReading());
    for (const c of changes) if (c.state === "pending" && Date.parse(c.expires) <= Date.now()) set(c.id, { state: "expired" });
    if (path === "/api/overview") return answer({ ...example().overview, approvals_pending: changes.filter((c) => c.state === "pending").length, waiting: 0 });
    if (path === "/api/approvals") return answer({ on: true, changes });
    if (path.startsWith("/api/approvals/")) {
      const id = path.split("/")[3];
      read.push(id);
      const c = changes.find((x) => x.id === id);
      return c ? answer(c) : answer({ error: "There is no such change." }, 404);
    }
    if (path === "/api/connections") return answer(example().connections);
    if (path === "/api/health") return answer({ areas: [] });
    return answer([]);
  });
});
afterEach(() => {
  if (drawn) unmount(drawn);
  drawn = undefined;
  clearCache();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function later(ms = 50) {
  await vi.advanceTimersByTimeAsync(ms);
  flushSync();
}
async function show(...list: Change[]) {
  changes = list;
  drawn = mount(Waiting, { target: document.body });
  await later();
}
/** again is the list coming in anew, as when the counts in the menu changed. */
async function again() {
  await refreshOverview();
  flushSync();
  await later();
}
const main = () => document.querySelector<HTMLElement>(".open")!;
const rows = () => [...document.querySelectorAll("nav li")].map((e) => e.textContent!.trim());
const button = (text: string) => [...document.querySelectorAll("button")].find((b) => b.textContent!.trim() === text);
async function press(text: string) {
  button(text)!.click();
  await later();
}

test("twenty at once: one group and two others, all answered but the one that fails", async () => {
  const many = Array.from({ length: 18 }, (_, i) => change(`g${i}`, { kind: "k", requested: soon(-2) }));
  await show(change("x"), change("y", { stopped: "It would turn off 40 people.", routine: "Leavers" }), ...many);
  expect(rows()).toHaveLength(3);
  fails.g3 = "This change was already decided.";
  [...document.querySelectorAll<HTMLAnchorElement>("nav a")].find((e) => e.textContent!.includes("18 requests"))!.click();
  await later();
  await press("Approve 18 changes");
  expect(sent).toHaveLength(1);
  expect(sent[0].body.ids).toHaveLength(18);
  expect(main().textContent).toContain("You said yes to 17 changes.");
  expect(main().textContent).toContain("1 was not answered: its row says why.");
  expect([...main().querySelectorAll("[role=alert]")].map((e) => e.textContent)).toEqual(["This change was already decided."]);
  expect(changes.filter((c) => c.state === "approved")).toHaveLength(17);
});

test("a group is approved only after each change that says more was looked at", async () => {
  await show(change("a", { kind: "k" }), change("b", { kind: "k", simple: false }));
  expect(button("Approve 2 changes")!.disabled).toBe(true);
  expect(main().textContent).toContain("Look at 1 more first");
  await press("Look");
  expect(main().textContent).toContain("Analyst");
  expect(button("Approve 2 changes")!.disabled).toBe(false);
  // One that comes meanwhile is shown, and nobody ticked it.
  changes = [...changes, change("c", { kind: "k" })];
  await again();
  expect([...main().querySelectorAll<HTMLInputElement>("input[type=checkbox]")].map((e) => e.checked)).toEqual([true, true, false]);
  await press("Approve 2 changes");
  expect(sent[0].body.ids).toEqual(["a", "b"]);
});

test("a change that ends while it is open says so, and keeps what was read", async () => {
  await show(change("a", { expires: soon(1) }));
  expect(button("Approve")).toBeDefined();
  await later(61_000);
  expect(button("Approve")).toBeUndefined();
  expect(main().textContent).toContain("It ended before you answered. Ask your AI tool to try again.");
  expect(main().textContent).toContain("Analyst");
  expect(main().textContent).toContain("Nothing else waits for you.");
});

test("a change answered somewhere else says when and from where", async () => {
  await show(change("a"), change("b"));
  set("a", { state: "rejected", decided: new Date().toISOString(), decided_by: "Priya's phone" });
  await again();
  expect(button("Approve")).toBeUndefined();
  expect(main().textContent).toMatch(/Answered at .+ from Priya's phone\./);
  expect(main().textContent).toContain("Next: Change b");
  expect(document.querySelector("[role=alert]")).toBeNull();
});

test("an answer that comes too late shows what happened, not an error", async () => {
  await show(change("a"));
  set("a", { state: "approved", decided: new Date().toISOString(), decided_by: "Priya's phone" });
  fails.a = "This change was already decided.";
  await press("Approve");
  expect(document.querySelector("[role=alert]")).toBeNull();
  expect(main().textContent).toContain("from Priya's phone");
});

test("after the last one the page says so, stays, and tells what came of it", async () => {
  await show(change("a"));
  await press("Approve");
  expect(sent[0].body).toEqual({ ids: ["a"], decision: "approve", reason: "" });
  expect(rows()[0]).toMatch(/you said yes at/);
  expect(main().textContent).toContain("Your AI tool may go ahead once.");
  expect(main().textContent).toContain("Nothing else waits for you.");
  set("a", { state: "used", result: { ok: true } });
  await later(3100);
  expect(main().textContent).toContain("Done.");
});

test("an approval that nothing uses is looked at for two minutes, and no longer", async () => {
  changes = [change("1", { state: "approved", decided: soon(0) })];
  app.route = { name: "approvals", hash: "#approvals/1", arg: "1" } as typeof app.route;
  await show(...changes);
  expect(main().textContent).toContain("Your AI tool may go ahead once.");
  for (let i = 0; i < 13; i++) await later(10_000);
  expect(main().textContent).toContain("It has not gone ahead yet");
  const looks = read.length;
  await later(30_000);
  expect(read.length).toBe(looks);
});

test("a new request never takes the place of the open one", async () => {
  await show(change("a", { requested: soon(-5) }));
  changes = [change("b"), ...changes];
  await again();
  expect(rows()[0]).toContain("Change b");
  expect(main().querySelector("h2")!.textContent).toBe("Change a");
});

test("words for the AI tool are a no that it reads, and typing them survives a new list", async () => {
  await show(change("a"));
  await press("Tell it something");
  const words = document.querySelector("textarea")!;
  words.value = "Not this person.";
  words.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
  expect(main().textContent).toContain("This request ends without a change.");
  changes = [...changes, change("b")];
  await again();
  expect(document.querySelector("textarea")!.value).toBe("Not this person.");
  await press("Send");
  expect(sent[0].body).toEqual({ ids: ["a"], decision: "reject", reason: "Not this person.", tell: true });
  expect(main().textContent).toContain("it may ask again");
});

test("a routine gets no words", async () => {
  await show(change("a", { routine: "Leavers" }));
  expect(button("Refuse")).toBeDefined();
  expect(button("Tell it something")).toBeUndefined();
});

test("somebody else's change has no yes here", async () => {
  await show(change("a", { not_yours: true, may_refuse: true, needs_ok: ["Mara Ionescu"] }));
  expect(button("Approve")).toBeUndefined();
  expect(button("Refuse")).toBeDefined();
  expect(main().textContent).toContain("Somebody else decides on this. It waits for Mara Ionescu.");
});

test("the AI's view hides what the AI doesn't have", async () => {
  await show(change("a", { preview_ai: { target: "[person 1]", rows: [{ before_hidden: true, after: "Lead" }] } }));
  const seen = () => [...main().querySelectorAll("tbody td")].map((e) => e.textContent!.trim());
  expect(seen().join()).toContain("Analyst");
  await press("What Example AI sees");
  expect(main().querySelector("tbody")!.textContent).toContain("hidden");
  expect(main().querySelector("tbody")!.textContent).toContain("Lead");
});

test("a switch between two views that are alike is left out", async () => {
  await show(change("a", { preview_ai: { target: "a", rows: [{ before: "Analyst", after: "Lead" }] } }));
  expect(button("What Example AI sees")).toBeUndefined();
});

test("the title and the reason change with the switch", async () => {
  await show(change("a", {
    summary: "Unlock Priya Nair’s account", summary_parts: [{ text: "Unlock " }, { text: "Priya Nair", seen: "[name 1]" }, { text: "’s account" }],
    why: "Mei Chen asked", why_parts: [{ text: "Mei Chen", hidden: true }, { text: " asked" }],
  }));
  const shown = (e: Element) => { const c = e.cloneNode(true) as Element; c.querySelectorAll("[aria-hidden]").forEach((x) => x.remove()); return c.textContent!.replace(/\s+/g, " ").trim(); };
  const title = () => shown(main().querySelector(".ask h2")!);
  expect(title()).toBe("Unlock Priya Nair’s account");
  await press("What Example AI sees");
  expect(title()).toBe("Unlock [name 1]’s account");
  expect(shown(main().querySelector(".ask")!)).toContain("hidden asked");
});

test("the steps of a task are one list, each with its system and whether it can be taken back", async () => {
  const step = (does: string, system: string, more: object) => ({ does, summary: `${does} (${system})`, target: "Felix Novak", system, ...more }) as any;
  await show(change("a", { tool: "run_task", task: "Leaving", preview: undefined, steps: [
    { summary: "Only the first 200 are included." } as any,
    step("Turn off Felix Novak’s account", "directory", { undo: "yes", undo_how: "Turn it on again.", rows: [{ field: "Person", after: "Felix Novak" }, { field: "Account", before: "turned on", has_before: true, after: "turned off" }] }),
    step("Sign out Felix Novak", "devices", { undo: "no", read_failed: true, rows: [{ field: "Sessions", after: "none" }] }),
  ] }));
  const lines = [...main().querySelectorAll("li.step")].map((e) => e.textContent!.replace(/\s+/g, " "));
  expect(lines).toHaveLength(2);
  expect(lines[0]).toContain("Turn off Felix Novak’s account");
  expect(lines[0]).toContain("directory");
  expect(lines[0]).toMatch(/Account: turned on →.*turned off/);
  expect(lines[0]).not.toContain("Person");
  expect(lines[1]).toContain("cannot be taken back");
  expect(lines[1]).toContain("couldn’t read the current values");
  expect(main().textContent).toContain("Only the first 200 are included.");
  expect(main().textContent).toContain("2 steps");
  const how = main().querySelector<HTMLElement>("li.step p[id]")!;
  expect(how.hidden).toBe(true);
  await press("can be taken back");
  expect(how.hidden).toBe(false);
  expect(how.textContent).toBe("Turn it on again.");
});

test("steps with the same fields stand under each other", async () => {
  const step = (target: string) => ({ target, undo: "yes", rows: [{ field: "Title", before: "Analyst", has_before: true, after: "Lead", change: true }] }) as any;
  await show(change("a", { preview: undefined, steps: [step("Priya Nair"), step("Mara Ionescu")] }));
  expect([...main().querySelectorAll("th")].map((e) => e.textContent)).toEqual(["Who or what", "Title"]);
  expect(main().querySelectorAll("tbody tr")).toHaveLength(2);
  expect(button("Approve 2 changes")).toBeDefined();
});

test("a stopped task can be read again, left, or done after a question", async () => {
  await show(change("a", {
    stopped: "It would turn off 40 people, and it may turn off 5.", routine: "Leavers", routine_id: "r1", preview: undefined,
    runs: [
      { at: soon(-1), made: 0, changed: 0, turned_off: 40, removed: 0, read: 172, stopped: { of: "turned_off", more_than: 5, n: 40 } },
      { at: soon(-1440), made: 0, changed: 3, turned_off: 2, removed: 0, read: 214 },
      { at: soon(-2880), made: 0, changed: 3, turned_off: 33, removed: 0, read: 214, released: true },
      { at: soon(-4320), made: 0, changed: 3, turned_off: 4, removed: 0, read: 214 },
    ],
  }));
  // The run that a person let go on says nothing about a usual one.
  expect(main().querySelector("h2")!.textContent).toBe("40 would be turned off. In the last 2 runs it was never more than 4.");
  expect(main().querySelector("[role=img]")!.getAttribute("aria-label")).toContain("Your brake: 5.");
  expect(main().querySelectorAll(".slot")).toHaveLength(4);
  expect(main().querySelector(".fact")!.textContent).toContain("The run before had 214.");
  expect(button("Turn off all 40")).toBeDefined();
  plan = { id: "p1", summary: "3 changes", changes: 3, systems: [] };
  await press("Read the list again");
  // A check changes nothing; only the next press runs the routine.
  expect(sent.map((s) => s.path)).toEqual(["/api/routines/r1/check"]);
  expect(document.body.textContent).toContain("it is under the brake now. 3 changes");
  expect(button("Turn off all 40")).toBeUndefined();
  await press("Run it now");
  expect(sent[1].path).toBe("/api/routines/r1/run");
  await vi.advanceTimersByTimeAsync(600);
  await later();
  sent.splice(1, 1);
  await press("Leave it this time");
  expect(sent[1].body.decision).toBe("reject");
});

test("a routine that runs again gives way to the new question once it is there", async () => {
  await show(change("a", { stopped: "It would turn off 40 people.", routine: "Leavers", routine_id: "r1", preview: undefined }));
  let done = false;
  afterReading = () => {
    if (!done) return { id: "run1", state: "running", headline: "Working on it…" };
    changes = [change("a", { ...changes[0], state: "expired" }), change("b", { stopped: "It would turn off 39 people.", routine: "Leavers", routine_id: "r1", preview: undefined })];
    return { id: "run1", state: "waiting", headline: "It asks you." };
  };
  plan = { id: "p1", summary: "", changes: 40, brake: "39 would be turned off.", systems: [] };
  await press("Read the list again");
  expect(document.body.textContent).toContain("it is still too much. 39 would be turned off.");
  expect(button("Run it now")).toBeUndefined();
  plan = { id: "p2", summary: "2 changes", changes: 2, systems: [] };
  await press("Read the list again");
  await press("Run it now");
  await vi.advanceTimersByTimeAsync(1100);
  // While it runs, the old question takes no answer.
  expect((button("Leave it this time") as HTMLButtonElement).disabled).toBe(true);
  done = true;
  await vi.advanceTimersByTimeAsync(600);
  await later();
  expect(button("Do it anyway")).toBeUndefined();
  expect(document.body.textContent).toContain("It would turn off 39 people.");
});

test("a narrow window shows the list alone and reads no change before it is opened", async () => {
  narrow = true;
  await show(change("a"), change("b"));
  expect(rows()).toHaveLength(2);
  expect(main()).toBeNull();
  expect(read).toEqual([]);
  app.route = { name: "approvals", arg: "a", hash: "#approvals/a" } as typeof app.route;
  await later();
  expect(document.querySelector("nav")).toBeNull();
  expect(main().querySelector("a.back")).not.toBeNull();
  expect(read).toEqual(["a"]);
});

test("a paired phone asks for the changes only, and lists what was answered in the last day", async () => {
  window.incentruScope = "approvals";
  try {
    const field = { connection: "Staff", field: "department", moment: "pick" };
    await show(change("a", { field }), change("b", { state: "used", decided: soon(-60) }), change("c", { state: "used", decided: soon(-3000) }));
    expect(asked.filter((p) => /health|connections|findings|servers/.test(p))).toEqual([]);
    expect(document.querySelector(".past")!.textContent).toContain("Change b");
    expect(document.querySelector(".past")!.textContent).not.toContain("Change c");
    expect(button("Approve")).toBeDefined();
    // It may not answer this one.
    expect(button("Show it to your AI")).toBeUndefined();
    await press("Approve");
    expect(sent.length).toBe(1);
    expect(asked).not.toContain("/api/overview");
  } finally {
    delete window.incentruScope;
  }
});

test("a hidden field the AI needed can be shown to it from the change", async () => {
  await show(change("a", { field: { connection: "Staff", field: "department", moment: "pick", examples: ["Helpdesk"], label: "Team", values: ["Helpdesk", "Sales"], total: 3 } }));
  expect(document.body.textContent).toContain("Your AI tried to pick records by Team. It would get: Helpdesk, Sales (3 in all)");
  await press("Show it to your AI");
  expect(sent[0]).toEqual({ path: "/api/suggestions", body: { connection: "Staff", field: "department", answer: "show" } });
  expect(button("Approve")).toBeDefined();
});

test("how it got here ends with this request, and names an earlier one by its title", async () => {
  await show(change("a", { story: { started: soon(-9), reads: 1, changes: 0, steps: [
    { at: soon(-8), kind: "read", title: "Search people", connection: "Staff", times: 2, found: 1 },
    { at: soon(-5), kind: "asked", title: "Unlock an account", connection: "Staff", times: 1 },
  ] } }));
  const steps = [...document.querySelectorAll(".story li")].map((l) => l.textContent!.replace(/\s+/g, " "));
  expect(steps).toHaveLength(3);
  expect(steps[0]).toContain("Search people");
  expect(steps[1]).toContain("Unlock an account");
  expect(steps[1]).toContain("it asked for this too");
  expect(steps[2]).toContain("It asked for this change");
});

test("an action the user added says so, and adding one ends with it kept", async () => {
  await show(change("a", { own: true }), change("b"));
  expect(main().textContent).toContain("Yours, not checked by incentru");
  set("a", { tool: "add_action", state: "used", decided: soon(0) });
  await again();
  expect(main().textContent).toContain("Approved. The action is kept.");
});
