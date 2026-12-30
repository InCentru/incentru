// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { holdScript } from "./draft";
import { giveFile, isList } from "./given.svelte";
import { t } from "./i18n";
import { isScript, source } from "./script";
import { app, toast } from "./store.svelte";
import { mayOpen } from "./target.svelte";

// The pages that ask for a list of their own: one dropped beside its place is not given to AI tools.
const OWN_LISTS = new Set(["tasks", "routines", "by-hand", "beside", "copy", "add-sites"]);

/** startFrom starts from a script dropped on the app, and lets AI tools work with a list. */
export async function startFrom(file: File): Promise<void> {
  if (isList(file.name) && mayOpen("ai-tools") && !OWN_LISTS.has(app.route.name)) {
    try {
      await giveFile(file);
      location.hash = "#ai-tools";
      toast(t("Your AI can work with {name} now", { name: file.name }));
    } catch (e) {
      toast((e as Error).message, true);
    }
    return;
  }
  if (!isScript(file.name) || !mayOpen("script")) return;
  if (file.size > 131072) return toast(t("Choose a script no larger than 128 KB."));
  holdScript(source(file.name, new Uint8Array(await file.arrayBuffer())), "");
  location.hash = "#script";
}
