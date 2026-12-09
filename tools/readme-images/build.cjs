// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Draws the lens images at the top of the README into docs/images/:
//
//   lens-hero.svg       the lens drifts in, then moves between four places in the scene, forever
//   lens-directory.svg  the lens drifts in and rests on the staff directory
//   lens-approve.svg    the lens drifts in and rests on the changes that wait for approval
//
// and a PNG of each at twice the README's width, showing where the lens rests, for viewers that
// do not show SVG. It also draws integrations.svg and .png: the marks of some of the systems
// incentru connects to, as they ship in internal/connector/modules.
//
// The scene is scene.html, drawn twice: as the AI tool sees it (placeholders) and as the InCentru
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
const fonts = path.join(repo, "internal/client/web/fonts");

const W = 1600, H = 900;
const MAG = 1.08; // the real view is magnified this much about the lens centre
const R0 = 210; // the lens is drawn with this radius and scaled to each stop's radius
const EASE = "cubic-bezier(.65,0,.35,1)";

// Where the lens rests: centre x, centre y, radius.
const STOPS = {
  ticket: [760, 300, 210],
  directory: [1250, 280, 188],
  approval: [1262, 612, 218],
  chat: [334, 470, 200],
};
const OFF_LEFT = [-280, 450, 200]; // outside the scene, where the lens comes from

const ALT =
  "A Monday morning in IT as an AI tool sees it: an AI session, five helpdesk tickets and a staff " +
  "directory where every person is a placeholder such as [name 1] and every message is held back. " +
  "A glass lens moves over it, magnifies what is under it and shows the same view with the real " +
  "people: Priya Nair, locked out after getting a new phone, Jonas Berg, Omar Haddad, and two " +
  "changes waiting for approval.";

// Runs in the page: turns the scene into SVG markup. Every box with a background or a border
// becomes a rect or path, every line of text a <text> with the position of each character, the
// grid a pattern, and inline SVG icons are copied as they are.
function exportScene(prefix) {
  const num = (v) => Math.round(v * 100) / 100;
  const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const visible = (col) => col && col !== "transparent" && !/rgba\([^)]*,\s*0\)$/.test(col);
  const parts = [];

  const radius = (v, w, h) => {
    const n = parseFloat(v) || 0;
    return v.endsWith("%") ? (n / 100) * Math.min(w, h) : n;
  };
  const shape = (x, y, w, h, r, attrs) => {
    const [tl, tr, br, bl] = r.map((v) => Math.max(0, Math.min(v, w / 2, h / 2)));
    if (tl === tr && tr === br && br === bl) {
      return `<rect x="${num(x)}" y="${num(y)}" width="${num(w)}" height="${num(h)}"${tl ? ` rx="${num(tl)}"` : ""} ${attrs}/>`;
    }
    const d = `M${num(x + tl)} ${num(y)}H${num(x + w - tr)}A${num(tr)} ${num(tr)} 0 0 1 ${num(x + w)} ${num(y + tr)}` +
      `V${num(y + h - br)}A${num(br)} ${num(br)} 0 0 1 ${num(x + w - br)} ${num(y + h)}H${num(x + bl)}` +
      `A${num(bl)} ${num(bl)} 0 0 1 ${num(x)} ${num(y + h - bl)}V${num(y + tl)}A${num(tl)} ${num(tl)} 0 0 1 ${num(x + tl)} ${num(y)}Z`;
    return `<path d="${d}" ${attrs}/>`;
  };

  const root = document.querySelector("#scene > div");
  const base = root.getBoundingClientRect();
  const X = (v) => v - base.left, Y = (v) => v - base.top;

  const walk = (el) => {
    const cs = getComputedStyle(el);
    const b = el.getBoundingClientRect();
    const x = X(b.left), y = Y(b.top), w = b.width, h = b.height;

    if (el instanceof SVGSVGElement) {
      const svg = el.cloneNode(true);
      svg.setAttribute("x", num(x));
      svg.setAttribute("y", num(y));
      svg.removeAttribute("aria-hidden");
      parts.push(svg.outerHTML.replace(/ xmlns="[^"]*"/, ""));
      return;
    }
    if (el.dataset.grid) {
      const id = prefix + "-grid";
      parts.push(`<defs><pattern id="${id}" width="64" height="64" patternUnits="userSpaceOnUse">` +
        `<rect width="64" height="1" fill="${el.dataset.grid}"/><rect width="1" height="64" fill="${el.dataset.grid}"/></pattern></defs>`);
      parts.push(`<rect width="${num(w)}" height="${num(h)}" fill="url(#${id})"/>`);
      return;
    }
    if (w > 0 && h > 0) {
      const r = ["borderTopLeftRadius", "borderTopRightRadius", "borderBottomRightRadius", "borderBottomLeftRadius"]
        .map((k) => radius(cs[k], w, h));
      if (visible(cs.backgroundColor)) parts.push(shape(x, y, w, h, r, `fill="${cs.backgroundColor}"`));
      const sides = ["Top", "Right", "Bottom", "Left"].map((s) => ({
        w: parseFloat(cs["border" + s + "Width"]) || 0, c: cs["border" + s + "Color"], s: cs["border" + s + "Style"],
      }));
      const on = sides.filter((s) => s.w > 0 && s.s !== "none" && visible(s.c));
      if (on.length === 4 && on.every((s) => s.w === on[0].w && s.c === on[0].c)) {
        const bw = on[0].w;
        const dash = on[0].s === "dashed" ? ` stroke-dasharray="${num(bw * 3)} ${num(bw * 2)}"` : "";
        parts.push(shape(x + bw / 2, y + bw / 2, w - bw, h - bw, r.map((v) => v - bw / 2),
          `fill="none" stroke="${on[0].c}" stroke-width="${bw}"${dash}`));
      } else {
        sides.forEach((s, i) => {
          if (!(s.w > 0 && s.s !== "none" && visible(s.c))) return;
          const rect = [[x, y, w, s.w], [x + w - s.w, y, s.w, h], [x, y + h - s.w, w, s.w], [x, y, s.w, h]][i];
          parts.push(`<rect x="${num(rect[0])}" y="${num(rect[1])}" width="${num(rect[2])}" height="${num(rect[3])}" fill="${s.c}"/>`);
        });
      }
    }

    for (const node of el.childNodes) {
      if (node.nodeType === Node.ELEMENT_NODE) { walk(node); continue; }
      if (node.nodeType !== Node.TEXT_NODE || !node.data.trim()) continue;
      // One <text> per line, with every character placed where the browser put it.
      const lines = [];
      const range = document.createRange();
      for (let i = 0; i < node.data.length; i++) {
        range.setStart(node, i);
        range.setEnd(node, i + 1);
        const cr = range.getClientRects()[0];
        if (!cr || cr.width === 0) continue;
        let line = lines[lines.length - 1];
        if (!line || Math.abs(line.top - cr.top) > 2) lines.push(line = { top: cr.top, height: cr.height, chars: [], xs: [] });
        line.chars.push(node.data[i]);
        line.xs.push(num(X(cr.left)));
      }
      for (const line of lines) {
        while (line.chars.length && line.chars[line.chars.length - 1] === " ") { line.chars.pop(); line.xs.pop(); }
        if (!line.chars.length) continue;
        // IBM Plex: ascender 1025 and descender 275 per 1000 units, so the baseline sits at
        // 1025/1300 of the character box.
        const baseline = Y(line.top) + line.height * (1025 / 1300);
        const mono = cs.fontFamily.includes("Mono");
        parts.push(`<text xml:space="preserve" x="${line.xs.join(" ")}" y="${num(baseline)}" font-family="${mono ? "IBM Plex Mono" : "IBM Plex Sans"}" ` +
          `font-size="${cs.fontSize}" font-weight="${cs.fontWeight}" fill="${cs.color}">${esc(line.chars.join(""))}</text>`);
      }
    }
  };
  walk(root);
  return parts.join("\n");
}

