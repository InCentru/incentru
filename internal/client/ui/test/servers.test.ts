// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { apiText, get, post } from "../src/lib/api";
import { codeComplete, formatCode, readPairLink } from "../src/lib/pairing";
import OnServer from "../src/places/OnServer.svelte";
import { setScope } from "../src/lib/session";
import { app, go, listed } from "../src/lib/store.svelte";
import { approvalsOnly, choose, onServer, routed, viewing } from "../src/lib/target.svelte";

const asked: string[] = [];

beforeEach(() => {
  setScope("");
  choose(null);
  asked.length = 0;
  vi.stubGlobal("fetch", async (url: string) => {
    asked.push(url);
    return new Response("{}", { status: 200, headers: { "Content-Type": "application/json" } });
  });
});
afterEach(() => vi.unstubAllGlobals());

test("with a server chosen, requests go to it", async () => {
  choose({ id: "srv1", name: "Office server" });
  await get("/api/overview");
  await post("/api/routines", {});
  await apiText("/api/connections/Staff/export");
  expect(asked).toEqual([
    "/api/servers/srv1/api/overview",
    "/api/servers/srv1/api/routines",
    "/api/servers/srv1/api/connections/Staff/export",
  ]);
});

test("requests about this app stay on this computer", async () => {
  choose({ id: "srv1", name: "Office server" });
  for (const path of ["/api/servers", "/api/servers/pair", "/api/servers/srv1", "/api/me", "/api/session", "/api/link", "/api/settings/language"]) {
    await get(path);
  }
  expect(asked).toEqual(["/api/servers", "/api/servers/pair", "/api/servers/srv1", "/api/me", "/api/session", "/api/link", "/api/settings/language"]);
  expect(routed("/api/mcp")).toBe("/api/servers/srv1/api/mcp");
  expect(routed("/fonts/x.woff2")).toBe("/fonts/x.woff2");
});

test("with no server chosen, or on a phone, nothing changes", async () => {
  await get("/api/overview");
  choose({ id: "srv1", name: "Office server" });
  setScope("approvals");
  expect(onServer()).toBe(false);
  await get("/api/approvals");
  expect(asked).toEqual(["/api/overview", "/api/approvals"]);
});

test("the choice outlives a reload of the window", () => {
  choose({ id: "srv1", name: "Office server" });
  expect(JSON.parse(sessionStorage.getItem("incentru.server") || "null")).toEqual({ id: "srv1", name: "Office server" });
  choose(null);
  expect(sessionStorage.getItem("incentru.server")).toBeNull();
});

test("a server no longer paired is left for this computer", () => {
  location.hash = "#systems";
  choose({ id: "srv1", name: "Office server" });
  const server = { id: "srv2", name: "Lab", address: "10.0.0.2:7438", fingerprint: "ABCD", paired: "", reachable: true };
  listed([server]);
  expect(viewing.server).toBeNull();
  expect(location.hash).toBe("#tasks");
  choose({ id: "srv2", name: "Old name" });
  listed([server]);
  expect(viewing.server).toEqual({ id: "srv2", name: "Lab" });
});

test("a pairing code is written in groups of four as it is typed", () => {
  expect(formatCode("7kq2")).toBe("7KQ2");
  expect(formatCode("7kq2m")).toBe("7KQ2-M");
  expect(formatCode("7kq2 m4xd-9prt3hwn")).toBe("7KQ2-M4XD-9PRT-3HWN");
  expect(formatCode("7KQ2-M4XD-9PRT-3HWN-EXTRA")).toBe("7KQ2-M4XD-9PRT-3HWN");
  expect(formatCode("")).toBe("");
  expect(codeComplete("7kq2m4xd9prt3hwn")).toBe(true);
  expect(codeComplete("7KQ2-M4XD-9PRT")).toBe(false);
});

