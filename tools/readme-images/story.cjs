// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Draws the README's three story pictures: story-ask, story-tools and story-both.
//
// Each picture is a list of states of story.html, one after another in a loop. Every state is opened
// twice, as the AI tool sees it and as the app shows it, and split into parts. A part that looks the
// same in neighbouring states is one SVG group that stays; one that changes gets a group for each look,
// and one CSS animation over the whole loop shows and hides it. The app's view shows only inside the
// lens, a rounded rectangle that moves to the next place at the start of a state.
//
// Without its animations, each picture shows its resting state: that is what viewers who ask for reduced
// motion get, and what the PNG shows. The loop starts from there as well.
const fs = require("fs");
const path = require("path");
const { exportScene, FONTS } = require("./export.cjs");

const repo = path.resolve(__dirname, "../..");
const W = 880;
const FADE_IN = 250, FADE_OUT = 120, GLIDE = 950; // milliseconds
const RIM = 7; // how wide the frosted edge of the lens is
const ROOM = 8; // no name may come nearer than this to the lens's edge

// How far the lens reaches past what it rests on, sideways and up and down, and its corner radius.
const FIT = {
  lead: [16, 9, 23], line: [12, 8, 18], last: [12, 8, 18], card: [9, 9, 21], system: [9, 9, 21],
  tool: [5, 5, 21], question: [0, 10, 42], result: [10, 9, 21],
};

const BEATS = [0, 350, 2100, 3500, 5000, 8100, 8550, 9250, 9950, 10700], ASK = 13900;
const LENS = ["lead", "lead", "line", "line", "card", "card", "system0", "system1", "system2", "last"];

const PICTURES = [
  {
    name: "story-ask",
    height: 528,
    alt: "Someone asks their AI tool to help a person who can’t sign in. The AI reads the ticket, sees the person only " +
      "as [name 1], and prepares three changes. They wait in incentru, which shows the real name, Priya Nair, and an " +
      "Approve button. After the OK, the staff directory, the helpdesk and the device list are each updated.",
    loop: 3 * ASK,
    rest: 6200,
    states: [0, 1, 2].flatMap((ask) => BEATS.map((at, beat) => ({ at: ask * ASK + at, query: `scene=ask&ask=${ask}&beat=${beat}`, lens: LENS[beat] }))),
  },
  {
    name: "story-tools",
    height: 587,
    alt: "The incentru app in the middle, with seven tools folded out around it: Find, Tasks, Routines, Reports, Check-up, " +
      "Copy safely and Access. A glass lens opens them one after another and shows each one at work.",
    loop: 3400 + 7 * 3600,
    rest: 1600,
    linger: FADE_IN, // an open tool stays until the next one covers it
    states: [-1, 0, 1, 2, 3, 4, 5, 6].map((tool) => ({ at: tool < 0 ? 0 : 3400 + tool * 3600, query: `scene=tools&tool=${tool}`, lens: tool < 0 ? null : "tool" })),
  },
  {
    name: "story-both",
    height: 512,
    alt: "The same job started in two ways: asked of an AI tool, and filled in on a form. Both end in the same card in " +
      "incentru: Mei Chen is leaving on Friday, and eight changes wait for your OK.",
    loop: 9000,
    rest: 2000,
    states: [{ at: 0, query: "scene=both", lens: "question" }, { at: 6000, query: "scene=both", lens: "result" }],
  },
];

const num = (v) => +v.toFixed(2);
const percent = (t, loop) => +(t / loop * 100).toFixed(3);

