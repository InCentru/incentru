// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Takes the frames of demo.gif for record.sh. First each call as the InCentru Client shows it,
// with the real values; then, step by step, demo.html with the chat as the model saw it above the
// newest call in the Client. Writes the frames and list.txt, which tells ffmpeg how long each
// frame stays.
//
// Usage: node shoot.cjs <session.json> <answers.jsonl> <client link> <session id> <out dir>
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
const fs = require("fs");
const path = require("path");
const { chromium } = require("playwright");

const [sessionFile, answersFile, link, sessionId, out] = process.argv.slice(2);
const session = JSON.parse(fs.readFileSync(sessionFile, "utf8"));
const answers = new Map();
for (const line of fs.readFileSync(answersFile, "utf8").split("\n")) {
  if (!line.trim()) continue;
  const m = JSON.parse(line);
  if (m.id > 1) answers.set(m.id, m.result || { isError: true, content: [{ type: "text", text: m.error.message }] });
}

// The model's words name the Client links of the session they were recorded in; point them at
// the replayed session.
const relink = (s) => s.replace(/#sessions\/[a-z2-7]{8}/g, "#sessions/" + sessionId);

let id = 2;
const steps = session.steps.map((step) => {
  if (step.say) return { say: relink(step.say) };
  if (step.you) return { you: step.you };
  const n = id - 1; // the Client numbers a session's calls from 1
  const a = answers.get(id++);
  if (!a) throw new Error("no answer for call " + n);
  const texts = a.content.filter((c) => c.type === "text").map((c) => c.text);
  if (a.isError) throw new Error("call " + n + " failed: " + texts.join(" "));
  return { call: step.call, answer: texts, n };
});

// How long each frame stays, in seconds: long enough to read what it adds.
function seconds(step, last) {
  if (!step) return 3;
  if (step.say) return Math.min(7, 2 + step.say.length / 70) + (last ? 3 : 0);
  if (step.you) return 1.8;
  if (step.call.name === "show_user") return 3.4;
  return /^read_/.test(step.call.name) ? 2.6 : 2.2;
}

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  try {
    // Each call in the Client, light theme. A read shows its answer from where the data starts,
    // since the chat already shows what was asked.
    const client = await browser.newPage({ viewport: { width: 1100, height: 1400 }, colorScheme: "light" });
    await client.goto(link); // the link signs this browser in once
    await client.waitForSelector(".rail");
    const origin = new URL(link).origin;
    for (const s of steps.filter((s) => s.call)) {
      await client.goto(origin + "/#sessions/" + sessionId + "/" + s.n);
      const card = client.locator("#call-" + s.n);
      await card.waitFor();
      await client.waitForTimeout(300); // the Client scrolls to the call on the next frame
      await card.evaluate((el, read) => {
        if (!read) return;
        for (const block of el.querySelectorAll(":scope > .stack")) {
          const label = block.querySelector(".gl")?.textContent;
          const pre = block.querySelector("pre");
          if (label === "Asked") block.style.display = "none";
          if (label === "Answer" && pre) {
            const lines = pre.textContent.split("\n");
            let at = lines.findIndex((l) => /^\s*"rows": \[/.test(l));
            if (at < 0) at = lines.findIndex((l) => /^\s*"json": \{/.test(l));
            // That line at the top of the box, with no part of the line above it showing. A short
            // answer cannot scroll that far, so the box is first made as tall as what follows the line.
            if (at > 0) {
              const style = getComputedStyle(pre);
              const top = at * parseFloat(style.lineHeight) + parseFloat(style.paddingTop) - 1;
              pre.style.maxHeight = Math.min(pre.clientHeight, pre.scrollHeight - top) + "px";
              pre.scrollTop = top;
            }
          }
        }
      }, /^read_/.test(s.call.name));
      s.client = "data:image/png;base64," + (await card.screenshot()).toString("base64");
    }

    const page = await browser.newPage({ viewport: { width: 840, height: 740 }, colorScheme: "light" });
    await page.goto("file://" + path.join(__dirname, "demo.html"));
    await page.evaluate((d) => window.load(d), { prompt: session.prompt, steps });
    fs.mkdirSync(out, { recursive: true });
    const list = [];
    for (let k = 0; k <= steps.length; k++) {
      await page.evaluate((k) => window.show(k), k);
      const file = String(k).padStart(3, "0") + ".png";
      await page.locator("#frame").screenshot({ path: path.join(out, file) });
      list.push(`file '${file}'`, `duration ${seconds(steps[k - 1], k === steps.length).toFixed(2)}`);
    }
    // ffmpeg's concat reader takes the last duration only when the last file is named again.
    list.push(list[list.length - 2]);
    fs.writeFileSync(path.join(out, "list.txt"), list.join("\n") + "\n");
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});
