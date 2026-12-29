<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { setPaused, toast } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import Strip from "./Strip.svelte";
  let busy = $state(false);
  async function resume() {
    busy = true;
    try {
      await setPaused(false);
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = false;
  }
</script>

<Strip role="status">
  <strong>{t("AI access is paused.")}</strong> {t("Your AI tool can't use your systems.")}
  {#snippet buttons()}<Button size="small" disabled={busy} onclick={resume}>{t("Resume")}</Button>{/snippet}
</Strip>
