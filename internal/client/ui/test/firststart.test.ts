// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { app, go } from "../src/lib/store.svelte";
import Brief from "../src/parts/Brief.svelte";
import Gate from "../src/parts/Gate.svelte";
import SystemForm from "../src/parts/SystemForm.svelte";
import AddSystem from "../src/places/AddSystem.svelte";
import FirstRun from "../src/places/FirstRun.svelte";
import { forget } from "../src/places/first/state.svelte";

const PASSWORD = "Winter2019!";
const script = `Connect-Directory dc01.example.org\n$user = "svc-sync"\n$password = "${PASSWORD}"\n`;
const view = {
  ID: "", Name: "nightly.ps1", Language: "PowerShell", Text: "Connect-Directory [server 1]\n$user = \"[login 1]\"\n$password = \"[password 1]\"\n", Off: [], Request: "", Task: "", Ask: false,
  Marks: [{ Token: "[password 1]", Kind: "password", Value: PASSWORD, Sure: true, SignIn: true, Lines: [3] }],
  Systems: [{ Key: "ldap", Is: "Active Directory", State: "missing", Name: "", Suggest: "", Connection: "", Lines: [1] }, { Key: "", Is: "people.csv", State: "given", Name: "", Suggest: "", Connection: "", Lines: [2] }],
  Settings: { 0: { url: "ldaps://dc01.example.org", password: PASSWORD } },
};
const field = (name: string, secret = false) => ({ name, label: name, secret, required: true });
const base: Record<string, unknown> = {
  "GET /api/connectors": [
    { key: "website", name: "Website", category: "website", verified: true, version: "1", capabilities: [], fields: [], actions: [] },
    { key: "ldap", name: "LDAP", category: "directory", verified: true, version: "1", capabilities: [], fields: [field("url"), field("password", true)], actions: [] },
  ],
  "GET /api/integrations": { entries: [] },
  "GET /api/mcp": { tools: [{ id: "editor", name: "An editor", installed: true, can_write: true }] },
  "GET /api/overview": { connections: 1, first_run_closed: true },
  "GET /api/routines/ready": [{ key: "site_down", checks: ["Website down"], name: "Tell me when the website is down", description: "And when it is back", when: "every 5 minutes", available: true, on: false }],
  "GET /api/tasks": [{ id: "task:site:links", title: "Find broken links", systems: ["example.org"], changes: false, report: true, steps: 1 }],
  "POST /api/connections/test": { works: true },
  "POST /api/connections": { name: "example.org" },
  "POST /api/connections/example.org/test": { works: true, counts: [{ label: "Pages", n: 86 }] },
  "POST /api/routines": { id: "site-down", name: "Tell me when the website is down", on: true },
  "POST /api/routines/site-down/run": { id: "r1", state: "nothing", headline: "It answers.", state_words: "Nothing found" },
  "POST /api/tasks/task%3Asite%3Alinks/preview": { id: "p1", summary: "2 links lead nowhere.", changes: 0 },
  "POST /api/scripts/read": view,
};

let sent: { asked: string; body: string }[] = [];
let answers: Record<string, unknown> = {};
let screen: object | undefined;
const page = () => document.body;
const settle = async (ms = 20) => {
  await new Promise((ok) => setTimeout(ok, ms));
  flushSync();
};
const button = (words: string) => [...page().querySelectorAll<HTMLElement>("button")].find((b) => (b.querySelector(".name") || b).textContent?.replace(/\s+/g, " ").trim().startsWith(words))!;
const press = async (words: string) => {
  expect(button(words), words).toBeTruthy();
  button(words).click();
  await settle();
};
const type = (at: string, text: string) => {
  const e = page().querySelector<HTMLInputElement>(at)!;
  e.value = text;
  e.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
};
const start = async () => {
  screen = mount(FirstRun, { target: document.body });
  await settle();
};
const stop = () => {
  if (screen) unmount(screen);
  screen = undefined;
};
const writes = () => sent.filter((x) => !x.asked.startsWith("GET")).map((x) => x.asked);

