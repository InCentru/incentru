// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Looks at every page of the app in a browser.
//
//   node scripts/look.mjs <a one-time Client link> pictures <folder> [page...]
//        WIDTHS, THEMES choose what is taken; SCREEN=1 takes only what fits the window
//   node scripts/look.mjs <a one-time Client link> audit [page...]
//   node scripts/look.mjs <a one-time Client link> keys [page...]
//   node scripts/look.mjs <a one-time Client link> check [page...]     both
//
// audit looks for text that doesn't fit or is too faint, and controls too small for a finger, in
// every language, theme and width. keys goes through each page with the Tab key alone.
//
// Start `incentru demo` and `incentru client -no-browser -port 0` in one INCENTRU_STATE_DIR; the
// second prints the link. INCENTRU names the incentru that asks for changes the way an AI tool
// does; without it, the pages of waiting changes are left out. CHROME names a browser to use.

import { mkdirSync } from "node:fs";
import { availableParallelism } from "node:os";
import { chromium } from "playwright-core";
import { contrast, focused, layout, missed } from "./audit.mjs";
import { pages, prepare } from "./pages.mjs";

const [link, what, ...rest] = process.argv.slice(2);
if (!link || !what) throw new Error("usage: node scripts/look.mjs <a one-time Client link> pictures <folder> | audit | keys | check [page...]");
const AT_ONCE = Math.max(4, availableParallelism());
const origin = new URL(link).origin;
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});

const first = await browser.newContext();
const signIn = await first.newPage();
await signIn.goto(link);
await signIn.waitForSelector("h1");
await signIn.waitForTimeout(800);
const storageState = await first.storageState();
const token = await signIn.evaluate(() => localStorage.getItem("incentru-session"));
async function call(method, path, body) {
  const r = await fetch(origin + path, { method, headers: { "Content-Type": "application/json", Authorization: "Bearer " + token }, body: body && JSON.stringify(body) });
  const text = await r.text();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${text.slice(0, 200)}`);
  return text ? JSON.parse(text) : null;
}
const all = pages(await prepare(call, process.env.INCENTRU));

/** each runs f(page, one) for every page in the list, AT_ONCE at a time, each in its own context. A page in the list may have options and an f of its own. */
async function each(list, options, f) {
  const queue = [...list];
  await Promise.all(Array.from({ length: AT_ONCE }, async () => {
    for (let one; (one = queue.shift()); ) {
      const context = await browser.newContext({ storageState, bypassCSP: true, ...options, ...one.options });
      const page = await context.newPage();
      page.setDefaultTimeout(15000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      // Some parts of a page arrive after the rest, so the page counts as open once nothing is being fetched.
      // The request that waits for what incentru does next is always open.
      const open = new Set();
      let quiet = Date.now();
      page.on("request", (r) => r.resourceType() === "fetch" && !r.url().includes("/api/doing") && open.add(r));
      for (const end of ["requestfinished", "requestfailed"]) page.on(end, (r) => open.delete(r) && (quiet = Date.now()));
      try {
        await page.goto(`${origin}/#${one.address}`);
        await page.waitForSelector("h1");
        await page.waitForFunction(() => !document.querySelector(".wait")).catch(() => {});
        await page.waitForTimeout(what === "pictures" ? 700 : 400);
        for (const until = Date.now() + 10000; (open.size || Date.now() - quiet < 200) && Date.now() < until; ) await page.waitForTimeout(50);
        if (one.press) await one.press(page);
        await (one.f || f)(page, one);
      } catch (e) {
        console.log(`${one.name}: ${e.message.split("\n")[0]}`);
        process.exitCode = 1;
      }
      for (const e of errors) console.log(`${one.name}: error in the page: ${e}`);
      await context.close();
    }
  }));
}

