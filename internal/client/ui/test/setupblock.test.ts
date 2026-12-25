// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import { readBlock } from "../src/lib/setupblock";
import { parts } from "../src/lib/setupstep";
import type { ConnectionDetail, ConnectorInfo } from "../src/lib/systemtypes";
import SetupSteps from "../src/parts/SetupSteps.svelte";
import SystemForm from "../src/parts/SystemForm.svelte";

const KEY = JSON.stringify({ type: "service_account", private_key: "-----BEGIN PRIVATE KEY-----\n" + "aB3/".repeat(60) + "\n-----END PRIVATE KEY-----\n", token_uri: "https://example.org/token" }).replaceAll(" ", "\\u0020");
const FIELDS = ["tenant_id", "client_id", "service_key", "scopes"];
const block = (...lines: string[]) => ["----- incentru: example_desk, example_chat -----", ...lines, "----- end -----"].join("\n");
const broken = (s: string, at: number) => s.match(new RegExp(`.{1,${at}}`, "g"))!.join("\n");

let mounted: ReturnType<typeof mount>[] = [];
afterEach(async () => {
  for (const m of mounted) await unmount(m);
  mounted = [];
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

test("a long line broken in several places is one value again, wherever it broke", () => {
  for (let at = 20; at < 130; at++) {
    const got = readBlock(block("tenant_id: 1234", broken("service_key: " + KEY, at), "scopes: a,b"), FIELDS)!;
    expect(got.values.get("service_key")).toBe(KEY);
    expect(got.values.get("tenant_id")).toBe("1234");
    expect(got.values.get("scopes")).toBe("a,b");
    expect(got.unknown).toEqual([]);
  }
  expect(JSON.parse(readBlock(block("service_key:", KEY), FIELDS)!.values.get("service_key")!).type).toBe("service_account");
});

test("a block is read with Windows line ends, spaces at the ends and other text around it", () => {
  const got = readBlock("$ bash setup.sh\n" + block("tenant_id: 12  ", "34", "client_id:").replaceAll("\n", "  \r\n") + "\n$ ", FIELDS)!;
  expect(got.systems).toEqual(["example_desk", "example_chat"]);
  expect(got.cut).toBe(false);
  expect([...got.values]).toEqual([["tenant_id", "1234"]]);
});

test("a field the form does not have is named and never joins the value before it", () => {
  const got = readBlock(block("service_key: s3cret", "mail_from: ada@", "example.org", "client_id: 5"), FIELDS)!;
  expect(got.unknown).toEqual(["mail_from"]);
  expect([...got.values]).toEqual([["service_key", "s3cret"], ["client_id", "5"]]);
});

test("other text is no block, and one without its end is cut", () => {
  expect(readBlock("tenant_id: 1234", FIELDS)).toBeNull();
  expect(readBlock(block("tenant_id: 1234").replace("----- end -----", ""), FIELDS)!.cut).toBe(true);
});

const connector = {
  key: "example_desk", name: "Example Desk", version: "1", verified: true, capabilities: [], actions: [],
  fields: [
    { name: "tenant_id", label: "Directory", type: "string", required: true, group: "simple", secret: false },
    { name: "client_id", label: "Application", type: "string", required: true, group: "simple", secret: false },
    { name: "client_secret", label: "Client secret", type: "string", required: true, group: "simple", secret: true },
    { name: "timeout_s", label: "Timeout", type: "integer", required: false, group: "advanced", secret: false },
  ],
} as unknown as ConnectorInfo;

function open(props: Record<string, unknown> = {}) {
  const form = mount(SystemForm, { target: document.body, props: { connector, mode: "new", ...props } as never });
  mounted.push(form);
  flushSync();
  return form;
}

/** paste pastes a text into an input as a browser does, and says whether the form took it. */
async function paste(input: Element, text: string): Promise<boolean> {
  const e = new Event("paste", { bubbles: true, cancelable: true });
  Object.assign(e, { clipboardData: { getData: () => text } });
  input.dispatchEvent(e);
  await vi.waitFor(() => flushSync());
  await new Promise((r) => setTimeout(r));
  flushSync();
  return e.defaultPrevented;
}
const inputs = () => [...document.querySelectorAll("input")];
const note = () => document.querySelector(".field [role=status]")?.textContent ?? "";

test("a block pasted into any field fills in all it names and shows no secret", async () => {
  const text = block("tenant_id: 11", "client_id: 22", "client_secret: s3c", "ret", "timeout_s: 9", "mail_from: ada@example.org");
  for (let i = 0; i < 4; i++) {
    const form = open();
    expect(await paste(inputs()[i]!, text)).toBe(true);
    expect(form.draft()).toEqual({ set: { tenant_id: "11", client_id: "22", timeout_s: 9 }, secrets: { client_secret: "s3cret" }, unset: [] });
    expect(note()).toContain("Directory, Application, Client secret, and Timeout");
    expect(note()).toContain("mail_from");
    expect(document.body.textContent).not.toContain("s3c");
    await unmount(mounted.pop()!);
  }
});

test("editing takes the block too, and replaces the secret kept", async () => {
  const detail = { name: "desk", config: { tenant_id: "1", client_id: "22" }, fields: [{ name: "client_secret", set: true }] } as unknown as ConnectionDetail;
  const form = open({ mode: "edit", detail });
  expect(document.querySelector("input[type=password]")).toBeNull();
  await paste(inputs()[0]!, block("tenant_id: 11", "client_id: 22", "client_secret: new"));
  expect(form.draft()).toEqual({ set: { tenant_id: "11" }, secrets: { client_secret: "new" }, unset: [] });
  expect(document.querySelector<HTMLInputElement>("input[type=password]")!.value).toBe("new");
});

test("a block for another system, or one cut off, fills in nothing", async () => {
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify([{ key: "example_chat", name: "Example Chat" }]), { headers: { "Content-Type": "application/json" } }));
  const form = open();
  const other = block("tenant_id: 11", "client_secret: s3cret").replace("example_desk, example_chat", "example_chat, other_one");
  expect(await paste(inputs()[1]!, other)).toBe(true);
  await vi.waitFor(() => { flushSync(); expect(note()).toContain("Example Chat and Other one"); });
  expect(await paste(inputs()[1]!, block("tenant_id: 11").replace("----- end -----", ""))).toBe(true);
  expect(note()).toContain("missing");
  expect(form.dirty()).toBe(false);
});