beforeEach(async () => {
  sent = [];
  answers = { ...base };
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const asked = `${init?.method || "GET"} ${path}`;
    sent.push({ asked, body: String(init?.body || "") });
    const a = answers[asked] ?? [];
    return a instanceof Error ? new Response(JSON.stringify({ error: a.message }), { status: 400 }) : new Response(JSON.stringify(a));
  });
  location.hash = "#start";
  await go();
});
afterEach(() => {
  stop();
  forget();
  app.side = null;
  vi.unstubAllGlobals();
});

test.each(["first start", "Add a system"])("%s offers to retry the marketplace only for a search with no matches", async (place) => {
  const path = "GET /api/integrations";
  const first = place === "first start";
  answers[path] = first ? new Error("offline") : { problem: "offline", entries: [] };
  if (first) await start();
  else {
    answers["GET /api/integrations/updates"] = { offers: [], stays: [], run: { done: [], failed: [], broken: [] } };
    screen = mount(AddSystem, { target: document.body });
    await settle();
  }
  const input = first ? "input[type=text]" : "input[type=search]";
  const message = "The marketplace couldn't be read just now, so only what comes with incentru is listed.";
  expect(page().textContent).not.toContain(message);
  type(input, "website");
  expect(page().textContent).toContain("Any website");
  expect(button("Try again")).toBeFalsy();
  vi.useFakeTimers();
  try {
    type(input, "helpdesk");
    vi.advanceTimersByTime(1000);
    flushSync();
  } finally {
    vi.useRealTimers();
  }
  expect(page().textContent).toContain(message);
  // A second failure leaves the message where it is.
  answers[path] = { problem: "offline", entries: [] };
  await press("Try again");
  expect(page().textContent).toContain(message);
  answers[path] = { entries: [{ key: "helpdesk", name: "Helpdesk Pro", latest: "1" }] };
  await press("Try again");
  expect(page().textContent).toContain("Helpdesk Pro");
  expect(page().textContent).not.toContain(message);
  expect(sent.filter((r) => r.asked === path)).toHaveLength(3);
});

const wordpress = {
  key: "wordpress", name: "WordPress", verified: true, version: "1", capabilities: [], actions: [],
  sign_in: "Sign in with WordPress", sign_in_type: "wordpress", sign_in_fields: ["username", "app_password"],
  sign_in_note: "Approve as an administrator.",
  fields: [field("base_url"), field("username"), field("app_password", true)].map((f) => ({ ...f, type: "string", group: "", placeholder: f.name })),
};

test("a marketplace list kept on this computer still answers a search while the marketplace is out of reach", async () => {
  answers["GET /api/integrations"] = { problem: "offline", serial: 7, cached: true, entries: [] };
  answers["GET /api/integrations/updates"] = { offers: [], stays: [], run: { done: [], failed: [], broken: [] } };
  screen = mount(AddSystem, { target: document.body });
  await settle();
  type("input[type=search]", "helpdesk");
  expect(page().textContent).toContain("No system matches.");
  expect(button("Try again")).toBeFalsy();
});

test.each(["button", "password"])("WordPress has one primary action when adding by %s", async (method) => {
  answers["GET /api/connectors"] = [wordpress];
  answers["POST /api/sign-in/start"] = { ask: true, state: "site", url: "https://example.org" };
  answers["POST /api/sign-in/finish"] = { handle: "approved" };
  vi.stubGlobal("open", () => ({ location: {} }));
  await start();
  type("input[type=text]", "wordpress");
  await press("WordPress");
  const primary = () => [...page().querySelectorAll(".panel button.primary")].map((b) => b.textContent?.trim());
  expect(primary()).toEqual([wordpress.sign_in]);
  expect(page().textContent).toContain(wordpress.sign_in_note);
  type(".panel input[type=text]", "https://example.org");
  if (method === "password") {
    await press("or make the password yourself");
    expect(primary()).toEqual(["Add WordPress"]);
    // The way back to the button leaves nothing typed behind.
    type(".panel input[type=password]", "mistyped");
    await press("or use the sign-in button");
    expect(primary()).toEqual([wordpress.sign_in]);
    await press("or make the password yourself");
    expect((page().querySelector(".panel input[type=password]") as HTMLInputElement).value).toBe("");
    type(".panel input[placeholder=username]", "admin");
    type(".panel input[type=password]", PASSWORD);
    await press("Add WordPress");
  } else {
    vi.useFakeTimers();
    try {
      button(wordpress.sign_in).click();
      await vi.advanceTimersByTimeAsync(2100);
    } finally {
      vi.useRealTimers();
    }
  }
  const saved = sent.find((r) => r.asked === "POST /api/connections");
  expect(JSON.parse(saved!.body)).toMatchObject(method === "password" ? { secrets: { app_password: PASSWORD } } : { sign_in: "approved" });
});

