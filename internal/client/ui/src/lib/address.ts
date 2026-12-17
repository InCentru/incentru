// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Web addresses as people type them.

const SCHEME = /^[a-z][a-z0-9+.-]*:\/\//i;

/** fullAddress puts the secure web scheme in front of an address typed without one. */
export function fullAddress(v: unknown): string {
  const s = String(v ?? "").trim();
  return s && !SCHEME.test(s) ? ["https:", s].join("//") : s;
}
