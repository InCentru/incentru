<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { keeps } from "../lib/target.svelte";
  import { post } from "../lib/api";
  import { saveFile } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { toast } from "../lib/store.svelte";
  import type { CopyFile, CopyPreview, CopySource } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Wait from "./Wait.svelte";

  // A panel that saves a copy of a page or a list with people's details replaced by stand-ins.
  // With names it can also save the list as it is; nothing of that file is kept here.
  let { source, label, line, names = false }: { source: CopySource; label: string; line?: string; names?: boolean } = $props();
  let as = $state(false);

  let open = $state(false);
  let preview = $state.raw<CopyPreview | null>(null);
  let error = $state("");
  let busy = $state(false);
  let saved = $state("");

  async function show() {
    open = true;
    preview = null;
    error = "";
    saved = "";
    try {
      preview = await post<CopyPreview>("/api/copies/preview", { source });
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function save(format: "xlsx" | "csv" | "pdf") {
    busy = true;
    error = "";
    try {
      const f = await post<CopyFile>("/api/copies", { source, format, names: as || undefined });
      saveFile(f);
      saved = f.name;
      toast(t("Saved in Downloads: {name}", { name: f.name }));
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

{#if keeps()}

{#snippet formats()}
  <div class="buttons">
    <Button kind="primary" disabled={busy} onclick={() => save("xlsx")}>{t("Spreadsheet (Excel)")}</Button>
    <Button disabled={busy} onclick={() => save("csv")}>{t("CSV")}</Button>
    <Button disabled={busy} onclick={() => save("pdf")}>{t("PDF")}</Button>
    <Button kind="quiet" onclick={() => (open = false)}>{t("Close")}</Button>
  </div>
{/snippet}

<div class="copy">
  {#if !open}
    {#if line}<p class="line">{line}</p>{/if}
    <div><Button onclick={show}>{label}</Button></div>
  {:else}
    <div class="panel" role="region" aria-label={label}>
      {#if names}
        <div class="as" role="radiogroup" aria-label={t("Names in the file")}>
          <label><input type="radio" checked={!as} onchange={() => (as = false)}>{t("Without names")}</label>
          <label><input type="radio" checked={as} onchange={() => (as = true)}>{t("With names")}</label>
        </div>
      {/if}
      {#if !as}<h3>{t("What will be replaced")}</h3>{/if}
      {#if error}<ErrorBox text={error} />{/if}
      {#if as}
        <p class="warn">{t("This file holds people's names and email addresses. Share it only with those who need it.")}</p>
        {@render formats()}
      {:else if preview}
        {#if preview.replaced.length}
          <ul>{#each preview.replaced as r (r.kind)}<li>{r.words}</li>{/each}</ul>
        {:else}
          <p class="line">{t("incentru found no details of people to replace.")}</p>
        {/if}
        {#if preview.left_out.length}<p class="line">{t("Left out: {fields}", { fields: preview.left_out.join(", ") })}</p>{/if}
        {#if preview.kept.length}<p class="line">{t("Kept as they are: {fields}", { fields: preview.kept.join(", ") })}</p>{/if}
        {#if preview.sample.columns.length && preview.sample.rows.length}
          <div class="sample">
            <table class="t small">
              <thead><tr>{#each preview.sample.columns as c, i (i)}<th>{c}</th>{/each}</tr></thead>
              <tbody>
                {#each preview.sample.rows as row, r (r)}
                  <tr>{#each row as cell, i (i)}<td>{cell}</td>{/each}</tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
        <p class="warn">{t("Read it before you send it. A name that is in no system and not in your own words stays in the text.")}</p>
        {@render formats()}
        <Wait on={busy} what={t("Making the file")} kinds={["search"]} />
        {#if saved}
          <p class="line">{t("Saved in Downloads: {name}", { name: saved })} · <a href={to("copy")}>{t("Put the names back in a reply")}</a></p>
        {/if}
      {:else if !error}
        <Wait what={t("Looking at what the copy will hold…")} />
      {/if}
    </div>
  {/if}
</div>
{/if}

<style>
  .copy{display:flex;flex-direction:column;gap:8px}
  .panel{gap:9px}
  .as{display:flex;flex-wrap:wrap;gap:6px 16px}
  .as label{display:flex;align-items:center;gap:8px;min-height:var(--ctl-s)}
  ul{padding-left:14px;list-style:disc}
  .line{color:var(--t2);overflow-wrap:anywhere}
  .warn{font-weight:500}
  .sample{overflow-x:auto}
  th,td{max-width:240px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
</style>