test("editing WordPress keeps the form's sign-in button", async () => {
  screen = mount(SystemForm, { target: document.body, props: { connector: wordpress, mode: "edit" } });
  flushSync();
  expect(button(wordpress.sign_in)).toBeTruthy();
  // The page's own "Save changes" is the primary one.
  expect(page().querySelectorAll("button.primary")).toHaveLength(0);
});

async function addWebsite() {
  await press("a website");
  await press("Any website");
  type("input[type=url]", "example.org");
  await press("Add the website");
}

test("a website, a routine and no AI tool: the app opens with what the first look found, and nothing is changed", async () => {
  await start();
  await addWebsite();
  expect(page().textContent).toContain("example.org is connected.");
  await press("Go on");
  expect(document.activeElement?.textContent).toBe("What should it do first?");
  expect(page().textContent).toContain("Every 5 minutes");
  await press("Tell me when the website is down");

  // A reload comes back to the same question with the same answers.
  stop();
  await start();
  expect(page().querySelector("h1")?.textContent).toBe("What should it do first?");
  await press("Start with this");
  expect((button("Open incentru") as HTMLButtonElement).disabled).toBe(true);
  await press("Not now");
  await press("Open incentru");
  await settle(1000);

  expect(location.hash).toBe("#tasks");
  expect(app.side).toMatchObject({ kind: "routine", id: "site-down", check: { busy: false, says: ["It answers."] } });
  expect(JSON.parse(sent.find((x) => x.asked === "POST /api/routines")!.body)).toEqual({ ready: "site_down", inputs: {}, ask_first: true });
  expect(writes()).toEqual([
    "POST /api/connections/test", "POST /api/connections", "POST /api/connections/example.org/test",
    "PUT /api/first-run", "POST /api/routines", "POST /api/routines/site-down/run",
  ]);
  expect(sessionStorage.getItem("incentru.start")).toBeNull();
});

test("a routine that adding the system turned on is only run", async () => {
  answers["GET /api/routines/ready"] = [{ key: "site_down", checks: ["Website down"], name: "Tell me when the website is down", description: "", when: "", available: true, on: true, id: "site-down" }];
  await start();
  await addWebsite();
  for (const words of ["Go on", "Tell me when the website is down", "Start with this", "Not now", "Open incentru"]) await press(words);
  await settle(1000);
  expect(app.side).toMatchObject({ kind: "routine", id: "site-down", check: { says: ["It answers."] } });
  expect(writes()).not.toContain("POST /api/routines");
});

test("a routine with several quiet checks says what each looked at", async () => {
  const quiet = [1, 2, 3, 4, 5].map((n) => `Check ${n}: nothing found on Example Shop.`);
  answers["POST /api/routines/site-down/run"] = { id: "r1", state: "nothing", headline: "5 checks found nothing that needs you.", state_words: "Nothing found", quiet };
  await start();
  await addWebsite();
  for (const words of ["Go on", "Tell me when the website is down", "Start with this", "Not now", "Open incentru"]) await press(words);
  await settle(1000);
  expect(app.side?.check?.says).toEqual(["5 checks found nothing that needs you.", ...quiet.slice(0, 4), "And 1 more."]);
});

