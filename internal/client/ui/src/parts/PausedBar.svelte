<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { setPaused, toast } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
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

<div class="paused" role="status">
  <Dot state="warn" size={12} />
  <p><strong>{t("AI access is paused.")}</strong> {t("Your AI tool can't use your systems.")}</p>
  <Button disabled={busy} onclick={resume}>{t("Resume")}</Button>
</div>

<style>
  .paused{display:flex;flex-wrap:wrap;align-items:center;gap:12px 16px;padding:12px 12px 12px 20px;border:1px solid var(--warn);border-radius:14px;background:var(--surface)}
  p{flex:1 1 220px}
  strong{font-weight:600}
</style>
