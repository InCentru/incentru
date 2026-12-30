// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test } from "vitest";
import { saw } from "../src/lib/saw.svelte";
import { clock, Values, type Call } from "../src/lib/sessions";
import CallLine from "../src/parts/CallLine.svelte";

const read: Call = {
  n: 1, time: "2026-03-10T09:58:00Z", kind: "call", tool: "search", connection: "staff-directory",
  change: false, dry_run: false, ok: true,
  values: { "[person 1]": "uid=priya,dc=example", "[name 1]": "Priya Nair" },
  output_ai: JSON.stringify({ rows: [{ dn: "[person 1]", cn: "[name 1]" }] }),
};
const unlock: Call = {
  ...read, n: 2, tool: "invoke", action: "unlock", change: true, approval: "requested",
  input_ai: JSON.stringify({ dn: "[person 1]" }), output_ai: undefined, values: undefined,
};

let mounted: object;
function show(line: Call, prior = read) {
  mounted = mount(CallLine, { target: document.body, props: { line, s: new Values([prior, line]) } });
  flushSync();
  return document.querySelector("summary")!;
}

afterEach(async () => {
  await unmount(mounted);
  saw.ai = false;
});

function heading(summary: Element, ai: boolean) {
  flushSync(() => (saw.ai = ai));
  const head = summary.querySelector(".head")!.cloneNode(true) as Element;
  head.querySelectorAll("[aria-hidden]").forEach((el) => el.remove());
  return head.textContent;
}

test("a directory change switches between the name and its stand-in from the search", () => {
  const summary = show(unlock);
  expect(heading(summary, false)).toBe("Asked to do unlock for Priya Nair");
  expect(heading(summary, true)).toBe("Asked to do unlock for [name 1]");
});

test("a name written directly in the request stays literal even if it matches a masked value", () => {
  const dn = "cn=Priya Nair,dc=example";
  const summary = show({ ...unlock, input_ai: JSON.stringify({ dn }) }, { ...read, values: { ...read.values, "[person 1]": dn } });
  expect(heading(summary, true)).toBe("Asked to do unlock for Priya Nair");
});

test("a name written with an escaped comma is shown whole", () => {
  const summary = show({ ...unlock, input_ai: JSON.stringify({ dn: "cn=Nair\\, Priya,dc=example" }) });
  expect(heading(summary, true)).toBe("Asked to do unlock for Nair, Priya");
});

test("what a search looked for keeps the stand-in the AI tool wrote", () => {
  show({ ...read, input_ai: JSON.stringify({ filter: "(&(objectClass=person)(cn=[name 1]))" }) });
  const looked = () => [...document.querySelectorAll(".body p")].find((p) => p.textContent!.startsWith("Looked for"))!;
  flushSync(() => (saw.ai = true));
  expect(looked().querySelector(".h:not([aria-hidden])")!.textContent).toBe("[name 1]");
  flushSync(() => (saw.ai = false));
  expect(looked().querySelector(".r:not([aria-hidden])")!.textContent).toBe("Priya Nair");
});

test("a name shared in full stays visible when the directory identifier is masked", () => {
  const summary = show(unlock, { ...read, output_ai: JSON.stringify({ rows: [{ dn: "[person 1]", cn: "Priya Nair" }] }) });
  expect(heading(summary, true)).toBe("Asked to do unlock for Priya Nair");
});

test.each([[read, "Read"], [unlock, "Change"], [{ ...read, connection: undefined }, "Read"]] as const)(
  "call details have spaced dots (case %#)",
  (line, kind) => {
    const meta = show(line).querySelector(".meta")!;
    expect(meta.textContent).toBe(kind + (line.connection ? " · staff-directory" : "") + " · " + clock(line.time));
  },
);

test("a failed read keeps the stand-in for the record identifier", () => {
  const summary = show({ ...read, ok: false, input_ai: JSON.stringify({ path: "/people/[name 1]" }), output_ai: undefined });
  expect(heading(summary, false)).toBe("Could not read person Priya Nair");
  expect(heading(summary, true)).toBe("Could not read person [name 1]");
});

test("a list heading keeps stand-ins in query conditions", () => {
  const summary = show({
    ...read, input_ai: JSON.stringify({ path: "/people", query: { name: "[name 1]" } }),
    output_ai: JSON.stringify({ status: 200, json: [] }),
  });
  expect(heading(summary, false)).toContain("name is Priya Nair");
  expect(heading(summary, true)).toContain("name is [name 1]");
});
