// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the pictures for record.sh. First the InCentru Client, open on the replayed session at
// the change the model made; then hero.html, which lays out the chat as the model saw it beside
// that picture of the Client, and the change the directory received underneath.
//
// Usage: node shoot.cjs <session.json> <answers.jsonl> <client link> <session id> <change> <out.png>
const fs = require("fs");
const path = require("path");
const { chromium } = require("playwright");

const [sessionFile, answersFile, link, sessionId, change, out] = process.argv.slice(2);
const session = JSON.parse(fs.readFileSync(sessionFile, "utf8"));
const answers = new Map();
for (const line of fs.readFileSync(answersFile, "utf8").split("\n")) {
  if (!line.trim()) continue;
  const m = JSON.parse(line);
  if (m.id > 1) answers.set(m.id, m.result || { isError: true, content: [{ type: "text", text: m.error.message }] });
}

// The chat: the request, the model's words, and each call with the answer incentru gave it.
const origin = new URL(link).origin;
const relink = (s) => s.replace(/http:\/\/127\.0\.0\.1:\d+\/#sessions\/[a-z2-7]{8}/g, origin + "/#sessions/" + sessionId);
let id = 2;
let changeCall = 0;
const steps = session.steps.map((step) => {
  if (step.say) return { say: relink(step.say) };
  const n = id - 1; // the Client numbers a session's calls from 1
  const a = answers.get(id++);
  if (!a) throw new Error("no answer for call " + n);
  const texts = a.content.filter((c) => c.type === "text").map((c) => relink(c.text));
  if (a.isError) throw new Error("call " + n + " failed: " + texts.join(" "));
  const isChange = !step.call.arguments.dry_run && !/^read_/.test(step.call.name);
  if (isChange) changeCall = n;
  return { call: step.call, answer: texts, change: isChange };
});
if (!changeCall) throw new Error("the session makes no change");

(async () => {
  const browser = await chromium.launch();
  try {
    // The Client, in the light theme, at about the size it takes in the picture: the change and the
    // call after it (the newest call comes first), which shows the changed entry with real values.
    const client = await browser.newPage({ viewport: { width: 640, height: 2400 }, deviceScaleFactor: 2, colorScheme: "light" });
    await client.goto(link);
    await client.waitForSelector(".rail");
    await client.goto(origin + "/#sessions/" + sessionId + "/" + changeCall);
    const call = client.locator("#call-" + changeCall);
    await call.waitFor();
    await client.waitForTimeout(300); // the Client scrolls to the call on the next frame
    await client.evaluate(() => window.scrollTo(0, 0));
    const after = client.locator("#call-" + (changeCall + 1));
    const top = (await after.count()) ? await after.boundingBox() : await call.boundingBox();
    const box = await call.boundingBox();
    const shot = await client.screenshot({
      fullPage: true,
      clip: { x: 0, y: top.y - 12, width: 640, height: box.y + box.height + 16 - (top.y - 12) },
    });

    // The picture.
    const page = await browser.newPage({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2, colorScheme: "light" });
    await page.goto("file://" + path.join(__dirname, "hero.html"));
    await page.evaluate((d) => window.draw(d), {
      prompt: session.prompt,
      steps,
      client: "data:image/png;base64," + shot.toString("base64"),
      change,
    });
    await page.waitForFunction(() => document.fonts.status === "loaded" && document.querySelector("#client img").complete);
    await page.locator("#hero").screenshot({ path: out });
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});
