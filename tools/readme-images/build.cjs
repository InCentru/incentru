// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Draws the images of the README into docs/images/. The story pictures, from story.html (see story.cjs):
//
//   story-ask.svg       someone asks an AI tool, says yes, and three systems change
//   story-tools.svg     the app's seven tools, opened one after another
//   story-both.svg      the same job, asked of an AI tool or filled in on a form
//
// Two pictures of a Monday morning in IT, from scene.html:
//
//   lens-directory.svg  the lens drifts in and rests on the staff directory
//   lens-approve.svg    the lens drifts in and rests on the changes that wait for approval
//
// and a PNG of each at twice the README's width, showing where the lens rests, for viewers that
// do not show SVG. It also draws integrations.svg and .png: the marks of some of the systems
// incentru connects to, as they ship in internal/connector/modules.
//
// Each scene is drawn twice: as the AI tool sees it (placeholders) and as the InCentru
// Client shows it (the real values). This script opens both in Chromium and writes what it sees as
// plain SVG shapes and text, with the IBM Plex fonts embedded. The real view shows only inside the
// lens. The images move with CSS animation, because pages that show an SVG as an image run no
// scripts, and they stand still for viewers who ask for reduced motion.
//
// Needs Node and Playwright with Chromium (`npm i playwright && npx playwright install chromium`).
// CHROME may name a Chrome or Chromium to use instead of Playwright's own.
// Run it from anywhere: node tools/readme-images/build.cjs
const fs = require("fs");
const path = require("path");
const { chromium } = require("playwright");

const repo = path.resolve(__dirname, "../..");
const out = path.join(repo, "docs/images");
const { exportScene, font, FONTS } = require("./export.cjs");
const { drawStories } = require("./story.cjs");

const W = 1600, H = 900;
const MAG = 1.08; // the real view is magnified this much about the lens centre
const R0 = 210; // the lens is drawn with this radius and scaled to each stop's radius
const EASE = "cubic-bezier(.65,0,.35,1)";

// Where the lens rests: centre x, centre y, radius.
const STOPS = {
  directory: [1250, 280, 188],
  approval: [1262, 612, 218],
};
const OFF_LEFT = [-280, 450, 200]; // outside the scene, where the lens comes from

const ALT =
  "A Monday morning in IT as an AI tool sees it: an AI session, five helpdesk tickets and a staff " +
  "directory where every person is a placeholder such as [name 1] and every message is held back. " +
  "A glass lens moves over it, magnifies what is under it and shows the same view with the real " +
  "people: Priya Nair, locked out after getting a new phone, Jonas Berg, Omar Haddad, and two " +
  "changes waiting for approval.";

// The lens transform for one stop, as CSS: the lens is drawn at the origin with radius R0.
const lens = ([x, y, r]) => `transform:translate(${x}px,${y}px) scale(${(r / R0).toFixed(4)})`;
// The real view, magnified about the lens centre.
const zoom = ([x, y]) => `transform:translate(${(x * (1 - MAG)).toFixed(2)}px,${(y * (1 - MAG)).toFixed(2)}px) scale(${MAG})`;

// Keyframes for a list of [percent, stop] pairs.
const keyframes = (name, frames) => ["lens", "zoom"].map((kind) =>
  `@keyframes ${name}-${kind}{` +
  frames.map(([p, s]) => `${p}%{${kind === "lens" ? lens(s) : zoom(s)}}`).join("") + "}").join("\n");

// Drift in across the scene and rest on one stop.
function restMotion(stop) {
  return {
    rest: STOPS[stop],
    css: keyframes("in", [[0, OFF_LEFT], [100, STOPS[stop]]]),
    anim: (kind) => `animation:in-${kind} 3s ${EASE} .4s both`,
  };
}

