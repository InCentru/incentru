<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { readFile } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import type { TableDraft, TaskTable } from "../lib/types";
  import { column, give, samples } from "../places/lists";
  import { type From, type Rows, rowsOf, targets, textOf } from "../places/tables";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Wait from "./Wait.svelte";

  /** The rows a person gives for a table: a file or pasted, and which column is which. */
  let { task, table, rows = $bindable() }: { task: string; table: TaskTable; rows?: Rows } = $props();

  const LARGEST = 10 << 20;
  let error = $state("");
  let busy = $state(false);
  let pasting = $state(false);
  let text = $state("");
  const alone = $derived(table.columns.find((c) => c.key === rows?.draft.alone));

  async function take(name: string, from: From, sheet = "") {
    busy = true;
    error = "";
    try {
      rows = rowsOf(name, from, await post<TableDraft>("/api/tables/read", { task, table: table.key, ...from, sheet }));
      pasting = false;
      text = "";
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function choose(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = "";
    if (!file || busy) return;
    if (file.size > LARGEST) {
      error = t("The file is too large: at most 10 MB.");
      return;
    }
    if (/\.txt$/i.test(file.name)) await take(file.name, { text: textOf(new Uint8Array(await file.arrayBuffer())) });
    else await take(file.name, { name: file.name, data: await readFile(file) });
  }
  function remove() {
    rows = undefined;
    error = "";
  }
</script>

<fieldset>
  <legend>{table.label}</legend>
  {#if error}<ErrorBox text={error} />{/if}
  {#if !rows}<p class="quiet">{t("Columns: {columns}", { columns: table.columns.map((c) => c.label).join(", ") })}</p>{/if}
  <div class="buttons">
    <label class="pickfile">
      <input type="file" accept=".csv,.tsv,.txt,.xlsx,text/csv,text/plain,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={busy} />
      <span>{rows ? t("Choose another file") : t("Choose a file")}</span>
    </label>
    {#if rows}
      <Button kind="quiet" label={t("Remove the rows of {table}", { table: table.label })} disabled={busy} onclick={remove}>{t("Remove")}</Button>
      <span class="quiet">{[rows.name, tn(rows.draft.count, "{n} row", "{n} rows")].join(" · ")}</span>
    {:else if !pasting}
      <Button disabled={busy} onclick={() => (pasting = true)}>{t("Paste rows")}</Button>
    {/if}
  </div>
  <Wait on={busy} what={t("Reading the rows")} kinds={["file"]} />
  {#if pasting && !rows}
    <div class="field">
      <label for={"paste-" + table.key}>{t("Paste rows")}</label>
      <textarea class="in" id={"paste-" + table.key} rows="6" bind:value={text} spellcheck="false" autocomplete="off"></textarea>
      <span class="quiet">{t("Copy them from a spreadsheet with the names of the columns, or write one on each line.")}</span>
    </div>
    <div class="buttons">
      <Button disabled={busy || !text.trim()} onclick={() => take(t("Pasted rows"), { text })}>{t("Use these rows")}</Button>
      <Button kind="quiet" disabled={busy} onclick={() => { pasting = false; text = ""; error = ""; }}>{t("Cancel")}</Button>
    </div>
  {/if}
  {#if rows}
    {#if rows.draft.sheets?.length > 1}
      <div class="field">
        <label for={"sheet-" + table.key}>{t("Sheet")}</label>
        <select class="in" id={"sheet-" + table.key} value={rows.draft.sheet} disabled={busy} onchange={(e) => take(rows!.name, rows!.from, e.currentTarget.value)}>
          {#each rows.draft.sheets as s (s)}<option value={s}>{s}</option>{/each}
        </select>
      </div>
    {/if}
    {#if rows.draft.alone}
      <p class="quiet">{t("Each line is one {label}.", { label: alone?.label || rows.draft.alone })}</p>
    {:else}
      {#each targets(table) as c (c.key)}
        {@const at = `given-${table.key}-${c.key}`}
        {@const first = samples(rows.draft, rows.fills[c.key])}
        <div class="field">
          <label for={at}>{c.label}{#if !c.required}<span class="tag">{"\u00a0· "}{t("optional")}</span>{/if}</label>
          <select class="in" id={at} value={rows.fills[c.key] || ""} onchange={(e) => (rows = { ...rows!, fills: give(rows!.fills, c.key, e.currentTarget.value) })}>
            <option value="">{c.required ? t("Choose…") : t("Leave empty")}</option>
            <optgroup label={t("From the column")}>{#each rows.draft.columns as name (name)}<option value={column(name)}>{name}</option>{/each}</optgroup>
          </select>
          {#if first.length}<span class="quiet">{t("For example: {values}", { values: first.join(", ") })}</span>{/if}
        </div>
      {/each}
    {/if}
  {/if}
</fieldset>

<style>
  .field{display:flex;flex-direction:column;gap:4px;align-items:flex-start;width:100%;max-width:460px}
  .field > label,legend{font-weight:500}
  textarea{width:100%;resize:vertical}
  .tag{color:var(--t2);font-weight:400}
  fieldset{display:flex;flex-direction:column;gap:10px;width:100%;margin:0;padding:0;border:0}
  legend{margin-bottom:6px}
</style>