test("a pasted pairing link fills the address, code and key", () => {
  expect(readPairLink("incentru://pair?address=192.168.0.101%3A7438&code=7KQ2M4XD9PRT3HWN&key=ABCD+EFGH")).toEqual({
    address: "192.168.0.101:7438", code: "7KQ2-M4XD-9PRT-3HWN", key: "ABCD EFGH",
  });
  expect(readPairLink("  incentru://pair?code=7kq2&address=office.example.org  ")).toEqual({
    address: "office.example.org", code: "7KQ2", key: "",
  });
  expect(readPairLink("192.168.0.101")).toBeNull();
  expect(readPairLink("incentru://pair?code=7KQ2")).toBeNull();
  expect(readPairLink("https://example.org/pair?address=x")).toBeNull();
});

test("a server that lets this app only approve shows only the approvals", () => {
  location.hash = "#systems";
  const server = { id: "srv1", name: "Office server", address: "10.0.0.1:7438", fingerprint: "ABCD", paired: "", reachable: true };
  choose(server);
  listed([server]);
  expect(approvalsOnly()).toBe(false);
  listed([{ ...server, rights: "approve" }]);
  expect(approvalsOnly()).toBe(true);
  expect(viewing.server?.rights).toBe("approve");
  expect(location.hash).toBe("#approvals");
  choose(null);
  expect(approvalsOnly()).toBe(false);
});

const OFFICE = { id: "abcdefgh234567ab", name: "Office server", address: "10.0.0.1:7438", fingerprint: "ABCD", paired: "", reachable: true };
const LAB = { ...OFFICE, id: "ab234567abcdefgh", name: "Lab" };

/** follow opens an address as a link does, with these servers paired, and returns what it shows. */
async function follow(hash: string, servers: object[]): Promise<string> {
  viewing.servers = [];
  vi.stubGlobal("fetch", async () => new Response(JSON.stringify({ servers })));
  history.replaceState(null, "", hash);
  await go();
  const page = app.route.name === "on" ? mount(OnServer, { target: document.body }) : null;
  await new Promise((ok) => setTimeout(ok, 20));
  flushSync();
  const text = document.body.textContent || "";
  if (page) unmount(page);
  return text;
}

test("a link to a change on a paired server shows that server and the change", async () => {
  const length = history.length;
  await follow(`#on/${OFFICE.id}/approvals/k3m9p2xq`, [LAB, OFFICE]);
  expect(viewing.server?.name).toBe("Office server");
  expect(app.route).toMatchObject({ name: "approvals", arg: "k3m9p2xq" });
  expect(location.hash).toBe("#approvals/k3m9p2xq");
  // Back goes to what was shown before, not to the link again.
  expect(history.length).toBe(length);
  expect(app.from).toBe("");
});

test("a link to a server that isn't paired says so and leaves what is shown", async () => {
  choose(LAB);
  const text = await follow(`#on/${OFFICE.id}/approvals/k3m9p2xq`, [LAB]);
  expect(text).toContain("This link is for a server your app isn't paired with");
  expect(viewing.server?.id).toBe(LAB.id);
  expect(location.hash).toBe(`#on/${OFFICE.id}/approvals/k3m9p2xq`);
});

test("a link still says so when the server shown was unpaired meanwhile", async () => {
  choose(LAB);
  const text = await follow(`#on/${OFFICE.id}/approvals/k3m9p2xq`, []);
  expect(text).toContain("This link is for a server your app isn't paired with");
  expect(viewing.server).toBeNull();
});

test("a link leads from a server that only allows approvals to another one", async () => {
  choose({ ...LAB, rights: "approve" });
  await follow(`#on/${OFFICE.id}/sessions/abcd2345/1`, [{ ...LAB, rights: "approve" }, OFFICE]);
  expect(viewing.server?.id).toBe(OFFICE.id);
  expect(location.hash).toBe("#sessions/abcd2345/1");
});

test("a link to this computer leaves the server shown", async () => {
  choose(LAB);
  await follow("#on/here/approvals/k3m9p2xq", [LAB]);
  expect(viewing.server).toBeNull();
  expect(location.hash).toBe("#approvals/k3m9p2xq");
});

test("a phone follows no link to a server", async () => {
  setScope("approvals");
  await follow(`#on/${OFFICE.id}/approvals/k3m9p2xq`, [OFFICE]);
  expect(location.hash).toBe("#approvals");
});
