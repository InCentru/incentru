// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { asked, blank, left, type OwnActions, request, sending } from "../src/lib/ownactions";
import { answer as say, asking } from "../src/lib/sure.svelte";
import AddAction from "../src/parts/AddAction.svelte";

const plain = { title: "Close a ticket", description: "Closes a ticket.", changes: true, calls: ["PATCH /tickets/{ticket}"], asks: ["ticket"], gives: ["ok"], undo: "Reopen a ticket" };
const nothing: OwnActions = { can: true, integration: "http", base: "https://desk.example.org/api", actions: [], undo_with: [{ key: "own_reopen", title: "Reopen a ticket", needs: ["ticket", "note"] }] };

let shown: object | undefined;
let sent: { method: string; path: string; body: Record<string, unknown> }[] = [];
let answers: Record<string, unknown> = {};
const changed = vi.fn();

beforeEach(() => {
  document.body.replaceChildren();
  sent = [];
  answers = {};
  changed.mockClear();
  vi.stubGlobal("fetch", async (path: string, init: RequestInit = {}) => {
    const method = init.method || "GET";
    sent.push({ method, path, body: init.body ? JSON.parse(String(init.body)) : {} });
    return new Response(JSON.stringify(answers[`${method} ${path}`] ?? {}));
  });
});
afterEach(() => {
  if (shown) unmount(shown);
  shown = undefined;
  vi.unstubAllGlobals();
});

const settle = async (ms = 20) => { await new Promise((ok) => setTimeout(ok, ms)); flushSync(); };
const open = (own: Partial<OwnActions> = {}) => {
  shown = mount(AddAction, { target: document.body, props: { system: "desk", own: { ...nothing, ...own }, changed } });
  flushSync();
};
const buttons = () => [...document.querySelectorAll("button")].map((b) => b.textContent!.trim());
async function press(name: string) {
  const b = [...document.querySelectorAll("button")].find((x) => x.textContent!.trim() === name);
  if (!b) throw new Error(`no button ${name}: ${buttons().join(", ")}`);
  b.click();
  await settle();
}
const field = (id: string) => document.getElementById(id) as HTMLInputElement;
function write(id: string, value: string) {
  field(id).value = value;
  field(id).dispatchEvent(new Event(field(id).tagName === "SELECT" ? "change" : "input", { bubbles: true }));
  flushSync();
}

test("a form is sent with a row for every name in braces, and without what does not apply", () => {
  const f = { ...blank(), address: "/tickets/{ticket}?x={ticket}", changes: true, method: "PATCH", undo: "own_reopen", undo_with: { note: "why", ticket: "ticket" },
    sends: [{ field: "note", type: "text", value: "{why}" }], list: true };
  f.asks = { why: { help: "Why.", type: "choice", options: "a\nb", optional: true }, gone: { help: "Old.", type: "text", options: "", optional: false } };
  expect(asked(f)).toEqual(["ticket", "why"]);
  expect(left(f, nothing.undo_with)).toEqual(["note"]);
  const out = sending(f, nothing.undo_with);
  expect(out.asks.map((a) => [a.name, a.help, a.options])).toEqual([["ticket", "", [""]], ["why", "Why.", ["a", "b"]]]);
  expect([out.undo, out.undo_with, out.list, out.gives]).toEqual(["own_reopen", [{ field: "note", from: "why" }], false, []]);
  const looks = sending({ ...f, changes: false }, nothing.undo_with);
  expect([looks.method, looks.sends, looks.undo, looks.undo_with, looks.list, looks.asks.map((a) => a.name)]).toEqual(["GET", [], "", [], true, ["ticket"]]);
});

test("the request for an AI tool names the system and what is needed", () => {
  expect(request("desk", " close a ticket. ")).toContain("to desk that does this: close a ticket.");
  expect(request("desk", "")).toContain("Ask me what it should do.");
});

test("problems stand at their field, follow the typing, and going back keeps what was written", async () => {
  answers["POST /api/own-actions/check"] = { key: "", problems: [{ field: "title", text: "Give the action a name." }, { field: "asks.0.help", text: "Say what it is." }] };
  open();
  await press("Something missing? Add it");
  document.querySelector("textarea")!.value = "Close a ticket";
  document.querySelector("textarea")!.dispatchEvent(new Event("input", { bubbles: true }));
  await press("Fill in a form");
  expect(field("own-description").value).toBe("Close a ticket");
  expect(field("own-ask-0")).toBeNull();
  await press("Changes something");
  write("own-address", "/tickets/{ticket}");
  expect(field("own-ask-0")).not.toBeNull();
  await press("See what it does");
  expect(document.activeElement).toBe(field("own-title"));
  expect(field("own-title").closest(".field")!.textContent).toContain("Give the action a name.");
  expect(field("own-ask-0").closest(".line")!.textContent).toContain("Say what it is.");

  answers["POST /api/own-actions/check"] = { key: "close", problems: [{ field: "asks.0.help", text: "Say what it is." }] };
  write("own-title", "Close a ticket");
  await settle(500);
  expect(document.body.textContent).not.toContain("Give the action a name.");

  answers["POST /api/own-actions/check"] = { key: "close", plain };
  write("own-ask-0", "The ticket's number.");
  await press("See what it does");
  expect(document.body.textContent).toContain("PATCH /tickets/{ticket}");
  await press("Change it");
  expect([field("own-title").value, field("own-address").value, field("own-ask-0").value]).toEqual(["Close a ticket", "/tickets/{ticket}", "The ticket's number."]);
  await press("Not now");
  await press("Something missing? Add it");
  await press("Fill in a form");
  expect(field("own-title").value).toBe("Close a ticket");
});

