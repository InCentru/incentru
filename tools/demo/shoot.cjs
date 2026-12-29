// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the screenshots for record.sh: docs/images/client.png, the InCentru Client's chat for
// the replayed session, with each call shown with the real values; and, when their paths are
// given, the session's "What your AI saw" panel and the same panel with one field's Change open.
//
// Usage: node shoot.cjs <client link> <session id> <out.png> [<review.png> <review-change.png>]
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
const { chromium } = require("playwright");

const [link, sessionId, out, review, reviewChange] = process.argv.slice(2);

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  try {
    const page = await browser.newPage({
      viewport: { width: 1280, height: 1320 }, // tall enough for the plan and all four changes
      deviceScaleFactor: 2,
      colorScheme: "light",
    });
    await page.goto(link); // the link signs this browser in once
    await page.waitForSelector(".rail");
    await page.goto(new URL(link).origin + "/#sessions/" + sessionId);
    await page.waitForSelector("[id^=call-]");
    await page.waitForTimeout(800); // let the chat settle
    await page.screenshot({ path: out });
    if (review) {
      await page.setViewportSize({ width: 1280, height: 1000 });
      const panel = page.locator("details.seen");
      if (!(await panel.evaluate((d) => d.open))) await panel.locator(":scope > summary").click();
      await panel.locator("details.sys").first().evaluate((d) => { d.open = true; });
      await panel.evaluate((d) => {
        d.style.scrollMarginTop = "calc(var(--head) + 12px)"; // below the header, which stays in place
        d.scrollIntoView({ block: "start" });
      });
      await page.waitForTimeout(300);
      await page.screenshot({ path: review });
      if (reviewChange) {
        await panel.locator(".field button", { hasText: "Change it" }).first().click();
        await panel.getByRole("menu").scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
        await page.screenshot({ path: reviewChange });
      }
    }
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});
