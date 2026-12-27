// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the pictures of changes that wait for approval, for docs/client.md and docs/tasks.md, on
// `incentru demo`: the list, one change, declining it, and a whole task. It asks for the
// changes the way an AI tool does, and leaves them waiting.
//
// Usage: node shoot-approvals.cjs <client link> <incentru binary> <out dir>
// Start the demo with `incentru demo --directory-address 127.0.0.1:0 --api-address 127.0.0.1:0`
// and the app with `incentru client -no-browser -port 0`, which prints the link, in the same
// INCENTRU_STATE_DIR as this script. The approve_changes lock is on unless you turned it off.
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
const { chromium } = require("playwright");
const { execFileSync } = require("child_process");

const [link, incentru, dir] = process.argv.slice(2);
const person = (uid) => `uid=${uid},ou=people,dc=example,dc=org`;

// ask sends tool calls to `incentru mcp`, in order.
const ask = (...calls) => {
  const lines = [
    { jsonrpc: "2.0", id: 1, method: "initialize",
      params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "your AI tool", version: "1" } } },
    { jsonrpc: "2.0", method: "notifications/initialized" },
    ...calls.map(([name, args], i) => ({ jsonrpc: "2.0", id: i + 2, method: "tools/call", params: { name, arguments: args } })),
  ];
  return execFileSync(incentru, ["mcp"], { input: lines.map((l) => JSON.stringify(l)).join("\n") + "\n", stdio: ["pipe", "pipe", "ignore"] }).toString();
};

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  try {
    const page = await browser.newPage({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: 2, colorScheme: "dark" });
    page.setDefaultTimeout(20000);
    await page.goto(link); // the link signs this browser in once
    await page.waitForSelector("h1");
    const origin = new URL(link).origin;
    const open = async (hash, wait) => {
      await page.goto(origin + "/#" + hash);
      await page.reload();
      await page.waitForSelector(wait);
      await page.waitForTimeout(1200); // let the logos load
    };
    const shot = (name) => page.screenshot({ path: `${dir}/${name}.png` });
    const details = async (text) => {
      await open("activity/waiting", "article.card");
      await page.locator("article.card", { hasText: text }).getByRole("link", { name: "See the details" }).click();
      await page.waitForSelector("dl.facts");
      await page.waitForTimeout(800);
    };

    ask(["staff-directory__unlock", { input: { dn: person("priya.nair") } }],
      ["staff-directory__modify", { input: { dn: person("mei.chen"), changes: { title: { op: "replace", values: ["Senior support engineer"] } } } }]);
    await open("activity/waiting", "article.card");
    await shot("approvals-list");
    await details("Mei Chen");
    await shot("approvals-detail");
    await page.getByRole("button", { name: /^Decline/ }).first().click();
    await page.locator("#decline-reason").fill("Not this week: ask Mei’s manager to confirm first.");
    await shot("approvals-reject");

    ask(["run_task", { task: "recipe:someone_leaving", inputs: { person: "felix.novak@example.org" } }]);
    await details("Someone is leaving");
    await page.screenshot({ path: `${dir}/approval-task.png`, fullPage: true });
  } finally {
    await browser.close();
  }
})();
