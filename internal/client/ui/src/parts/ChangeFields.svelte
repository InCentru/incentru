<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { PreviewRow } from "../lib/types";
  import { split } from "../places/tasks";

  /**
   * The values of one change: those incentru read, now and after, and the others it sends under
   * Details. Use inline inside an existing disclosure.
   */
  let { rows, open = false, inline = false }: { rows?: PreviewRow[] | null; open?: boolean; inline?: boolean } = $props();
  const fields = $derived(split(rows));
</script>

{#each fields.read as r, i (i)}
  <p class="read"><span class="quiet">{r.field}:</span> {r.before || t("nothing")} <span aria-hidden="true">→</span><span class="unseen">{t("After")}</span> {r.after || t("nothing")}</p>
{/each}
{#if fields.sent.length}
  {#snippet values()}
    <dl>
      {#each fields.sent as r, i (i)}<div><dt>{r.field}</dt><dd>{r.after || t("nothing")}</dd></div>{/each}
    </dl>
  {/snippet}
  {#if inline}
    {@render values()}
  {:else}
    <details {open}>
      <summary>{t("Details")}</summary>
      {@render values()}
    </details>
  {/if}
{/if}

<style>
  .read{margin:0;font-size:15px;overflow-wrap:anywhere}
  .quiet,dt,summary{color:var(--text-2)}
  .unseen{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
  summary{width:fit-content;min-height:44px;padding:11px 0;font-size:14px;line-height:22px;cursor:pointer}
  dl{display:flex;flex-direction:column;gap:6px;margin:0;padding-bottom:6px;font-size:14px}
  dl div{display:grid;grid-template-columns:min(40%,180px) minmax(0,1fr);gap:12px}
  dt,dd{margin:0;overflow-wrap:anywhere}
</style>
