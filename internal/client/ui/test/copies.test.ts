// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { fromBase64, splitStandIns, toBase64 } from "../src/lib/copies";

describe("copies", () => {
  it("splits a text at its stand-ins", () => {
    expect(splitStandIns("Hi [name 1], call [Phone 2]. [left out]")).toEqual([
      { text: "Hi ", standIn: false },
      { text: "[name 1]", standIn: true },
      { text: ", call ", standIn: false },
      { text: "[Phone 2]", standIn: true },
      { text: ". ", standIn: false },
      { text: "[left out]", standIn: true },
    ]);
  });
  it("writes and reads base64", () => {
    const bytes = new Uint8Array([0, 255, 37, 80, 68, 70]);
    expect(toBase64(bytes)).toBe("AP8lUERG");
    expect(Array.from(fromBase64("AP8lUERG"))).toEqual(Array.from(bytes));
  });
});