test("any other text is pasted as usual", async () => {
  open();
  expect(await paste(inputs()[0]!, "tenant_id: 11")).toBe(false);
  expect(note()).toBe("");
});

test("a block with sign-in details takes the place of the sign-in button", async () => {
  const form = open({ connector: { ...connector, sign_in: "Sign in", sign_in_type: "oauth2", sign_in_anywhere: true, sign_in_fields: ["client_secret"] } });
  expect(document.querySelector("input[type=password]")).toBeNull();
  await paste(inputs()[0]!, block("client_secret: s3cret"));
  expect(document.querySelector<HTMLInputElement>("input[type=password]")!.value).toBe("s3cret");
  expect(form.draft().secrets).toEqual({ client_secret: "s3cret" });
});

test("a step shows its addresses as links and its command to copy", () => {
  const command = "curl -fsSL https://example.org/setup.sh -o setup.sh && bash setup.sh";
  expect(parts("Open https://shell.example.org, choose Bash and paste this line: " + command)).toEqual([
    { k: "text", text: "Open " },
    { k: "link", text: "https://shell.example.org" },
    { k: "text", text: ", choose Bash and paste this line:" },
    { k: "copy", text: command },
  ]);
  expect(parts("More: https://example.org/a#b.")).toEqual([
    { k: "text", text: "More: " },
    { k: "link", text: "https://example.org/a#b" },
    { k: "text", text: "." },
  ]);
  expect(parts("The scopes: https://example.org/a,https://example.org/b").at(-1)).toEqual({ k: "copy", text: "https://example.org/a,https://example.org/b" });
  for (const plain of ["The address must start with https://.", "Pick a role: read-only -- or more, as you like.", "Add http://localhost:7437/signed-in and click Add."]) {
    expect(parts(plain)).toEqual([{ k: "text", text: plain }]);
  }
});

test("the copy button copies the command alone", async () => {
  const writeText = vi.fn(async () => {});
  vi.stubGlobal("navigator", { clipboard: { writeText }, language: "en" });
  mounted.push(mount(SetupSteps, { target: document.body, props: { connector: { ...connector, setup: ["Open https://example.org and run: tool --all"] } } }));
  flushSync();
  const a = document.querySelector("a")!;
  expect([a.href, a.target, a.rel]).toEqual(["https://example.org/", "_blank", "noopener noreferrer"]);
  document.querySelector("button")!.click();
  await vi.waitFor(() => { flushSync(); expect(document.querySelector("button")!.textContent).toBe("Copied"); });
  expect(writeText).toHaveBeenCalledWith("tool --all");
});
