// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, expect, test, vi } from "vitest";
import EmailSetup from "../src/parts/EmailSetup.svelte";
import { asksPassword, edit, looksLikeEmail, type EmailFound } from "../src/places/email";

const send = { host: "smtp.example.net", port: 465, security: "tls", user: "ada@example.org" };
const read = { host: "imap.example.net", port: 993, security: "tls", user: "ada@example.org" };
const found: EmailFound = { address: "ada@example.org", way: "password", provider: "example.net", send, read };

test("an email address is told from other words", () => {
  for (const s of ["ada@example.org", " ada.b+c@mail.example.org ", "ada@bücher.example"]) expect(looksLikeEmail(s), s).toBe(true);
  for (const s of ["", "ada", "example.org", "ada@localhost", "Ada <ada@example.org>", "a@b@example.org"]) expect(looksLikeEmail(s), s).toBe(false);
});

test("only what is not there yet is set up", () => {
  expect(edit(found, "p", false, true)).toEqual({ address: "ada@example.org", password: "p", send, read: null, tell: true });
  expect(edit(found, "p", true, false)).toMatchObject({ send, read, tell: false });
  expect(edit({ ...found, have: "email" }, "p", false, true)).toMatchObject({ send: null, read, tell: false });
  expect(asksPassword({ ...found, have: "email", have_read: "mailbox" })).toBe(false);
  expect(asksPassword({ ...found, way: "none", send: undefined, read: undefined })).toBe(false);
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

const settle = async () => {
  await new Promise((r) => setTimeout(r));
  flushSync();
};
const button = (words: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.includes(words));

test("a server elsewhere is confirmed before the password, and a refusal says what to do", async () => {
  const asked: { url: string; body: Record<string, unknown> }[] = [];
  const answers: unknown[] = [{ ...found, elsewhere: true }, { problem: { title: "It did not accept this password.", fix: "Check it." } }, { send: "email", sent_to: "ada@example.org", told: true }];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    if (!url.includes("/api/email/")) return new Response("{}");
    asked.push({ url, body: JSON.parse(String(init.body)) });
    return new Response(JSON.stringify(answers.shift()));
  });
  const ondone = vi.fn();
  const c = mount(EmailSetup, { target: document.body, props: { given: "ada@example.org", ondone } });
  flushSync();
  await settle();
  expect(document.querySelector("input[type=password]")).toBeNull();
  expect(document.body.textContent).toContain("smtp.example.net, imap.example.net");
  button("Yes")!.click();
  flushSync();
  const secret = document.querySelector<HTMLInputElement>("input[type=password]")!;
  secret.value = "p";
  secret.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
  button("Set up email")!.click();
  await settle();
  expect(document.body.textContent).toContain("It did not accept this password. Check it.");
  expect(ondone).not.toHaveBeenCalled();
  button("Set up email")!.click();
  await settle();
  expect(document.body.textContent).toContain("A test email is on its way to ada@example.org");
  expect(ondone).toHaveBeenCalledOnce();
  expect(asked.map((a) => a.url)).toEqual(["/api/email/find", "/api/email/add", "/api/email/add"]);
  expect(asked[2].body).toMatchObject({ password: "p", read: null, tell: true });
  void unmount(c);
});