function compose(ai, real, motion, tagWidth) {
  const css = [
    ...FONTS,
    ".m{transform-box:view-box;transform-origin:0 0}",
    `.lens{${lens(motion.rest)};${motion.anim("lens")}}`,
    `.zoom{${zoom(motion.rest)};${motion.anim("zoom")}}`,
    motion.css,
    "@media (prefers-reduced-motion:reduce){.lens,.zoom{animation:none}}",
  ].join("\n");

  const tagH = 36, tagY = R0 + 18;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-labelledby="title">
<title id="title">${ALT}</title>
<style>
${css}
</style>
<defs>
<clipPath id="frame"><rect width="${W}" height="${H}" rx="16"/></clipPath>
<clipPath id="lens-clip"><circle r="${R0}" class="m lens"/></clipPath>
<filter id="soft" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="28"/></filter>
<filter id="rim-blur" x="-10%" y="-10%" width="120%" height="120%"><feGaussianBlur stdDeviation="1.6"/></filter>
<radialGradient id="inner" r="${R0}" cx="0" cy="0" gradientUnits="userSpaceOnUse">
<stop offset=".8" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#fff" stop-opacity=".09"/></radialGradient>
<radialGradient id="gloss-top" r="1" cx="0" cy="0" gradientUnits="userSpaceOnUse" gradientTransform="translate(-84 -235.2) scale(462 231)">
<stop offset="0" stop-color="#fff" stop-opacity=".26"/><stop offset=".44" stop-color="#fff" stop-opacity=".07"/><stop offset=".58" stop-color="#fff" stop-opacity="0"/></radialGradient>
<radialGradient id="gloss-bottom" r="1" cx="0" cy="0" gradientUnits="userSpaceOnUse" gradientTransform="translate(92.4 235.2) scale(235.2 126)">
<stop offset="0" stop-color="#fff" stop-opacity=".14"/><stop offset=".72" stop-color="#fff" stop-opacity="0"/></radialGradient>
<linearGradient id="rim" x1="-150" y1="-150" x2="150" y2="150" gradientUnits="userSpaceOnUse">
<stop offset="0" stop-color="#fff" stop-opacity=".9"/><stop offset=".35" stop-color="#fff" stop-opacity="0"/>
<stop offset=".7" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#fff" stop-opacity=".42"/></linearGradient>
</defs>
<g clip-path="url(#frame)">
<g>
${ai}
</g>
<g class="m lens" aria-hidden="true"><circle r="${R0}" cy="34" fill="#000" fill-opacity=".85" filter="url(#soft)"/></g>
<g clip-path="url(#lens-clip)">
<g class="m zoom">
${real}
</g>
</g>
<g class="m lens" aria-hidden="true">
<circle r="${R0}" fill="url(#inner)"/>
<circle r="${R0 - 8}" fill="none" stroke="#fff" stroke-opacity=".05" stroke-width="16"/>
<circle r="${R0}" fill="url(#gloss-top)"/>
<circle r="${R0}" fill="url(#gloss-bottom)"/>
<circle r="${R0 - 3}" fill="none" stroke="url(#rim)" stroke-width="3" filter="url(#rim-blur)"/>
<circle r="${R0 - 0.75}" fill="none" stroke="#fff" stroke-opacity=".32" stroke-width="1.5"/>
<circle r="${R0 + 0.5}" fill="none" stroke="#000" stroke-opacity=".5" stroke-width="1"/>
<rect x="${-tagWidth / 2}" y="${tagY}" width="${tagWidth}" height="${tagH}" rx="${tagH / 2}" fill="#181c23" fill-opacity=".88" stroke="#fff" stroke-opacity=".16"/>
<text x="0" y="${tagY + 23.5}" text-anchor="middle" font-family="IBM Plex Sans" font-size="17" font-weight="500" fill="#fff">Only you see this</text>
</g>
</g>
<rect x=".5" y=".5" width="${W - 1}" height="${H - 1}" rx="15.5" fill="none" stroke="#30363d"/>
</svg>
`;
}

// The integrations whose own mark ships in this repository, in the order the strip shows them.
const STRIP = ["okta", "keycloak", "google_workspace", "github", "gitlab", "nextcloud",
  "zendesk", "jira", "confluence", "redmine", "mattermost", "pagerduty"];

function strip() {
  const cols = 6, cw = W / cols, rowH = 190, top = 50, size = 64;
  const h = top * 2 + rowH * (Math.ceil(STRIP.length / cols) - 1) + size + 50;
  const dirs = STRIP.map((id) => path.join(repo, "internal/connector/modules", id));
  const names = dirs.map((dir) => JSON.parse(fs.readFileSync(path.join(dir, "connector.json"), "utf8")).name);
  const cells = dirs.map((dir, i) => {
    const name = names[i];
    const logo = fs.readFileSync(path.join(dir, "logo.svg"), "utf8").trim();
    const cx = cw * (i % cols) + cw / 2, y = top + rowH * Math.floor(i / cols);
    // The marks are drawn in currentColor; the nested svg sets that colour.
    const mark = logo.replace(/^<svg /, `<svg x="${cx - size / 2}" y="${y}" width="${size}" height="${size}" color="#d4d8de" `)
      .replace(/ xmlns="[^"]*"/, "");
    return mark + `\n<text x="${cx}" y="${y + size + 42}" text-anchor="middle" font-family="IBM Plex Sans" font-size="24" fill="#a8aeb8">${name}</text>`;
  });
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${h}" width="${W}" height="${h}" role="img" aria-labelledby="title">
<title id="title">The marks of some of the systems incentru connects to: ${names.join(", ")}.</title>
<style>
/* IBM Plex, under the SIL Open Font License 1.1: internal/client/web/fonts/OFL.txt */
${font("IBM Plex Sans", 400, "ibm-plex-sans-latin-400-normal.woff2")}
</style>
<rect x=".5" y=".5" width="${W - 1}" height="${h - 1}" rx="15.5" fill="#07080a" stroke="#30363d"/>
${cells.join("\n")}
</svg>
`;
}

