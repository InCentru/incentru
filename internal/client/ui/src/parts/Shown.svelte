<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import type { TaskShown } from "../lib/types";

  /** What a step found: one value, or a table. */
  let { shown }: { shown: TaskShown } = $props();
</script>

<div class="shown">
  <h3>{shown.label}</h3>
  {#if shown.columns?.length}
    <div class="scroll">
      <table>
        <thead><tr>{#each shown.columns as c, i (i)}<th scope="col">{c}</th>{/each}</tr></thead>
        <tbody>
          {#each shown.rows || [] as row, r (r)}<tr>{#each row as cell, i (i)}<td>{cell}</td>{/each}</tr>{/each}
        </tbody>
      </table>
    </div>
    {#if !shown.rows?.length}<p class="quiet">{t("Nothing found.")}</p>{/if}
    {#if shown.cut && shown.rows?.length}<p class="quiet">{tn(shown.rows.length, "Showing the first {n}.", "Showing the first {n}.")}</p>
    {:else if shown.more}<p class="quiet">{tn(shown.more, "And {n} more.", "And {n} more.")}</p>{/if}
  {:else}
    <p class="value">{shown.value || t("Nothing found.")}</p>
  {/if}
</div>

<style>
  .shown{display:flex;flex-direction:column;gap:10px}
  h3{font-size:16px;font-weight:600}
  .value{white-space:pre-wrap;overflow-wrap:anywhere}
  .scroll{overflow-x:auto;border:1px solid var(--border);border-radius:12px}
  table{width:100%;border-collapse:collapse;font-size:15px}
  th,td{padding:10px 14px;text-align:left;vertical-align:top;border-top:1px solid var(--border);overflow-wrap:anywhere}
  th{border-top:0;color:var(--text-2);font-weight:500;background:var(--surface-2)}
</style>
