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
        <span role="columnheader">{t("Field")}</span><span role="columnheader">{t("Stays on this computer")}</span><span></span><span role="columnheader">{t("Your AI gets")}</span>
      </div>
      {#each Object.entries(example || {}) as [field, src] (field)}
        <div class="row" role="row">
          <span class="mono" role="cell">{field}</span>
          <span class="mono quiet" role="cell">{text(src)}</span>
          <span class="quiet" aria-hidden="true">→</span>
          <span role="cell"><Value out={(masked || {})[field]} /></span>
        </div>
      {/each}
    </div>

<style>
  .rows{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:12px}
  .row{display:grid;grid-template-columns:minmax(100px,1fr) minmax(140px,1.5fr) 24px minmax(160px,2fr);gap:12px;align-items:start;padding:12px 16px;overflow-wrap:anywhere}
  .row + .row{border-top:1px solid var(--border)}
  .head{color:var(--text-2);font-size:14px}
  .mono{font-family:var(--mono)}
  .quiet{color:var(--text-2);font-size:15px}
  @media (max-width:700px){.row{grid-template-columns:1fr}}
</style>
