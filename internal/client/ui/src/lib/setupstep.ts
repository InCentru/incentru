// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A setup step is plain text. The web addresses in it are shown as links, and what a person pastes
// elsewhere, which ends the step after a colon, is shown with a button that copies it.

export type Part = { k: "text" | "link" | "copy"; text: string };

const ADDRESS = /https:\/\/[^\s<]*[^\s<.,:;!?"'’”)\]]/g;
// A command has an option, such as "curl -o file", and no full stop at its end.
const COMMAND = /^[a-z][\w./-]*\s(?:.*\s)?--?[A-Za-z].*[^.\s]$/;
// Addresses joined by commas, such as a list of scopes, are one value and no page.
const LIST = /^https:\/\/[^\s,]+(?:,https:\/\/[^\s,]+)+$/;

/** parts splits a step into its words, its links and the command or list it ends with. */
export function parts(step: string): Part[] {
  const text = step.trim();
  for (const m of text.matchAll(/:\s+/g)) {
    const at = m.index + m[0].length;
    const rest = text.slice(at);
    if (COMMAND.test(rest) || LIST.test(rest)) return [...links(text.slice(0, at).trimEnd()), { k: "copy", text: rest }];
  }
  return links(text);
}

function links(text: string): Part[] {
  const out: Part[] = [];
  let last = 0;
  for (const m of text.matchAll(ADDRESS)) {
    if (m.index > last) out.push({ k: "text", text: text.slice(last, m.index) });
    out.push({ k: "link", text: m[0] });
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push({ k: "text", text: text.slice(last) });
  return out;
}
