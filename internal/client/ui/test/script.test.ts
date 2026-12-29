// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import Script from "../src/places/Script.svelte";
import { app } from "../src/lib/store.svelte";
import { correct, scriptLines, source, type ScriptView } from "../src/lib/script";
import { holdScript, takeScript, takeSettings, setSettings } from "../src/lib/draft";

test("the source reaches only the local reader and corrections apply by value", () => {
  const raw = new Uint8Array([255, 254, 97, 0]);
  const start = source("script.ps1", raw);
  expect(atob(start.Raw)).toBe("\xff\xfea\0");
  const shown = correct(start, "server");
  const hidden = correct(shown, "server", "file");
  expect(start.Show).toEqual([]);
  expect(hidden.Show).toEqual([]);
  expect(hidden.Hide).toEqual({ server: "file" });
  expect(correct(hidden, "server").Hide).toEqual({});
});

test("only the chosen form gets settings and the open script comes back once", () => {
  const s = source("script", new Uint8Array([97]));
  holdScript(s, "directory");
  setSettings("directory", { pass: "demo" }, true, { pass: 2 });
  expect(takeSettings("other").set).toEqual({});
  expect(takeSettings("directory").set).toEqual({});
  expect(takeScript()).toEqual(s);
  expect(takeScript()).toBeUndefined();
});

test.each([10, 900])("lines keep their numbers and only recognised tokens are marked (%i)", (n) => {
  const lines = scriptLines({
    Text: Array(n).fill("a [mail 1] [file 2]").join("\n"),
    Marks: [{ Token: "[mail 1]" }], Off: [2],
  } as ScriptView);
  expect(lines).toHaveLength(n);
  expect(lines[1].off).toBe(true);
  expect(lines[0].parts.filter((p) => p.mark).map((p) => p.text)).toEqual(["[mail 1]"]);
});

test("the script page copies only the reviewed request and keeps the address free of text", async () => {
  const calls: string[] = [];
  const copy = vi.fn(async (_text: string) => {});
  vi.stubGlobal("navigator", { clipboard: { writeText: copy } });
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    calls.push(path);
    const input = JSON.parse(String(init.body));
    const Text = "password='[password 1]'";
    if (path === "/api/scripts/read") return Response.json({
      Text, ID: "", Language: "Python", Name: "script", Systems: [], Off: [],
      Marks: [{ Kind: "password", Token: "[password 1]", Lines: [1], Value: "original", SignIn: true, Sure: true }],
    });
    expect(input.Reviewed).toBe(Text);
    expect(input.KeepOriginal).toBe(false);
    return Response.json({ ID: "opaque", Request: Text });
  });
  app.route = { name: "script", arg: null, hash: "#script" };
  const page = mount(Script, { target: document.body });
  try {
    flushSync();
    const paste = document.querySelector("textarea")!;
    paste.value = "password='original'";
    paste.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    const button = (label: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === label);
    button("Check the copy")!.click();
    await vi.waitFor(() => expect(button("Hand it to your AI")).toBeTruthy());
    expect(copy).not.toHaveBeenCalled();
    button("Hand it to your AI")!.click();
    await vi.waitFor(() => expect(location.hash).toBe("#script/opaque"));
    expect(calls).toEqual(["/api/scripts/read", "/api/scripts"]);
    expect(copy).toHaveBeenCalledWith("password='[password 1]'");
  } finally {
    await unmount(page);
    vi.unstubAllGlobals();
    location.hash = "";
  }
});
