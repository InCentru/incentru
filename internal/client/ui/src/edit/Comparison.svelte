<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { tidy } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { t } from "../lib/i18n";
  import type { OwnTaskExamples, OwnTaskFile } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Shown from "../parts/Shown.svelte";

  /** Read just through this comparison. Rows pasted here stay out of the task and its undo history. */
  let { e, step }: { e: Editing; step: string } = $props();

  const given = $derived((e.task.tables || []).filter((x) => !x.from));
  let rows = $state<Record<string, string>>({});
  let request = $state.raw<{ task: OwnTaskFile; result?: OwnTaskExamples; error?: string }>();

  async function compare() {
    const task = e.task;
    const tables = Object.fromEntries(given.map((x) => [x.key, rows[x.key]]));
    const mine = (request = { task });
    // Only the last one asked for shows.
    const show = (got: { result?: OwnTaskExamples; error?: string }) => request === mine && (request = { task, ...got });
    try {
      show({ result: await post<OwnTaskExamples>("/api/own-tasks/examples", { task: tidy(task), compare: step, tables }) });
    } catch (error) {
      show({ error: (error as Error).message });
    }
  }
</script>

<details class="fold" ontoggle={(ev) => {
  if (!ev.currentTarget.open) request = undefined;
  else if (!given.length) compare();
}}>
  <summary>{t("Preview comparison")}</summary>
  <div class="preview">
    {#if given.length}
      <p class="quiet">{t("Paste rows with column names for this preview. The task won’t save them.")}</p>
      {#each given as table (table.key)}
        <label>{table.label}
          <textarea class="in" rows="3" spellcheck="false" autocomplete="off" placeholder={table.columns.map((c) => c.label).join(",")} bind:value={rows[table.key]} oninput={() => (request = undefined)}></textarea>
        </label>
      {/each}
    {/if}
    <div><Button size="small" onclick={compare}>{request?.task === e.task ? t("Compare again") : t("Compare two lists")}</Button></div>
    {#if request?.task === e.task}
      {@const result = request.result}
      {#if request.error}
        <p class="problem" role="status">{request.error}</p>
      {:else if !result}
        <p role="status">{t("Reading…")}</p>
      {:else if result.comparison}
        <Shown shown={result.comparison} named={false} compact />
      {:else}
        <p class="problem" role="status">{result.unread?.[step] || result.note || Object.values(result.unread || {})[0] || t("Finish the steps before this one to see what it comes to.")}</p>
      {/if}
    {/if}
  </div>
</details>

<style>
  details{margin-left:34px}
  .preview,label{display:flex;flex-direction:column;gap:8px;min-width:0}
  .preview{padding:8px 0}
</style>
