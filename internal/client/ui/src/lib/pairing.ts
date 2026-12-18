// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Pairing codes and links, as a server's `incentru server pair` shows them.

/** CODE_LENGTH is how many letters and digits a pairing code has, without its dashes. */
export const CODE_LENGTH = 16;

/**
 * formatCode writes a code as it is typed in groups of four, such as ABCD-EFGH: capitals, with
 * anything but letters and digits left out. The server reads it in any case, with or without
 * dashes.
 */
export function formatCode(typed: string): string {
  const plain = typed.toUpperCase().replace(/[^0-9A-Z]/g, "").slice(0, CODE_LENGTH);
  return plain.match(/.{1,4}/g)?.join("-") || "";
}

/** codeComplete says a typed code has all its letters and digits. */
export const codeComplete = (typed: string): boolean => formatCode(typed).replace(/-/g, "").length === CODE_LENGTH;

/** PairLink is what a pairing link carries. */
export interface PairLink {
  address: string;
  code: string;
  /** The server's key, when the link has it. */
  key: string;
}

/** readPairLink reads a pasted incentru://pair link, or returns null when text is not one. */
export function readPairLink(text: string): PairLink | null {
  const m = /^incentru:\/\/pair\/?\?(.*)$/i.exec(text.trim());
  if (!m) return null;
  const q = new URLSearchParams(m[1]);
  const address = (q.get("address") || "").trim();
  if (!address) return null;
  return { address, code: formatCode(q.get("code") || ""), key: (q.get("key") || "").trim() };
}
