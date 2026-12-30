// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { parse, parseText, paths, write, writeText } from "../src/lib/formula";

test.each([
  "plain(lower(first(item.first, 1) + item.last))",
  "'uid=' + item.login + ',ou=people'",
  "{'cn': ask.name, 'member': [ask.a, 'b']}",
  "item['odd-name'] + ' ' + steps.s1.count",
  "date(today, '%d.%m.%Y')",
  "['person', 'top']",
  "upper(trim(item.code))",
])("%s is read as pieces and written the same", (text) => {
  const n = parse(text);
  expect(JSON.stringify(n)).not.toContain('"other"');
  expect(write(n)).toBe(text);
});

test.each([
  "item.a == '' ? 'none' : item.a",
  "ask.members.split(';').map(m, 'uid=' + m)",
  "size(item.name) > 3",
  "1 + 2",
  "lower('ABC')",
  "(item.a",
])("%s has no pieces, and stays as it is", (text) => {
  expect(write(parse(text))).toBe(text);
  expect(JSON.stringify(parse(text))).toContain('"other"');
});

test("a part without pieces stays beside those that have them", () => {
  const n = parse("'a' + (item.x == '' ? 'b' : 'c') + item.y");
  expect(n.is === "join" && n.parts.map((p) => p.is)).toEqual(["words", "other", "value"]);
  expect(write(n)).toBe("'a' + (item.x == '' ? 'b' : 'c') + item.y");
});

test("a text with values in braces", () => {
  const n = parseText("(mail={ask.email}) {{x}}")!;
  expect(writeText(n)).toBe("(mail={ask.email}) {{x}}");
  expect(write(n)).toBe("'(mail=' + ask.email + ') {x}'");
  expect(parseText("{ask.email")).toBeUndefined();
  expect(writeText(parse("lower(item.a)"))).toBeUndefined();
});

test("the values a formula reads", () => {
  expect(paths({ formula: "item['a'] + ask.b + 'item.no' + string(steps.s1.count) + x.item.y" })).toEqual(["item.a", "ask.b", "steps.s1.count"]);
  expect(paths({ text: "{item.a} item.b {today}" })).toEqual(["item.a", "today"]);
});