test("a change is shown before it is made, and nothing is sent to the system before a click", async () => {
  answers["POST /api/own-actions/check"] = { key: "close", plain };
  answers["POST /api/own-actions/try"] = { id: "t1", form: { id: "action:desk:own_close", title: "Close a ticket", changes: true, inputs: [{ key: "ticket", label: "Ticket", type: "number", required: true }], steps_by_system: [] } };
  answers["POST /api/own-actions/try/t1/preview"] = { id: "p1", changes: 1, expires: new Date(Date.now() + 60_000).toISOString(), systems: [{ system: "desk", steps: [{ id: "s", title: "Close a ticket", changes: true, items: [] }] }] };
  answers["POST /api/own-actions"] = { key: "own_close", id: "action:desk:own_close" };
  open({ also: ["second-desk"], missing: [{ id: "m1", need: "close a ticket", times: 2, last: new Date().toISOString() }] });
  await press("Add it");
  await press("Fill in a form");
  await press("See what it does");
  expect(document.body.textContent).toContain("It is added to second-desk too.");
  await press("Try it");
  const calls = () => sent.map((s) => s.path.replace("/api/own-actions", ""));
  expect(calls()).toEqual(["/check", "/try"]);
  expect([...document.querySelectorAll("button")].find((b) => b.textContent!.trim() === "See what it would change")!.disabled).toBe(true);
  write("try-ticket", "8");
  await press("See what it would change");
  expect(calls()).toEqual(["/check", "/try", "/try/t1/preview"]);
  expect(buttons()).toContain("Yes, do it");
  await press("Keep it");
  expect(sent.at(-1)).toMatchObject({ method: "POST", path: "/api/own-actions", body: { system: "desk", missing: "m1" } });
  expect(changed).toHaveBeenCalledOnce();
  expect(document.querySelector('a[href="#task/action:desk:own_close"], a[href*="own_close"]')).not.toBeNull();
});

test("a draft from an AI tool can be tried and answered here", async () => {
  answers["POST /api/own-actions/try"] = { id: "t2", form: { id: "x", title: "Close a ticket", changes: true, inputs: [], steps_by_system: [] } };
  answers["POST /api/approvals/decide"] = { results: [{ id: "c1", state: "used" }] };
  open({ drafts: [{ approval: "c1", plain, tool: "your AI tool", expires: new Date().toISOString() }] });
  await press("Try it");
  expect(sent.at(-1)!.body).toEqual({ system: "desk", approval: "c1" });
  await press("Keep it");
  expect(sent.at(-1)!.body).toMatchObject({ ids: ["c1"], decision: "approve" });
  expect(changed).toHaveBeenCalledOnce();
});

test("removing an action names what uses it, and asks first", async () => {
  open({ actions: [{ key: "close", plain, same: "Set a ticket's state", used_by: ["Weekly tidy-up"] }], broken: [{ key: "old", why: "it can't be read" }] });
  expect(document.body.textContent).toContain("Left out: it can't be read");
  await press("Use that one");
  expect(asking.now!.text).toContain("Weekly tidy-up");
  say(false);
  await settle();
  expect(sent).toEqual([]);
  await press("Use that one");
  say(true);
  await settle();
  expect(sent[0]).toMatchObject({ method: "DELETE", path: "/api/own-actions/http/close" });
  expect(changed).toHaveBeenCalledOnce();
});

test("the actions chosen are saved as an integration, and what goes with them is said", async () => {
  const link = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:x", revokeObjectURL: () => {} }));
  answers["POST /api/own-actions/save"] = { name: "our_desk.zip", type: "application/zip", data: "AA==" };
  open({ can_save: true, key_header: true, actions: [{ key: "close", plain }, { key: "reopen", plain: { ...plain, title: "Reopen a ticket" } }] });
  await press("Save as an integration");
  expect(document.body.textContent).toContain("API key header");
  const name = document.querySelector<HTMLInputElement>("input.in")!;
  expect(name.value).toBe("desk");
  name.value = "Our Desk";
  name.dispatchEvent(new Event("input", { bubbles: true }));
  document.querySelectorAll<HTMLInputElement>("input[type=checkbox]")[1].click();
  flushSync();
  await press("Save the .zip");
  expect(sent.at(-1)).toEqual({ method: "POST", path: "/api/own-actions/save", body: { system: "desk", name: "Our Desk", actions: ["close"] } });
  expect(link).toHaveBeenCalledOnce();
  expect(document.querySelector("[role=status]")!.textContent).toContain("incentru integrations install --dev our_desk");
  link.mockRestore();
});

test("a system that has an integration of its own doesn't offer to save one", () => {
  open({ actions: [{ key: "close", plain }] });
  expect(buttons()).not.toContain("Save as an integration");
});
