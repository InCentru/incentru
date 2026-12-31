// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// What look.mjs asks of a page. These functions run in the page itself.

/** layout lists what doesn't fit: text outside the window, a page wider than it, text cut off. With touch, also controls too small for a finger. */
export function layout(touch) {
  const out = new Set();
  const say = (e) => (e.getAttribute("aria-label") || e.textContent || e.id || e.tagName).trim().replace(/\s+/g, " ").slice(0, 40);
  const drawn = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: false });
  // Sideways, only what is made to scroll may be wider than its place: tables, tabs and code.
  const scrolls = (e) => e.closest(".scroll,.tabs,pre,textarea");
  const W = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > W + 1) out.add(`the page is ${document.documentElement.scrollWidth} wide in a window of ${W}`);
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const e = walk.currentNode.parentElement;
    if (!walk.currentNode.textContent.trim() || !drawn(e) || scrolls(e) || e.closest(".v")) continue;
    const range = document.createRange();
    range.selectNodeContents(walk.currentNode);
    const b = range.getBoundingClientRect();
    if (b.width > 2 && (b.right > W + 1 || b.left < -1)) out.add(`outside the window: "${say(e)}" ${Math.round(b.left)} to ${Math.round(b.right)}`);
    const s = getComputedStyle(e);
    if (/hidden|clip/.test(s.overflowX) && s.textOverflow !== "ellipsis" && e.clientWidth > 2 && e.scrollWidth > e.clientWidth + 1) out.add(`cut off: "${say(e)}"`);
  }
  for (const e of document.querySelectorAll("button,input,select,textarea,summary,a.button,[role=menuitem]")) {
    if (!drawn(e) || e.type === "file" || e.type === "hidden") continue;
    if (!say(e)) out.add("a control without a name");
    // A field in its label is as large as the label: a press there lands in it.
    const label = e.closest("label");
    const box = label && label.offsetHeight > e.offsetHeight ? label : e;
    const b = box.getBoundingClientRect();
    const least = touch ? 44 : 16;
    if (b.height && b.height < least - 0.5) out.add(`small: "${say(e)}" ${Math.round(b.width)} by ${Math.round(b.height)}`);
    if (touch && /^(INPUT|SELECT|TEXTAREA)$/.test(e.tagName) && !/^(checkbox|radio)$/.test(e.type) && parseFloat(getComputedStyle(e).fontSize) < 16) out.add(`small text in a field: "${say(e)}"`);
  }
  return [...out];
}

/** contrast lists text that is too faint for its ground. */
export function contrast() {
  const out = new Set();
  const canvas = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  const rgba = (c) => {
    canvas.clearRect(0, 0, 1, 1);
    canvas.fillStyle = c;
    canvas.fillRect(0, 0, 1, 1);
    const d = canvas.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  const over = (a, b) => [0, 1, 2].map((i) => a[i] * a[3] + b[i] * (1 - a[3])).concat(1);
  const light = (c) => {
    const [r, g, b] = c.map((v) => (v / 255 <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const ground = (e) => {
    const all = [];
    for (; e; e = e.parentElement) all.push(rgba(getComputedStyle(e).backgroundColor));
    return all.reverse().reduce((under, c) => over(c, under), rgba("Canvas"));
  };
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const e = walk.currentNode.parentElement;
    const text = walk.currentNode.textContent.trim();
    if (!text || !e.checkVisibility({ visibilityProperty: true }) || e.closest(":disabled,[aria-disabled=true],[aria-hidden=true]")) continue;
    let opacity = 1;
    for (let up = e; up; up = up.parentElement) opacity *= Number(getComputedStyle(up).opacity);
    const under = ground(e);
    const c = rgba(getComputedStyle(e).color);
    const [a, b] = [light(over([c[0], c[1], c[2], c[3] * opacity], under)), light(under)];
    const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    if (ratio < 4.5) out.add(`faint, ${ratio.toFixed(2)} to 1: "${text.slice(0, 40)}"`);
  }
  return [...out];
}

/** focused says what has the keyboard focus, and what is wrong with how it is shown. */
export async function focused() {
  await new Promise((ok) => requestAnimationFrame(ok));
  const e = document.activeElement;
  if (!e || e === document.body) return null;
  // Counted up, not read off the page: a list that closes takes its numbered buttons with it.
  e.dataset.reached ??= String((window.reached = (window.reached || 0) + 1));
  const s = getComputedStyle(e);
  const b = (e.type === "file" ? e.parentElement : e).getBoundingClientRect();
  const name = (e.getAttribute("aria-label") || e.textContent || e.id || e.tagName).trim().replace(/\s+/g, " ").slice(0, 40);
  const wrong = [];
  const ring = (x) => x && ((x.outlineStyle !== "none" && parseFloat(x.outlineWidth) > 0) || x.boxShadow !== "none");
  if (!ring(s) && !(e.parentElement && ring(getComputedStyle(e.parentElement)))) wrong.push("no focus ring");
  if (b.bottom < 1 || b.top > innerHeight - 1) wrong.push("out of sight");
  else if (!e.closest("header,nav,aside,[role=dialog]")) {
    const top = document.elementFromPoint(Math.max(1, b.left + Math.min(b.width / 2, 40)), Math.max(1, b.top + Math.min(b.height / 2, 12)));
    if (top?.closest("header.bar")) wrong.push("behind the bar");
  }
  return { at: e.dataset.reached, name, wrong };
}

/** missed names the controls the Tab key did not reach. Of a group of radio buttons it reaches one, and with a window open only what is in it. */
export function missed() {
  const out = [];
  const open = document.querySelector("dialog:modal");
  for (const e of document.querySelectorAll("a[href],button:enabled,input:enabled,select:enabled,textarea:enabled,summary,[tabindex='0']")) {
    if (open && !open.contains(e)) continue;
    if (!e.dataset.there || e.dataset.reached || e.tabIndex < 0 || e.type === "radio" || !e.checkVisibility({ visibilityProperty: true })) continue;
    out.push((e.getAttribute("aria-label") || e.textContent || e.id || e.tagName).trim().replace(/\s+/g, " ").slice(0, 40));
  }
  return out;
}
