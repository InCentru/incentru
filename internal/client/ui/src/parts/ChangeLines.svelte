<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { ChangeRow } from "../places/tasks";
  import ChangeFields from "./ChangeFields.svelte";
  import Dot from "./Dot.svelte";

  /** What a task will change, one line for each change, with its system beside it. */
  let { rows, label }: { rows: (ChangeRow & { all?: ChangeRow[] })[]; label?: string } = $props();
</script>

<ul aria-label={label}>
  {#each rows as r, i (i)}
    <li>
      <div class="what">
        <span class="does">{r.does}</span>
        {#if r.note}<span class="quiet">{r.note}</span>{/if}
        {#if r.undoHow}<span class="quiet">{r.undoHow}</span>{/if}
        {#if r.problem}<span class="problem"><Dot state="warn" />{r.problem}</span>{/if}
        {#if (r.all?.length || 0) > 1}
          <details>
            <summary>{t("Details")}</summary>
            <ul class="inner">
              {#each r.all || [] as x, n (n)}
                <li>
                  <div class="what">
                    <span>{x.does}</span>
                    {#if x.note}<span class="quiet">{x.note}</span>{/if}
                    {#if x.problem}<span class="problem"><Dot state="warn" />{x.problem}</span>{/if}
                    <ChangeFields rows={x.rows} inline />
                  </div>
                </li>
              {/each}
            </ul>
          </details>
        {:else}
          <ChangeFields rows={r.rows} />
        {/if}
      </div>
      <span class="sys">{r.system}</span>
    </li>
  {/each}
</ul>

<style>
  ul{display:flex;flex-direction:column;margin:0;padding:0;list-style:none}
  li{display:flex;align-items:baseline;justify-content:space-between;gap:4px 24px;padding:14px 0;border-top:1px solid var(--border)}
  li:first-child{border-top:0}
  .what{flex:1 1 auto;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  .does{font-size:16px;font-weight:500}
  .sys{flex:0 0 auto;max-width:40%;color:var(--text-2);font-size:14px;text-align:right;overflow-wrap:anywhere}
  .quiet{color:var(--text-2);font-size:14px}
  .problem{display:flex;align-items:center;gap:8px;color:var(--text-2);font-size:14px}
  summary{width:fit-content;min-height:44px;padding:11px 0;color:var(--text-2);font-size:14px;line-height:22px;cursor:pointer}
  .inner{padding-left:16px}
  .inner li{padding:8px 0}
  @media (max-width:640px){
    li{flex-direction:column;align-items:stretch}
    .what{display:contents}
    .what > :global(*){order:2}
    .what > .does{order:0}
    .sys{order:1;max-width:none;text-align:left}
  }
</style>