test("a first look that waits for an OK says so", async () => {
  answers["POST /api/routines/site-down/run"] = { id: "r1", state: "waiting", headline: "2 changes wait for your OK.", state_words: "Waits" };
  await start();
  await addWebsite();
  for (const words of ["Go on", "Tell me when the website is down", "Start with this", "Not now", "Open incentru"]) await press(words);
  await settle(1000);
  expect(app.side?.check?.says).toEqual(["2 changes wait for your OK."]);
});

test("a task is only previewed", async () => {
  await start();
  await addWebsite();
  await press("Go on");
  await press("Find broken links");
  await press("Start with this");
  await press("An editor");
  await press("Open incentru");
  await settle(1000);
  expect(app.side).toMatchObject({ kind: "task", id: "task:site:links", check: { says: ["2 links lead nowhere."] } });
  expect(writes()).toContain("POST /api/mcp/setup");
  expect(writes().filter((w) => w.includes("/api/tasks/"))).toEqual(["POST /api/tasks/task%3Asite%3Alinks/preview"]);
});

test("a system that refuses the sign-in stays open with the reason", async () => {
  answers["POST /api/connections/test"] = { works: false, title: "It can't be reached.", hint: "Check the address." };
  await start();
  await addWebsite();
  expect(page().textContent).toContain("It can't be reached.");
  expect(page().textContent).not.toContain("is connected.");
  expect(button("Go on")).toBeUndefined();
  expect(writes()).toEqual(["POST /api/connections/test"]);
});

test("a dropped script brings its systems and sign-in, and its password stays in memory", async () => {
  await start();
  const drop = new Event("drop", { bubbles: true, cancelable: true });
  Object.assign(drop, { dataTransfer: { files: [new File([script], "nightly.ps1")] } });
  window.dispatchEvent(drop);
  await settle(60);
  expect(drop.defaultPrevented).toBe(true);
  expect(page().textContent).toContain("nightly.ps1 works with");
  expect(page().textContent).toContain("You supply this file.");
  await press("Active Directory");
  expect([...page().querySelectorAll("input")].map((i) => i.value)).toContain(PASSWORD);
  expect(page().textContent).toContain("From line 3 of your script");
  const kept = () => JSON.stringify([{ ...sessionStorage }, { ...localStorage }, location.href]);
  expect(kept()).not.toContain(PASSWORD);
  await press("Go on");
  expect(page().textContent).toContain("What nightly.ps1 does");
  expect(page().textContent).not.toContain("These fit what you connected.");
  await press("Start with this");
  expect(page().textContent).toContain("passwords taken out");
  expect(kept()).not.toContain(PASSWORD);
  expect(kept()).not.toContain(btoa(script));

  // The script is gone after a reload in the browser, so the question about the task comes again.
  const saved = sessionStorage.getItem("incentru.start")!;
  stop();
  forget();
  sessionStorage.setItem("incentru.start", saved);
  await start();
  expect(page().querySelector("h1")?.textContent).toBe("What should it do first?");
  expect(page().textContent).not.toContain("nightly.ps1");
});

test("a script that is chosen last opens with its text", async () => {
  await start();
  const drop = new Event("drop", { cancelable: true });
  Object.assign(drop, { dataTransfer: { files: [new File([script], "nightly.ps1")] } });
  window.dispatchEvent(drop);
  await settle(60);
  for (const words of ["Go on", "Start with this", "Not now", "Open incentru"]) await press(words);
  await settle(1000);
  expect(location.hash).toBe("#script");
});

test("Skip closes the first start and opens Tasks", async () => {
  await start();
  await press("Skip");
  expect(writes()).toEqual(["PUT /api/first-run"]);
  expect(location.hash).toBe("#tasks");
});

test("looking around opens the invented company", async () => {
  await start();
  expect(page().querySelector('a[href="#data/import"]')).toBeTruthy();
  await press("Open it");
  expect(writes()).toEqual(["POST /api/demo/start", "PUT /api/first-run"]);
  expect(location.hash).toBe("#tasks");
});

