// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the screenshot docs/images/client.png for record.sh: the InCentru Client's chat for the
// replayed session, with each call shown with the real values.
//
// Usage: node shoot.cjs <client link> <session id> <out.png>
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
const { chromium } = require("playwright");

const [link, sessionId, out] = process.argv.slice(2);

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  try {
    const page = await browser.newPage({
      viewport: { width: 1280, height: 800 },
      deviceScaleFactor: 2,
      colorScheme: "light",
    });
    await page.goto(link); // the link signs this browser in once
    await page.waitForSelector(".rail");
    await page.goto(new URL(link).origin + "/#sessions/" + sessionId);
    await page.waitForSelector("[id^=call-]");
    await page.waitForTimeout(800); // let the chat settle
    await page.screenshot({ path: out });
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});
