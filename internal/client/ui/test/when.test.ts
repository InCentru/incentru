// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { when } from "../src/lib/when";

test("when says how long ago, then the date", () => {
  const now = new Date(2026, 11, 16, 10, 0);
  const at = (...d: [number, number, number, number, number]) => when(new Date(...d).toISOString(), now);
  expect(at(2026, 11, 16, 10, 0)).toBe("just now");
  expect(at(2026, 11, 16, 9, 56)).toBe("4 minutes ago");
  expect(at(2026, 11, 15, 23, 0)).toBe("11 hours ago");
  expect(at(2026, 11, 14, 23, 0)).toBe("2 days ago");
  expect(at(2026, 10, 2, 9, 0)).toBe("November 2");
  expect(at(2025, 10, 2, 9, 0)).toBe("November 2, 2025");
  expect(when(undefined, now)).toBe("");
});