(async () => {
  const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
  const page = await browser.newPage({ viewport: { width: W, height: H } });
  const layers = {};
  for (const mode of ["ai", "real"]) {
    await page.goto("file://" + path.join(__dirname, "scene.html") + "?mode=" + mode);
    await page.evaluate(() => document.fonts.ready);
    layers[mode] = (await page.evaluate(exportScene, mode)).pieces.map((p) => p.svg).join("\n");
  }
  const tagWidth = await page.evaluate(() => {
    const c = document.createElement("canvas").getContext("2d");
    c.font = "500 17px 'IBM Plex Sans'";
    return Math.ceil(c.measureText("Only you see this").width) + 32;
  });

  const images = {
    "lens-directory": restMotion("directory"),
    "lens-approve": restMotion("approval"),
  };
  for (const [name, motion] of Object.entries(images)) {
    const file = path.join(out, name + ".svg");
    fs.writeFileSync(file, compose(layers.ai, layers.real, motion, tagWidth));
    // The PNG shows where the lens rests, at twice the README's width of 880 pixels.
    const shot = await browser.newPage({ viewport: { width: W, height: H }, deviceScaleFactor: 1760 / W, reducedMotion: "reduce" });
    await shot.goto("file://" + file);
    await shot.evaluate(() => document.fonts.ready);
    await shot.screenshot({ path: path.join(out, name + ".png") });
    await shot.close();
    console.log("wrote docs/images/" + name + ".svg and .png");
  }
  const file = path.join(out, "integrations.svg");
  const svg = strip();
  fs.writeFileSync(file, svg);
  const h = +svg.match(/height="(\d+)"/)[1];
  const shot = await browser.newPage({ viewport: { width: W, height: h }, deviceScaleFactor: 1760 / W });
  await shot.goto("file://" + file);
  await shot.evaluate(() => document.fonts.ready);
  await shot.screenshot({ path: path.join(out, "integrations.png") });
  console.log("wrote docs/images/integrations.svg and .png");
  await drawStories(browser, out);
  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
