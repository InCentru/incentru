<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import type { TaskShown } from "../lib/types";
  import { local } from "../lib/when";
  import Facts from "./Facts.svelte";
  import Shown from "./Shown.svelte";

  /**
   * What a step found: one value, or a table, with the lists it holds under it. Dates are written
   * the way the person's language writes them, and a row's first words lead to its own page.
   */
  let { shown, named = true, compact = false }: {
    shown: TaskShown;
    /** Shows what it is called; leave it out where the page's title says the same. */
    named?: boolean;
    compact?: boolean;
  } = $props();
  /** A thing's own fields: each row is a name and its value, under no heading. */
  const fields = $derived(!!shown.columns?.length && shown.columns.every((c) => !c));
  const first = (row: string[]) => row.findIndex((c) => c);
</script>

<div class="shown">
  {#if named && !(compact && shown.columns?.[0] === shown.label)}<h3>{shown.label}</h3>{/if}
  {#each shown.says || [] as line, i (i)}<p class="value">{line}</p>{/each}
  {#if shown.columns?.length}
    {#if compact && !fields && shown.rows?.length === 1 && !shown.more && !shown.cut}
      {@const row = shown.rows[0]}
      <Facts facts={shown.columns.map((label, i) => ({ label, value: local(row[i] || "") }))} />
    {:else if shown.rows?.length}
      <div class="scroll">
        <table class={["t", "small", fields ? "fields" : "stack"]}>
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
    {:else if !shown.says?.length && !shown.parts?.length}
      <p class="quiet">{t("Nothing found.")}</p>
    {/if}
    {#if shown.cut && shown.rows?.length}<p class="quiet">{tn(shown.rows.length, "Showing the first {n}.", "Showing the first {n}.")}</p>
    {:else if shown.more}<p class="quiet">{tn(shown.more, "And {n} more.", "And {n} more.")}</p>{/if}
  {:else if shown.value || (!shown.parts?.length && !shown.says?.length)}
    <p class="value">{shown.value ? local(shown.value) : t("Nothing found.")}</p>
  {/if}
  {#each shown.parts || [] as part, i (i)}<Shown shown={part} {compact} />{/each}
</div>

<style>
  .shown{display:flex;flex-direction:column;gap:8px}
  .shown :global(.shown){margin-top:8px}
  .value{white-space:pre-wrap;overflow-wrap:anywhere}
  .fields th{width:34%;color:var(--t2)}
  @media (max-width:640px){
    .stack td.none{display:none}
  }
</style>
