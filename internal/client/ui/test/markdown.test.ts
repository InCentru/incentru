// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { markdown } from "../src/lib/markdown";

test("headings, paragraphs and emphasis", () => {
  const b = markdown("# Title\n\nSome **bold** and `code`.");
  expect(b[0]).toEqual({ k: "h", level: 1, kids: [{ k: "text", text: "Title" }] });
  expect(b[1]).toMatchObject({ k: "p" });
  const p = b[1] as { kids: { k: string }[] };
  expect(p.kids.map((x) => x.k)).toEqual(["text", "strong", "text", "code", "text"]);
});

test("lists, tasks and tables", () => {
  const b = markdown("- one\n- [x] two\n\n| a | b |\n|---|--:|\n| 1 | 2 |");
  expect(b[0]).toMatchObject({ k: "list", ordered: false });
  const l = b[0] as { items: { checked?: boolean }[] };
  expect(l.items[1]!.checked).toBe(true);
  expect(b[1]).toMatchObject({ k: "table", align: ["", "right"] });
});

test("code fences keep their text, and only web and mail links stay links", () => {
  const b = markdown("```js\nlet a = 1;\n```\n\n[ok](https://example.org) [bad](javascript:alert(1))");
  expect(b[0]).toEqual({ k: "code", lang: "js", text: "let a = 1;" });
  const p = b[1] as { kids: { k: string }[] };
  expect(p.kids.filter((x) => x.k === "link")).toHaveLength(1);
});