test("a fresh window resumes with real systems and Back keeps their names", async () => {
  answers["GET /api/connections"] = [{ name: "Example Helpdesk", demo: true }, { name: "example.org" }];
  answers["GET /api/mcp"] = { tools: [] };
  await start();
  expect(page().querySelector("h1")?.textContent).toBe("What should it do first?");
  expect(page().textContent).toContain("Website down");
  await press("Back");
  expect(page().textContent).toContain("example.org is connected.");
  expect(page().textContent).not.toContain("Example Helpdesk");
  await press("Go on");
  await press("Nothing yet");
  await press("Go on");
  expect(button("An AI tool")).toBeTruthy();
  expect(button("Another one")).toBeUndefined();
});

test("only Example Org leaves the first question open", async () => {
  answers["GET /api/connections"] = [{ name: "Example Directory", demo: true }];
  await start();
  expect(button("Go on")).toBeUndefined();
  expect(button("a website")).toBeTruthy();
});

test("a system found at an address has one confirmation inside the column", async () => {
  answers["POST /api/recognise"] = { address: "https://example.org", says: "A website", systems: [
    { key: "website", name: "Website", here: true, set: { addresses: "https://example.org" } },
  ] };
  await start();
  type("input[type=text]", "example.org");
  await press("See what is there");
  expect(page().querySelector(".found .lines.inline")).toBeTruthy();
  await press("Add it");
  expect(page().textContent).toContain("example.org is connected.");
  expect(page().textContent).not.toContain("Added as");
});

test("unmatched addresses get a hint only after a second of quiet", async () => {
  await start();
  vi.useFakeTimers();
  try {
    const hint = "Type the whole address, such as example.org";
    for (const word of ["help", "example", "example."]) {
      type("input[type=text]", word);
      vi.advanceTimersByTime(999);
      flushSync();
      expect(page().textContent).not.toContain(hint);
      expect(page().textContent).not.toContain("Nothing goes by");
      vi.advanceTimersByTime(1);
      flushSync();
      expect(page().textContent).toContain(hint);
    }
    type("input[type=text]", "example.org");
    vi.advanceTimersByTime(1000);
    flushSync();
    expect(page().textContent).not.toContain(hint);
    expect(button("See what is there")).toBeTruthy();
    expect(writes()).toEqual([]);
  } finally {
    vi.useRealTimers();
  }
});

test.each([1, 8])("the pane shows a report with %i rows", async (n) => {
  answers["GET /api/connections"] = [{ name: "example.org" }];
  answers["POST /api/tasks/task%3Asite%3Alinks/preview"] = {
    report: true, summary: "Nothing will change.", results: [
      { label: "Answer", says: n === 1 ? ["Pagina răspunde."] : undefined, columns: ["Address", "Code"], rows: Array.from({ length: n }, (_, i) => ["example.org/" + i, "200"]), more: n > 1 ? 2 : 0 },
    ],
  };
  await start();
  for (const words of ["Find broken links", "Start with this", "Not now", "Open incentru"]) await press(words);
  await settle(1000);
  stop();
  screen = mount(Brief, { target: document.body, props: { side: app.side! } });
  flushSync();
  expect(page().textContent).not.toContain("Nothing will change.");
  expect(page().textContent).toContain("Open the task");
  if (n === 1) {
    expect(page().textContent).toContain("Pagina răspunde.");
    expect(page().querySelector("dt")?.textContent).toBe("Address");
    expect(page().querySelector("dd")?.textContent).toBe("example.org/0");
  } else {
    expect(page().querySelectorAll("tbody tr")).toHaveLength(5);
    expect(page().textContent).toContain("And 5 more.");
  }
});

test("the used link message formats the command and keeps the rest as text", () => {
  app.gateError = "Linkul a expirat. Rulează `incentru` pentru unul nou.";
  try {
    screen = mount(Gate, { target: document.body });
    flushSync();
    const alert = page().querySelector('[role="alert"]');
    expect(alert?.querySelector(".mono")?.textContent).toBe("incentru");
    expect(alert?.textContent).toBe("Linkul a expirat. Rulează incentru pentru unul nou.");
  } finally {
    app.gateError = "";
  }
});