const font = (family, weight, file) =>
  `@font-face{font-family:'${family}';font-weight:${weight};src:url(data:font/woff2;base64,` +
  fs.readFileSync(path.join(fonts, file)).toString("base64") + ") format('woff2')}";

// The lens transform for one stop, as CSS: the lens is drawn at the origin with radius R0.
const lens = ([x, y, r]) => `transform:translate(${x}px,${y}px) scale(${(r / R0).toFixed(4)})`;
// The real view, magnified about the lens centre.
const zoom = ([x, y]) => `transform:translate(${(x * (1 - MAG)).toFixed(2)}px,${(y * (1 - MAG)).toFixed(2)}px) scale(${MAG})`;

// Keyframes for a list of [percent, stop] pairs.
const keyframes = (name, frames) => ["lens", "zoom"].map((kind) =>
  `@keyframes ${name}-${kind}{` +
  frames.map(([p, s]) => `${p}%{${kind === "lens" ? lens(s) : zoom(s)}}`).join("") + "}").join("\n");

// The hero: drift in to the ticket, then tour the four stops, 2.2 s at each and 1.4 s between.
function heroMotion() {
  const enter = 2.6, rest = 2.2, move = 1.4;
  const order = ["ticket", "directory", "approval", "chat"];
  const cycle = order.length * (rest + move);
  const frames = [];
  order.forEach((k, i) => {
    const t = i * (rest + move);
    frames.push([+(t / cycle * 100).toFixed(3), STOPS[k]]);
    frames.push([+((t + rest) / cycle * 100).toFixed(3), STOPS[k]]);
  });
  frames.push([100, STOPS.ticket]);
  return {
    rest: STOPS.ticket,
    css: keyframes("in", [[0, OFF_LEFT], [100, STOPS.ticket]]) + "\n" + keyframes("tour", frames),
    // The tour starts when the drift ends and, coming later in the list, takes over from it.
    anim: (kind) => `animation:in-${kind} ${enter}s ${EASE} both,tour-${kind} ${cycle}s ${EASE} ${enter}s infinite`,
  };
}

// The other images: drift in across the scene and rest on one stop.
function restMotion(stop) {
  return {
    rest: STOPS[stop],
    css: keyframes("in", [[0, OFF_LEFT], [100, STOPS[stop]]]),
    anim: (kind) => `animation:in-${kind} 3s ${EASE} .4s both`,
  };
}

function compose(ai, real, motion, tagWidth) {
  const css = [
    "/* IBM Plex, under the SIL Open Font License 1.1: internal/client/web/fonts/OFL.txt */",
    font("IBM Plex Sans", 400, "ibm-plex-sans-latin-400-normal.woff2"),
    font("IBM Plex Sans", 500, "ibm-plex-sans-latin-500-normal.woff2"),
    font("IBM Plex Sans", 600, "ibm-plex-sans-latin-600-normal.woff2"),
    font("IBM Plex Mono", 400, "ibm-plex-mono-latin-400-normal.woff2"),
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
    layers[mode] = await page.evaluate(exportScene, mode);
  }
  const tagWidth = await page.evaluate(() => {
    const c = document.createElement("canvas").getContext("2d");
    c.font = "500 17px 'IBM Plex Sans'";
    return Math.ceil(c.measureText("Only you see this").width) + 32;
  });

  const images = {
    "lens-hero": heroMotion(),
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
  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