// Lines the parts of all states up in one list that keeps the order each state paints them in, each with
// its looks and when each look shows: [from, until] in milliseconds, past the loop's end when it wraps.
function timeline(states, loop) {
  const order = [];
  const looks = new Map();
  states.forEach((state, i) => {
    let last = -1;
    const end = i + 1 < states.length ? states[i + 1].at : loop;
    for (const piece of state.pieces) {
      const key = piece.name || piece.svg + piece.at;
      let k = order.indexOf(key);
      if (k < 0) order.splice(k = last + 1, 0, key);
      last = k;
      if (!looks.has(key)) looks.set(key, new Map());
      const id = piece.svg + piece.at + piece.opacity;
      const look = looks.get(key).get(id) || { ...piece, spans: [] };
      looks.get(key).set(id, look);
      const span = look.spans[look.spans.length - 1];
      if (span && span[1] === state.at && !piece.stay) { span[1] = end; continue; }
      const from = state.at + piece.wait;
      look.spans.push([from, piece.stay ? from + piece.stay : end, state.at]);
    }
  });
  return order.flatMap((key) => [...looks.get(key).values()].map((look) => {
    const always = look.spans.length === 1 && look.spans[0][2] === 0 && look.spans[0][1] === loop;
    const first = look.spans[0], last = look.spans[look.spans.length - 1];
    if (first !== last && first[2] === 0 && last[1] === loop) {
      last[1] = loop + first[1];
      look.spans.shift();
    }
    return { ...look, always };
  }));
}

const showsAt = (look, t, loop) => look.always || look.spans.some(([a, b]) => (t >= a && t < b) || (t + loop >= a && t + loop < b));

// The keyframes that show one look: it fades in, sliding up a little, and fades out.
function showFrames(look, loop, linger) {
  const up = look.still ? "" : ";transform:translateY(8px)", flat = look.still ? "" : ";transform:none";
  const stops = new Map();
  const at = (t, style) => stops.set(percent(t % loop, loop), style);
  for (const [a, b] of look.spans) {
    at(a, "opacity:0" + up);
    at(a + FADE_IN, "opacity:1" + flat);
    at(b + linger, "opacity:1" + flat);
    at(b + linger + FADE_OUT, "opacity:0" + flat);
  }
  // A look that goes at the loop's end is still whole when the next loop starts.
  const wraps = showsAt(look, loop - 1, loop);
  if (!stops.has(0)) stops.set(0, (showsAt(look, 0, loop) ? "opacity:1" : "opacity:0") + flat);
  stops.set(100, (wraps ? "opacity:1" : "opacity:0") + flat);
  return [...stops].sort((a, b) => a[0] - b[0]).map(([p, style]) => `${p}%{${style}}`).join("");
}

// The keyframes of a line that draws itself, or of the dot that runs along one. It holds its end until it has faded.
function strokeFrames(look, loop) {
  const [from, to] = look.run ? [0, -100] : [100, 0];
  const at = (t, v) => `${percent(Math.min(t, loop), loop)}%{stroke-dashoffset:${v}}`;
  return at(0, from) + look.spans.map(([a, b]) => at(a, from) + at(a + (look.run || look.draw), to) + at(b + FADE_OUT, to)).join("") + at(loop, to);
}

const boxStyle = (b) => `x:${num(b.x)}px;y:${num(b.y)}px;width:${num(b.w)}px;height:${num(b.h)}px;rx:${b.r}px`;
const boxAttrs = (b) => `x="${num(b.x)}" y="${num(b.y)}" width="${num(b.w)}" height="${num(b.h)}" rx="${b.r}"`;