if (what === "pictures") {
  const [dir, ...names] = rest;
  mkdirSync(dir, { recursive: true });
  await each(names.length ? all.filter((p) => names.includes(p.name)) : all, { viewport: { width: 1440, height: 900 } }, async (page, one) => {
    for (const colorScheme of (process.env.THEMES || "dark,light").split(","))
      for (const width of (process.env.WIDTHS || "1440,1024").split(",").map(Number)) {
        await page.emulateMedia({ colorScheme });
        await page.setViewportSize({ width, height: 900 });
        await page.waitForTimeout(500);
        await page.screenshot({ path: `${dir}/${one.name}-${colorScheme}-${width}.png`, fullPage: !process.env.SCREEN, animations: "disabled" });
      }
  });
}
const picked = rest.length ? all.filter((p) => rest.includes(p.name)) : all;
const found = new Map();
/** note keeps what is wrong once, with every place it is seen at. */
const note = (page, wrong, where) => {
  const key = `${page}: ${wrong}`;
  found.set(key, [...(found.get(key) || []), where]);
};

/** still stops all movement, so a place or a colour is never read halfway through a change. */
const still = (page) => page.addStyleTag({ content: "*,*::before,*::after{transition:none!important;animation:none!important}" });

if (what === "audit" || what === "check") {
  const WIDTHS = [360, 640, 768, 900, 1024, 1140, 1440, 1920];
  const wide = (language) => async (page, one) => {
    await still(page);
    for (const width of WIDTHS) {
      await page.setViewportSize({ width, height: 900 });
      for (const w of await page.evaluate(layout, false)) note(one.name, w, `${language} ${width}`);
    }
    // Colours are the same in every language.
    for (const colorScheme of language === "en" ? ["dark", "light"] : []) {
      await page.emulateMedia({ colorScheme });
      for (const w of await page.evaluate(contrast)) note(one.name, w, `${language} ${colorScheme}`);
    }
  };
  const touch = async (page, one) => {
    for (const w of await page.evaluate(layout, true)) note(one.name, w, "touch");
  };
  const phone = { locale: "ro", viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true };
  const looks = picked.flatMap((p) => [
    ...["en", "ro"].map((language) => ({ ...p, options: { locale: language }, f: wide(language) })),
    { ...p, options: phone, f: touch },
  ]);
  await each(looks, { viewport: { width: 1440, height: 900 }, reducedMotion: "reduce" });
}

if (what === "keys" || what === "check") {
  await each(picked, { viewport: { width: 1440, height: 900 }, reducedMotion: "reduce" }, async (page, one) => {
    await still(page);
    await page.evaluate(() => {
      document.activeElement?.blur();
      getSelection()?.removeAllRanges();
      // What comes up while the key goes round may stand behind it, so only what is here now counts.
      for (const e of document.querySelectorAll("body *")) e.dataset && (e.dataset.there = "1");
    });
    const seen = new Set();
    // The first round may start in the middle of the page, and ends at the window itself.
    for (let i = 0, rounds = 0, last = ""; i < 900 && rounds < 2; i++) {
      await page.keyboard.press("Tab");
      let f = await page.evaluate(focused);
      if (f?.wrong.length) f = await page.evaluate(focused);
      if (!f) rounds++;
      // A date or time field keeps the focus while the key goes through its parts.
      else if (seen.has(f.at) && f.at !== last) break;
      const again = !f || seen.has(f.at);
      if (f) seen.add(f.at);
      last = f?.at || "";
      for (const w of again ? [] : f.wrong) note(one.name, `${w}: "${f.name}"`, "keys");
    }
    for (const name of await page.evaluate(missed)) note(one.name, `the Tab key never reaches "${name}"`, "keys");
  });
}

for (const [wrong, where] of found) console.log(`${wrong} (${[...new Set(where)].join(", ")})`);
if (what !== "pictures") console.log(found.size ? `${found.size} things to fix on ${picked.length} pages` : `${picked.length} pages, nothing to fix`);
if (found.size) process.exitCode = 1;
await browser.close();
