// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What the README's images share: a page of HTML written out as SVG, and the fonts inside each file.
const fs = require("fs");
const path = require("path");

const fonts = path.resolve(__dirname, "../../internal/client/web/fonts");

// Runs in the page: turns the scene into SVG markup. Every box with a background or a border
// becomes a rect or path, every line of text a <text> with the position of each character, the
// grid a pattern, and inline SVG icons are copied with the look the page's styles give them.
//
// Returns the scene in pieces, in the order they are painted: { name, svg, ... }. What belongs to an
// element with data-part gets that name and its other data attributes; anything else has no name.
// The spots are the boxes marked with data-q, and the names the boxes of the real names (class rn),
// both in the picture's own units.
function exportScene(prefix) {
  const num = (v) => Math.round(v * 100) / 100;
  const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const visible = (col) => col && col !== "transparent" && !/rgba\([^)]*,\s*0\)$/.test(col);
  const pieces = [], spots = {}, names = [];
  let owner = null; // the data-part element being drawn, or null
  let at = [0, 0, 1]; // where the block being drawn lies in the picture: x, y, scale
  const parts = {
    push(svg) {
      const last = pieces[pieces.length - 1];
      if (owner && last && last.owner === owner) { last.svg += "\n" + svg; return; }
      const piece = { svg, at, owner };
      if (owner) {
        const d = owner.el.dataset, ms = (k) => (d[k] === undefined ? undefined : +d[k]);
        // A part that goes on after another part inside it becomes a second piece.
        Object.assign(piece, { name: d.part + (owner.count++ ? "#" + owner.count : ""), wait: ms("in") || 0, stay: ms("for"),
          still: "still" in d, draw: ms("draw"), run: ms("run"), opacity: +getComputedStyle(owner.el).opacity });
      }
      pieces.push(piece);
    },
  };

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
  let base = root.getBoundingClientRect();
  const X = (v) => v - base.left, Y = (v) => v - base.top;
  const place = (b) => ({ x: at[0] + X(b.left) * at[2], y: at[1] + Y(b.top) * at[2], w: b.width * at[2], h: b.height * at[2] });

  // Styles from a class do not travel with a copied icon, so its shapes get them as attributes.
  const copyLook = (from, to) => {
    const cs = getComputedStyle(from);
    if (from instanceof SVGGeometryElement) {
      to.setAttribute("fill", cs.fill);
      if (cs.stroke !== "none") {
        to.setAttribute("stroke", cs.stroke);
        to.setAttribute("stroke-width", parseFloat(cs.strokeWidth));
        to.setAttribute("stroke-linecap", cs.strokeLinecap);
        to.setAttribute("stroke-linejoin", cs.strokeLinejoin);
        if (cs.strokeDasharray !== "none") to.setAttribute("stroke-dasharray", cs.strokeDasharray.replace(/px/g, ""));
      }
    }
    to.removeAttribute("class");
    to.removeAttribute("style");
    [...from.children].forEach((c, i) => copyLook(c, to.children[i]));
  };

  const walk = (el) => {
    const before = [owner, at, base];
    if (el.dataset.at) { at = el.dataset.at.split(" ").map(Number); base = el.getBoundingClientRect(); }
    if (el.dataset.part) owner = { el, count: 0 };
    if (el.dataset.q) spots[el.dataset.q] = place(el.getBoundingClientRect());
    if (el.classList.contains("rn")) names.push({ text: el.textContent, ...place(el.getBoundingClientRect()) });
    draw(el);
    [owner, at, base] = before;
  };

  const draw = (el) => {
    const cs = getComputedStyle(el);
    const b = el.getBoundingClientRect();
    const x = X(b.left), y = Y(b.top), w = b.width, h = b.height;

    if (el instanceof SVGSVGElement) {
      const svg = el.cloneNode(true);
      svg.setAttribute("x", num(x));
      svg.setAttribute("y", num(y));
      svg.removeAttribute("aria-hidden");
      if (el.closest("[data-at]")) {
        for (const a of [...svg.attributes]) if (a.name.startsWith("data-")) svg.removeAttribute(a.name);
        copyLook(el, svg);
        if (cs.overflow === "visible") svg.setAttribute("overflow", "visible");
      }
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
  document.querySelectorAll("#scene > div").forEach(walk);
  return { pieces: pieces.map(({ owner: _, ...piece }) => piece), spots, names };
}

const font = (family, weight, file) =>
  `@font-face{font-family:'${family}';font-weight:${weight};src:url(data:font/woff2;base64,` +
  fs.readFileSync(path.join(fonts, file)).toString("base64") + ") format('woff2')}";

const FONTS = [
  "/* IBM Plex, under the SIL Open Font License 1.1: internal/client/web/fonts/OFL.txt */",
  font("IBM Plex Sans", 400, "ibm-plex-sans-latin-400-normal.woff2"),
  font("IBM Plex Sans", 500, "ibm-plex-sans-latin-500-normal.woff2"),
  font("IBM Plex Sans", 600, "ibm-plex-sans-latin-600-normal.woff2"),
  font("IBM Plex Mono", 400, "ibm-plex-mono-latin-400-normal.woff2"),
];

module.exports = { exportScene, font, FONTS };