// Where the lens goes, and when: around the box in the AI's view and the one in the app's, which differ
// because a name and its stand-in are not equally long.
function lensStops(picture, states) {
  const stops = states.map((state, i) => {
    if (!state.lens) return { at: state.at };
    // What the lens goes to may only appear in the next state; it is on its way by then.
    const spot = (mode) => states.slice(i).map((s) => s[mode].spots[state.lens]).find(Boolean);
    const real = spot("real"), ai = spot("ai") || real;
    const [px, py, r] = FIT[state.lens.replace(/\d/, "")];
    const x = Math.min(real.x, ai.x) - px, y = Math.min(real.y, ai.y) - py;
    const box = { x, y, w: Math.max(real.x + real.w, ai.x + ai.w) + px - x, h: Math.max(real.y + real.h, ai.y + ai.h) + py - y, r };
    for (const n of state.real.names) {
      const over = n.x < x + box.w && n.x + n.w > x && n.y < y + box.h && n.y + n.h > y;
      const room = Math.min(n.x - x, x + box.w - n.x - n.w, n.y - y, y + box.h - n.y - n.h);
      if (over && room < ROOM) throw new Error(`${picture.name}: "${n.text}" is ${num(room)} from the lens's edge at ${state.query}`);
    }
    if (x < 0 || y < 0 || x + box.w > W || y + box.h > picture.height) throw new Error(`${picture.name}: the lens leaves the picture at ${state.query}`);
    return { at: state.at, box, shown: 1 };
  });
  stops.forEach((s, i) => {
    if (s.box) return;
    // While nothing is open, the lens is a small one in the middle of what it opens next.
    const next = stops.slice(i).concat(stops).find((o) => o.shown).box;
    Object.assign(s, { shown: 0, box: { x: next.x + next.w / 2 - 20, y: next.y + next.h / 2 - 14, w: 40, h: 28, r: 14 } });
  });
  return stops.filter((s, i) => !i || boxStyle(s.box) !== boxStyle(stops[i - 1].box));
}

function lensFrames(stops, loop) {
  const last = stops[stops.length - 1];
  const step = (each) => stops.map((s, i) => each(s, i ? stops[i - 1] : last, i + 1 < stops.length ? stops[i + 1].at : loop)).join("");
  const p = (t) => percent(t, loop);
  const move = step((s, from, until) =>
    `${p(s.at)}%{${boxStyle(from.box)};animation-timing-function:cubic-bezier(.3,.9,.3,1)}${p(Math.min(s.at + GLIDE, until - 1))}%{${boxStyle(s.box)}}`) + `100%{${boxStyle(last.box)}}`;
  const show = stops.some((s) => !s.shown) &&
    step((s, from) => `${p(s.at)}%{opacity:${from.shown}}${p(s.at + 300)}%{opacity:${s.shown}}`) + `100%{opacity:${last.shown}}`;
  return { move, show };
}

