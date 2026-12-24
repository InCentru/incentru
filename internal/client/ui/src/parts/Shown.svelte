<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import type { TaskShown } from "../lib/types";
  import { local } from "../lib/when";
  import Shown from "./Shown.svelte";

  /**
   * What a step found: one value, or a table, with the lists it holds under it. Dates are written
   * the way the person's language writes them, and a row's first words lead to its own page.
   */
  let { shown, named = true }: {
    shown: TaskShown;
    /** Shows what it is called; leave it out where the page's title says the same. */
    named?: boolean;
  } = $props();
  /** A thing's own fields: each row is a name and its value, under no heading. */
  const fields = $derived(!!shown.columns?.length && shown.columns.every((c) => !c));
  const first = (row: string[]) => row.findIndex((c) => c);
</script>

<div class="shown">
  {#if named}<h3>{shown.label}</h3>{/if}
  {#if shown.columns?.length}
    {#if shown.rows?.length}
      <div class="scroll">
        <table class:fields>
          {#if !fields}<thead><tr>{#each shown.columns as c, i (i)}<th scope="col">{c}</th>{/each}</tr></thead>{/if}
          <tbody>
            {#each shown.rows as row, r (r)}
              <tr>
                {#each row as cell, i (i)}
                  {#if fields && i === 0}<th scope="row">{cell}</th>{:else}
                  <td data-label={shown.columns[i]} class:none={!cell}>
                    {#if shown.links?.[r] && i === first(row)}<a href={"#" + shown.links[r]}>{local(cell)}</a>{:else}<span>{local(cell)}</span>{/if}
                  </td>
                  {/if}
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <p class="quiet">{t("Nothing found.")}</p>
    {/if}
    {#if shown.cut && shown.rows?.length}<p class="quiet">{tn(shown.rows.length, "Showing the first {n}.", "Showing the first {n}.")}</p>
    {:else if shown.more}<p class="quiet">{tn(shown.more, "And {n} more.", "And {n} more.")}</p>{/if}
  {:else if shown.value || !shown.parts?.length}
    <p class="value">{shown.value ? local(shown.value) : t("Nothing found.")}</p>
  {/if}
  {#each shown.parts || [] as part, i (i)}<Shown shown={part} />{/each}
</div>

<style>
  .shown{display:flex;flex-direction:column;gap:10px}
  .shown :global(.shown){margin-top:10px}
  h3{font-size:16px;font-weight:600}
  .value{white-space:pre-wrap;overflow-wrap:anywhere}
  .scroll{overflow-x:auto;border:1px solid var(--border);border-radius:12px}
  table{width:100%;border-collapse:collapse;font-size:15px}
  th,td{padding:10px 14px;text-align:left;vertical-align:top;border-top:1px solid var(--border);overflow-wrap:break-word}
  th{border-top:0;color:var(--text-2);font-weight:500;background:var(--surface-2)}
  tr:first-child td{border-top:0}
  thead + tbody tr:first-child td{border-top:1px solid var(--border)}
  .fields th{width:34%;border-top:1px solid var(--border);background:none}
  .fields tr:first-child th{border-top:0}
  a{color:var(--text);text-underline-offset:3px}
  @media (max-width:640px){
    .scroll{overflow:visible}
    thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
    tr{display:block;padding:8px 0;border-top:1px solid var(--border)}
    tbody tr:first-child{border-top:0}
    thead + tbody tr:first-child td{border-top:0}
    .fields tr{display:grid;grid-template-columns:minmax(80px,38%) minmax(0,1fr);padding:0}
    .fields th,.fields td{width:auto;display:block;padding:10px 14px}
    .fields td::before{content:none}
    table:not(.fields) td{display:grid;grid-template-columns:minmax(80px,30%) minmax(0,1fr);gap:12px;padding:4px 14px;border-top:0;overflow-wrap:anywhere}
    table:not(.fields) td::before{content:attr(data-label);color:var(--text-2)}
    table:not(.fields) td.none{display:none}
  }
</style>
