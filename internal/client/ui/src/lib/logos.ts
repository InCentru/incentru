// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A system's logo comes from its connector, which anyone may write, so it is only ever used as a
// picture: fetched with the session and drawn as a mask in the text colour. A picture runs no
// script and loads nothing else, and the mask makes the logo follow the theme.

import { getSession } from "./session";
import { routed } from "./target.svelte";

const logos = new Map<string, Promise<string | null>>();

/** logo is an address of the picture that a mask can use, or null when there is none to show. */
export function logo(path: string): Promise<string | null> {
  const url = routed(path);
  let got = logos.get(url);
  if (!got) {
    got = fetch(url, { headers: { Authorization: "Bearer " + getSession() } })
      .then((res) => (res.ok ? res.text() : null))
      // Text in a picture can't use the app's font, so a logo drawn with text shows as letters.
      .then((svg) => (svg && !/<text[\s>]/.test(svg) ? URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" })) : null))
      .catch(() => null);
    logos.set(url, got);
  }
  return got;
}
