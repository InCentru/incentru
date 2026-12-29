// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { post } from "./api";
import { t } from "./i18n";
import { answers, toast } from "./store.svelte";
import { lookForUpdates } from "./updateall.svelte";

/** updateIntegration installs the version on offer of an integration, and says so. */
export async function updateIntegration(key: string, name: string): Promise<void> {
  const r = await post<{ version: string }>("/api/integrations/install", { key, version: "" });
  void lookForUpdates();
  const done = t("{name} is updated to {version}.", { name, version: r.version });
  toast(answers().overview?.ai_connected ? `${done} ${t("AI tools that are open see the change after they restart.")}` : done);
}
