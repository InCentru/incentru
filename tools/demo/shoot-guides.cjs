// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the pictures of the four guides for a website, a shop, an office and a helpdesk
// (docs/guides). For each: the form to connect the system, a check-up, a task at its check step
// and a routine. It changes nothing in Example Org's systems, and turns two routines on.
//
// Usage: node shoot-guides.cjs <link of the app on Example Org> <link of a fresh app> <out dir>
// Start Example Org with `incentru demo --directory-address 127.0.0.1:0 --api-address 127.0.0.1:0`
// and the app with `incentru client -no-browser -port 0`, which prints the link. The fresh app is
// the same command with an INCENTRU_STATE_DIR of its own, where nothing was set up; it brings
// Microsoft 365 from the marketplace, so it needs the internet.
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
const { chromium } = require("playwright");

const [demoLink, freshLink, dir] = process.argv.slice(2);

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  const signIn = async (link) => {
    const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: 2, colorScheme: "dark" });
    const page = await context.newPage();
    await page.goto(link); // the link signs this browser in once
    await page.waitForSelector("h1");
    await page.close();
    return { context, origin: new URL(link).origin };
  };

  try {
    const [demo, fresh] = await Promise.all([signIn(demoLink), signIn(freshLink)]);

    // open runs steps on a page of its own, then takes the picture they return the end of: the
    // element the picture stops under, or nothing for the whole window.
    const shot = async (app, name, hash, steps) => {
      const page = await app.context.newPage();
      page.setDefaultTimeout(20000);
      await page.goto(app.origin + "/#" + hash);
      await page.waitForSelector("h1");
      await page.waitForTimeout(1200); // let the logos load
      const last = await steps(page);
      await page.waitForTimeout(500);
      let clip;
      if (last) {
        await page.evaluate(() => window.scrollTo(0, 0)); // the menu on the left follows the window
        const box = await last.boundingBox();
        clip = { x: 0, y: 0, width: 1280, height: Math.ceil(box.y + box.height + 12) };
      }
      await page.screenshot({ path: `${dir}/guide-${name}.png`, clip, fullPage: !!clip });
      await page.close();
    };
    const button = (page, name) => page.getByRole("button", { name }).first();
    const next = async (page) => {
      await page.locator("main button", { hasText: /^Next/ }).first().click();
      await page.waitForTimeout(1500);
    };
    const pick = async (page, label, text) => {
      await page.getByLabel(label).first().fill(text);
      await page.locator("main button", { hasText: text }).first().click();
    };
    const checkUp = (name) => async (page) => {
      await page.getByRole("link", { name: "Check up " + name, exact: true }).click();
      await page.waitForSelector(".sum", { timeout: 60000 });
    };
    // The quick start at the sign-in of the tile.
    const quick = (tile) => async (page) => {
      await page.locator("button.tile", { hasText: tile }).click();
      await page.getByRole("button", { name: "Next", exact: true }).click();
      const bring = page.getByRole("button", { name: "Set up", exact: true });
      const form = page.getByRole("button", { name: /^(Add|Sign in with) / }).first();
      await bring.or(form).first().waitFor();
      if (await bring.count()) await bring.click();
      await form.waitFor();
      return form;
    };
    const turnOn = async (page, name) => {
      const card = page.getByText(name, { exact: true }).last().locator("xpath=ancestor::*[.//button][1]");
      await card.getByRole("button", { name: /Turn on/ }).click();
      return card;
    };
    const task = (id) => "task/" + encodeURIComponent(id);

    // The quick start keeps its place for a window, so each page starts at the first question.
    const forms = [
      shot(fresh, "shop-connect", "start/quick", quick("An online shop")),
      shot(fresh, "office-google-connect", "start/quick", quick("Google Workspace")),
      shot(fresh, "office-microsoft-connect", "start/quick", quick("Microsoft 365")),
      shot(fresh, "helpdesk-connect", "start/quick", quick("A helpdesk")),
      shot(fresh, "site-connect", "connect/wordpress", async (page) => button(page, /^(Add|Sign in with) WordPress/)),
    ];
    const checkUps = [
      shot(demo, "site-check-up", "checkups", checkUp("website")),
      shot(demo, "shop-check-up", "checkups", checkUp("shop")),
      shot(demo, "office-check-up", "checkups", checkUp("website-admin")),
      shot(demo, "helpdesk-check-up", "checkups", checkUp("helpdesk")),
    ];
    const tasks = [
      shot(demo, "site-task", task("task:website-admin:spam_accounts"), async (page) => {
        await page.locator("main select").first().selectOption({ label: "The last 30 days" });
        await next(page);
        await page.getByLabel(/Remove these accounts/).first().check();
        await next(page);
        return button(page, /^Make the/);
      }),
      shot(demo, "shop-task", task("recipe:refund_order"), async (page) => {
        await pick(page, "Order", "1042");
        await page.getByLabel(/^Reason/).fill("Arrived damaged");
        await next(page);
        await next(page);
        return button(page, /^Make the/);
      }),
      shot(demo, "office-task", task("recipe:someone_leaving"), async (page) => {
        await pick(page, "Who is leaving", "Felix Novak");
        await pick(page, /Who takes over/, "Lena Hartmann");
        await next(page);
        await next(page);
        return button(page, /^Make the/);
      }),
      shot(demo, "helpdesk-task", task("task:helpdesk:hand_over"), async (page) => {
        await pick(page, "Whose tickets", "Hana Sato");
        await pick(page, "Who takes them over", "Mei Chen");
        await next(page);
        return button(page, /^Make the/);
      }),
    ];
    await Promise.all([...forms, ...checkUps, ...tasks]);

    // One after the other: each changes the page of routines the next one shows.
    await shot(demo, "office-routine", "routines", async (page) => {
      const card = await turnOn(page, "Weekly tidy-up");
      await card.scrollIntoViewIfNeeded();
    });
    await shot(demo, "helpdesk-routine", "routines", async (page) => {
      const card = await turnOn(page, "Weekly helpdesk report");
      await card.getByLabel(/Send to/).fill("team@example.org");
      await card.evaluate((e) => window.scrollTo(0, e.getBoundingClientRect().bottom + window.scrollY - 700));
    });
    await shot(demo, "site-routine", "routines", async (page) => {
      await turnOn(page, "Tell me when the website is down");
      await button(page, "Turn it on").click();
      await page.waitForTimeout(8000); // let the notice that it is on go away
      await page.evaluate(() => window.scrollTo(0, 0));
    });
    await shot(demo, "shop-routine", "routines", async (page) => {
      await turnOn(page, "Morning check");
      await button(page, "Turn it on").click();
      await page.waitForTimeout(1500);
      await page.goto(demo.origin + "/#routine/morning-check");
      await button(page, "Run it now").click();
      await page.waitForTimeout(6000);
      await page.goto(demo.origin + "/#routines");
      await page.waitForTimeout(3000);
      await page.evaluate(() => window.scrollTo(0, 0));
    });
  } finally {
    await browser.close();
  }
})();
