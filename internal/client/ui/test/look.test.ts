// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { globSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";

const parts = globSync("src/**/*.svelte").map((name) => ({ name, text: readFileSync(name, "utf8") }));
const css = readFileSync("src/app.css", "utf8");

test("colours come from app.css alone, so that both themes have each of them", () => {
  const fixed = parts.flatMap(({ name, text }) => {
    const style = text.split("<style>")[1] || "";
    return (style.match(/#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch)\([^)]*\)/gi) || []).map((colour) => `${name}: ${colour}`);
  });
  expect(fixed).toEqual([]);
});

test("every variable a style uses is defined", () => {
  const all = css + parts.map((p) => p.text).join("\n");
  const defined = new Set([...all.matchAll(/(?:style:)?(--[a-z0-9-]+)\s*[:=]/g)].map((m) => m[1]));
  const unknown = [...all.matchAll(/var\((--[a-z0-9-]+)\)/g)].map((m) => m[1]).filter((v) => !defined.has(v));
  expect([...new Set(unknown)]).toEqual([]);
});

test("a theme chosen on the page has every colour of the one the computer asks for", () => {
  const colours = (rule: string) => css.slice(css.indexOf("{", css.indexOf(rule)) + 1).split("}")[0]!.replace(/\s+/g, "");
  expect(colours(':root[data-theme="light"]')).toBe(colours(':root:not([data-theme="dark"])'));
});
