// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { figureLine } from "../src/lib/report";

const t = (text: string, args?: Record<string, string | number>) => text.replace(/\{(\w+)\}/g, (_, k) => String(args?.[k] ?? ""));

describe("figureLine", () => {
  it("says what a figure was and how it moved", () => {
    expect(figureLine({ label: "Orders", value: "12", was: "9", change: "+3 (+33%)" }, t)).toBe("was 9 · +3 (+33%)");
    expect(figureLine({ label: "Up", value: "99.9%", was: "n/a" }, t)).toBe("was n/a");
    expect(figureLine({ label: "Orders", value: "12" }, t)).toBe("");
  });
});
