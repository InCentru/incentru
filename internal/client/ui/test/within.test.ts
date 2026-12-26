// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { afterEach, expect, test, vi } from "vitest";
import type { FindItem, TaskInput } from "../src/lib/types";
import { placed, samePlace } from "../src/lib/within";
import { matched, SAME } from "../src/places/lists";

const inputs = [
  { key: "repository", label: "Repository", type: "other", pick: "other", required: true },
  { key: "issue", label: "Issue", type: "issue", pick: "issue", required: true, within: "repository" },
] as TaskInput[];
const thing = (kind: string, id: string, title: string): FindItem => ({ kind, id, title, system: "hub" });
const website = thing("other", "r1", "example/website");
const shop = thing("other", "r2", "example/shop");
const link = thing("issue", "i1", "Broken link");
const lost = thing("issue", "i4", "Lost");

afterEach(() => vi.unstubAllGlobals());

/** form is a form with values, whose node knows where the link is but not where the lost issue is. */
function form(values: Record<string, unknown>) {
  const fetched = vi.fn(async (_url: string, init?: RequestInit) => {
    const value = JSON.parse(String(init?.body)).value.id === "i1" ? website : null;
    return new Response(JSON.stringify({ value }), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  vi.stubGlobal("fetch", fetched);
  return { values, fetched, places: placed(() => "action:hub:comment", () => inputs, { get: (k) => values[k], set: (k, v) => (values[k] = v) }) };
}

test("picking an issue fills in its repository", async () => {
  const f = form({ issue: link });
  await f.places.changed("issue");
  expect(f.values.repository).toEqual(website);
  expect(f.fetched.mock.calls[0][0]).toContain("/api/tasks/action%3Ahub%3Acomment/within");
});

test("what the form opened with brings its repository", async () => {
  const f = form({ issue: link });
  await f.places.start();
  expect(f.values.repository).toEqual(website);
});

test("another repository takes out the issue, the same one keeps it", async () => {
  const f = form({ issue: link });
  await f.places.changed("issue");
  f.values.repository = { ...website };
  await f.places.changed("repository");
  expect(f.values.issue).toEqual(link);
  f.values.repository = shop;
  await f.places.changed("repository");
  expect(f.values.issue).toBeUndefined();
});

test("an issue whose repository is not known goes when another is chosen", async () => {
  const f = form({ issue: lost, repository: website });
  await f.places.changed("issue");
  expect(f.values.repository).toEqual(website);
  f.values.repository = shop;
  await f.places.changed("repository");
  expect(f.values.issue).toBeUndefined();
});

test("a typed number stays when the repository changes", async () => {
  const f = form({ issue: "12", repository: shop });
  await f.places.changed("repository");
  expect(f.values.issue).toBe("12");
  expect(f.fetched).not.toHaveBeenCalled();
});

test("a place typed in other capitals is the same place", () => {
  expect(samePlace(website, "Example/Website")).toBe(true);
  expect(samePlace(website, shop)).toBe(false);
});

test("a list needs no repository when a column says which issue it is", () => {
  expect(matched(inputs, { issue: "=Issue", repository: SAME }, {})).toBe(true);
  expect(matched(inputs, { issue: SAME, repository: "=Repo" }, {})).toBe(false);
});