function compose(picture, states) {
  const { loop, rest, height: H } = picture;
  const css = [], ids = new Map();
  // Looks that come and go together share their keyframes.
  const rule = (frames, shown) => {
    if (!ids.has(frames)) {
      const id = "k" + ids.size.toString(36);
      ids.set(frames, id);
      css.push(`@keyframes ${id}{${frames}}.${id}{${shown ? "" : "opacity:0;"}animation-name:${id}}`);
    }
    return ids.get(frames);
  };
  const stroke = (look) => {
    const id = "s" + css.length.toString(36);
    css.push(`@keyframes ${id}{${strokeFrames(look, loop)}}.${id}{animation-name:${id}}`);
    return id;
  };

  const layer = (mode) => {
    const placed = (at) => `<g transform="translate(${at[0]} ${at[1]}) scale(${at[2]})">`;
    let out = "", open = "";
    for (const look of timeline(states.map((s) => ({ at: s.at, pieces: s[mode].pieces })), loop)) {
      let svg = look.svg;
      if (look.opacity < 1) svg = `<g opacity="${look.opacity}">${svg}</g>`;
      if (look.draw || look.run) {
        svg = svg.replace("<path ", `<path class="a ${stroke(look)}" pathLength="100" stroke-dasharray="${look.run ? "0.01 300" : "100 300"}" `);
      }
      const key = look.always ? String(look.at) : "";
      if (open !== key) { out += (open ? "</g>\n" : "") + (key ? placed(look.at) + "\n" : ""); open = key; }
      out += look.always ? svg + "\n" : `<g class="a ${rule(showFrames(look, loop, picture.linger || 0), showsAt(look, rest, loop))}">${placed(look.at)}${svg}</g></g>\n`;
    }
    return out + (open ? "</g>\n" : "");
  };
  const ai = layer("ai"), real = layer("real");

  const stops = lensStops(picture, states);
  const { move, show } = lensFrames(stops, loop);
  const resting = stops.filter((s) => s.at <= rest).pop();
  const box = boxAttrs(resting.box);
  css.push(`@keyframes lens{${move}}.lens{animation-name:lens}`);
  if (show) css.push(`@keyframes glass{${show}}.glass{opacity:${resting.shown};animation-name:glass}`);

  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-labelledby="title">
<title id="title">${picture.alt}</title>
<style>
${FONTS.join("\n")}
.a{animation-duration:${loop}ms;animation-delay:-${rest}ms;animation-timing-function:linear;animation-iteration-count:infinite}
${css.join("\n")}
@media (prefers-reduced-motion:reduce){.a{animation-name:none}}
</style>
<defs>
<clipPath id="frame"><rect width="${W}" height="${H}" rx="16"/></clipPath>
<clipPath id="lens"><rect class="a lens" ${box}/></clipPath>
<pattern id="dots" width="26" height="26" patternUnits="userSpaceOnUse"><circle cx="13" cy="13" r="1.2" fill="#e4ebf7" fill-opacity=".07"/></pattern>
<filter id="soft" x="-30%" y="-30%" width="160%" height="170%"><feGaussianBlur stdDeviation="16"/></filter>
<linearGradient id="edge" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".42"/><stop offset=".32" stop-color="#fff" stop-opacity=".14"/><stop offset=".66" stop-color="#fff" stop-opacity=".1"/><stop offset="1" stop-color="#fff" stop-opacity=".32"/></linearGradient>
<linearGradient id="shine" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".9"/><stop offset=".3" stop-color="#fff" stop-opacity=".3"/><stop offset=".7" stop-color="#fff" stop-opacity=".2"/><stop offset="1" stop-color="#fff" stop-opacity=".5"/></linearGradient>
</defs>
<g clip-path="url(#frame)">
<rect width="${W}" height="${H}" fill="#07080a"/>
<rect width="${W}" height="${H}" fill="url(#dots)"/>
${ai}<g aria-hidden="true"${show ? ' class="a glass"' : ""}>
<g transform="translate(0 18)"><rect class="a lens" ${box} fill="#000" fill-opacity=".8" filter="url(#soft)"/></g>
<rect class="a lens" ${box} fill="none" stroke="#000" stroke-opacity=".5" stroke-width="2"/>
<g clip-path="url(#lens)">
<rect width="${W}" height="${H}" fill="#0f1319"/>
${real}<rect class="a lens" ${box} fill="none" stroke="url(#edge)" stroke-width="${2 * RIM}"/>
<rect class="a lens" ${box} fill="none" stroke="url(#shine)" stroke-width="3"/>
</g>
</g>
</g>
<rect x=".5" y=".5" width="${W - 1}" height="${H - 1}" rx="15.5" fill="none" stroke="#30363d"/>
</svg>
`;
}

async function drawStories(browser, out) {
  const page = await browser.newPage({ viewport: { width: 3000, height: 2000 } });
  const mark = fs.readFileSync(path.join(repo, "docs/images/logo.svg"), "utf8").match(/<path[^>]*>/g).join("");
  await page.addInitScript((m) => { window.MARK = m; }, mark);
  for (const picture of PICTURES) {
    const states = [];
    for (const state of picture.states) {
      const views = {};
      for (const mode of ["ai", "real"]) {
        await page.goto(`file://${path.join(__dirname, "story.html")}?${state.query}&mode=${mode}`);
        await page.evaluate(() => document.fonts.ready);
        views[mode] = await page.evaluate(exportScene, mode);
      }
      states.push({ ...state, ...views });
    }
    const file = path.join(out, picture.name + ".svg");
    fs.writeFileSync(file, compose(picture, states));
    const shot = await browser.newPage({ viewport: { width: W, height: picture.height }, deviceScaleFactor: 2, reducedMotion: "reduce" });
    await shot.goto("file://" + file);
    await shot.evaluate(() => document.fonts.ready);
    await shot.screenshot({ path: path.join(out, picture.name + ".png") });
    await shot.close();
    console.log("wrote docs/images/" + picture.name + ".svg and .png");
  }
  await page.close();
}

module.exports = { drawStories };
