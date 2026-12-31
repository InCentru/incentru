<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  /** The technical text behind a problem said in plain words, folded. */
  let { detail }: { detail?: string } = $props();
</script>

{#if detail}
  <details class="fold">
    <summary>{t("Details")}</summary>
    <p class="mono">{detail}</p>
  </details>
{/if}

<style>
  .mono{margin-top:4px;color:var(--t2);white-space:pre-wrap;overflow-wrap:anywhere}
</style>
