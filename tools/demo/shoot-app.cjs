// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the screenshots of the app that the README and docs/ show, on `incentru demo`:
// the places, a person's page, who has access, an access review, a task at its check step, what a shop can do, a check-up, a safe copy, and the three first-run questions.
//
// Usage: node shoot-app.cjs <client link> <out dir>
// Start the demo with `incentru demo --directory-address 127.0.0.1:0 --api-address 127.0.0.1:0`
// and the app with `incentru client -no-browser -port 0`, which prints the link.
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
const { chromium } = require("playwright");

const [link, dir] = process.argv.slice(2);

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  try {
    const page = await browser.newPage({
      viewport: { width: 1280, height: 860 },
      deviceScaleFactor: 2,
      colorScheme: "dark",
    });
    const origin = new URL(link).origin;
    await page.goto(link); // the link signs this browser in once
    await page.waitForSelector(".rail");
    const open = async (hash, ready) => {
      await page.goto(origin + "/#" + hash);
      await page.reload(); // the same address again would not draw the page anew
      await page.waitForSelector(ready || "main h1, main h2");
      await page.waitForTimeout(1200); // let the logos load
    };
    const shot = (name, opts = {}) => page.screenshot({ path: `${dir}/${name}.png`, ...opts });

    // Find or do, open over Tasks with a name typed.
    await open("tasks");
    await page.keyboard.press("Control+k");
    await page.keyboard.type("Priya");
    await page.waitForTimeout(1500);
    await shot("app-find-or-do");

    // Find: type the name; the result list appears below the field.
    await open("find");
    await page.getByRole("searchbox").or(page.locator("input[type=search], input[type=text]")).first().fill("Priya Nair");
    await page.waitForTimeout(1500);
    await shot("app-find");
    await page.locator("main a", { hasText: "Priya Nair" }).first().click();
    await page.waitForTimeout(1500);
    await shot("app-person", { fullPage: true });

    // Unlock someone who is locked out, up to its check step.
    await open("task/" + encodeURIComponent("task:staff-directory:unlock"), "form");
    await page.locator("form input").first().fill("Priya Nair");
    await page.locator("main button", { hasText: "Priya Nair" }).first().click();
    await page.locator("main button", { hasText: /^Next/ }).first().click();
    await page.waitForTimeout(1500);
    await shot("app-task-preview");

    // Who left and can still get in.
    await open("people/left", "main table");
    await shot("app-access");

    // A review of everyone's access, with one account to remove.
    await open("people", "main table");
    await page.getByRole("button", { name: "Start an access review" }).click();
    await page.getByRole("group", { name: /^Viktor Olsen/ }).getByRole("button", { name: "Remove" }).first().click();
    await page.waitForTimeout(300);
    await page.getByRole("button", { name: "Keep all shown" }).click();
    await page.waitForTimeout(500);
    await page.evaluate(() => window.scrollTo(0, 0));
    await shot("app-access-review");

    // The shop's page, at everything it can do.
    await open("connections/shop", "#todo");
    const all = page.locator("details", { has: page.getByText("Everything you can do here", { exact: true }) }).first();
    await all.locator("summary").first().click();
    await all.evaluate((e) => window.scrollTo(0, e.getBoundingClientRect().top + window.scrollY - 40));
    await page.waitForTimeout(300);
    await shot("app-system-actions");

    // A check-up of the website, which takes some seconds.
    await open("checkups", "form");
    await page.getByRole("link", { name: "Check up website", exact: true }).click();
    await page.waitForSelector(".sum", { timeout: 60000 });
    await page.waitForTimeout(500);
    await shot("app-check-up");

    // Copy safely: a text, and the copy with stand-ins.
    await open("copy", "textarea");
    await page.locator("textarea").first().fill("Hi, Mei Chen (mei.chen@example.org, +40 721 555 014) can't open the shared calendar. Any idea what to check?");
    await page.getByRole("button", { name: "Make a safe copy" }).click();
    await page.waitForTimeout(1500);
    await shot("app-copy-safely");

    await open("tasks");
    await shot("app-tasks");

    await open("activity");
    await shot("app-activity");
    await open("systems");
    await shot("app-systems", { fullPage: true });
    await open("settings");
    await shot("app-settings", { fullPage: true });

    // The first run, with nothing saved in this browser yet.
    await open("start/quick", "h1");
    await page.locator("button.tile", { hasText: "A website" }).click();
    await shot("first-run-what");
    await page.getByRole("button", { name: "Next", exact: true }).click();
    await page.waitForTimeout(1000);
    await shot("first-run-sign-in");
    await page.getByRole("button", { name: "Skip for now" }).click();
    await page.waitForTimeout(800);
    await shot("first-run-ai");
  } finally {
    await browser.close();
  }
})();
