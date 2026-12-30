// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { holdScript } from "./draft";
import { t } from "./i18n";
import { isScript, source } from "./script";
import { toast } from "./store.svelte";

/** startFrom starts from a file dropped on the app, when its name is a script's. */
export async function startFrom(file: File): Promise<void> {
  if (!isScript(file.name)) return;
  if (file.size > 131072) return toast(t("Choose a script no larger than 128 KB."));
  holdScript(source(file.name, new Uint8Array(await file.arrayBuffer())), "");
  location.hash = "#script";
}
