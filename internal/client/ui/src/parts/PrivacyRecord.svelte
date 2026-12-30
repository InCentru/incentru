<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import Value from "./PrivacyValue.svelte";

  let { example, masked }: { example: Record<string, unknown>; masked: Record<string, unknown> } = $props();
  const text = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v));
</script>

<div class="rows" role="table" aria-label={t("Field, value on this computer, value the AI gets")}>
  <div class="row head" role="row">
    <span role="columnheader">{t("Field")}</span><span role="columnheader">{t("Stays on this computer")}</span><span role="columnheader">{t("Your AI gets")}</span>
  </div>
  {#each Object.entries(example || {}) as [field, src] (field)}
    <div class="row" role="row">
      <span class="mono" role="cell">{field}</span>
      <span class="mono quiet" role="cell">{text(src)}</span>
      <span role="cell"><Value out={(masked || {})[field]} /></span>
    </div>
  {/each}
</div>

<style>
  .row{display:grid;grid-template-columns:minmax(80px,1fr) minmax(0,2.6fr);gap:0 10px;padding:7px 0;border-bottom:1px solid var(--ln);overflow-wrap:anywhere;animation:ic-in var(--in) var(--ease) both}
  .row > :first-child{grid-row:span 2;color:var(--t2)}
  .head{color:var(--t3);font-size:var(--f-2)}
  .row:not(.head) > :last-child{color:var(--acl)}
</style>
