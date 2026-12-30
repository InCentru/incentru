// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, expect, test, vi } from "vitest";

const reload = vi.fn();

let up = true;

/** start gives a window of its own, in which the part of Settings can't be loaded, or can. */
async function start(missing: boolean) {
  vi.resetModules();
  if (missing) vi.doMock("../src/pages/Settings.svelte", () => { throw new Error("404"); });
  else vi.doMock("../src/pages/Settings.svelte", () => ({ default: () => {} }));
  const [store, parts, picked, opening, svelte] = await Promise.all([
    import("../src/lib/store.svelte"), import("../src/lib/parts.svelte"), import("../src/lib/picked"), import("../src/parts/Opening.svelte"), import("svelte")]);
  return { store, parts, picked, opening: opening.default, svelte };
}
beforeEach(() => {
  up = true;
  reload.mockClear();
  sessionStorage.clear();
  window.scrollTo = () => {};
  vi.stubGlobal("fetch", async () => {
    if (!up) throw new TypeError("Failed to fetch");
    return new Response("{}");
  });
  const page = window.location;
  vi.stubGlobal("location", new Proxy({}, {
    get: (_, key) => (key === "reload" ? reload : Reflect.get(page, key, page)),
    set: (_, key, v) => Reflect.set(page, key, v, page),
  }));
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.doUnmock("../src/pages/Settings.svelte");
  vi.unstubAllGlobals();
});

test("a part that is gone loads the window again once, then the page says so", async () => {
  let w = await start(true);
  history.replaceState(null, "", "#safety");
  await w.store.go();
  expect(reload).toHaveBeenCalledTimes(1);
  expect(window.location.hash).toBe("#safety");
  w = await start(true);
  await w.store.go();
  expect(reload).toHaveBeenCalledTimes(1);
  expect(w.parts.parts.trouble.settings).toBe("broken");
});

test("a part that loads after the window did so again may do it another time", async () => {
  await (await start(true)).store.go();
  const w = await start(false);
  await w.store.go();
  expect(w.parts.pageOf("settings")).toBeTruthy();
  expect(sessionStorage.getItem("incentru.again")).toBe("");
});

test("while incentru does not answer, the window stays", async () => {
  up = false;
  const w = await start(true);
  await w.store.go();
  expect(w.parts.parts.trouble.settings).toBe("away");
  await w.parts.loadAgain("settings");
  expect(reload).not.toHaveBeenCalled();
});

test("work that is not saved is not dropped before the person says so", async () => {
  const w = await start(true);
  w.picked.setFilled("recipe:x", { text: "Hello" });
  await w.store.go();
  expect(reload).not.toHaveBeenCalled();
  expect(w.parts.parts.trouble.settings).toBe("unsaved");
  const page = w.svelte.mount(w.opening, { target: document.body, props: { part: "settings", title: "Safety" } });
  w.svelte.flushSync();
  expect(document.querySelector("h1")?.textContent).toBe("Safety");
  expect(document.querySelector("[role=alert]")?.textContent).toContain("did not save");
  document.querySelector<HTMLButtonElement>("[role=alert] button")!.click();
  await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
  w.svelte.unmount(page);
});

test("a page that opens once the person may see it is loaded then", async () => {
  const w = await start(false);
  const { rights } = await import("../src/lib/target.svelte");
  rights.now = { rules: true, named: true };
  history.replaceState(null, "", "#safety");
  await w.store.go();
  expect(w.parts.pageOf("settings")).toBeUndefined();
  rights.now = {};
  await w.store.loadPage();
  expect(w.parts.pageOf("settings")).toBeTruthy();
});

test("a page left before the answer came does not load the window again", async () => {
  const w = await start(true);
  const going = w.store.go();
  history.replaceState(null, "", "#tasks");
  await w.store.go();
  await going;
  expect(reload).not.toHaveBeenCalled();
  expect(w.store.app.route.name).toBe("tasks");
});

test("a page that comes late takes the focus only from someone who did not move on", async () => {
  for (const movedOn of [false, true]) {
    const w = await start(false);
    let come = () => {};
    const slow = new Promise<void>((done) => (come = done));
    vi.doMock("../src/pages/Settings.svelte", async () => { await slow; return { default: () => {} }; });
    const title = '<h1 id="title" tabindex="-1"></h1>';
    document.body.innerHTML = `<main>${title}</main><input>`;
    history.replaceState(null, "", "#tasks");
    await w.store.go();
    history.replaceState(null, "", "#safety");
    const going = w.store.go();
    await vi.waitFor(() => expect(document.activeElement?.id).toBe("title"));
    if (movedOn) document.querySelector("input")!.focus();
    document.querySelector("main")!.innerHTML = title;
    expect(document.activeElement?.id).toBe("");
    come();
    await going;
    expect(document.activeElement?.tagName).toBe(movedOn ? "INPUT" : "H1");
  }
});

test("every screen has a page, and only those a person may open load ahead", async () => {
  const { partOf, partsFor } = (await start(false)).parts;
  const { SCREENS } = await import("../src/lib/router");
  const inFirst = Object.keys(SCREENS).filter((name) => !partOf({ name, arg: null }));
  expect(inFirst.sort()).toEqual(["by-hand", "on", "person", "routines", "tasks", "thing"]);
  expect(partOf({ name: "sessions", arg: "x" })).toBe("session");
  expect(partsFor((name) => name === "approvals")).toEqual(["activity"]);
  expect(partsFor((name) => name === "sessions")).toEqual(["activity", "session"]);
});
