<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  /** Opens the account or thing in its own system, when the system says where it is. */
  let { url, system }: { url?: string; system: string } = $props();
</script>

{#if url}<a href={url} target="_blank" rel="noreferrer">{t("Open in {system}", { system })}</a>{/if}

<style>
  a{align-self:flex-start;display:inline-flex;align-items:center;min-height:44px;padding:6px 18px;border:1px solid var(--border-strong);border-radius:10px;font-size:15px;font-weight:500;text-decoration:none;overflow-wrap:anywhere}
  a:hover{background:var(--surface-2)}
</style>
