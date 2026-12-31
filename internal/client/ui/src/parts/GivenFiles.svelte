<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api } from "../lib/api";
  import { saveFile } from "../lib/copies";
  import { canReread, change, FORMATS, given, type GivenColumn, type GivenFile, giveFile, loadFiles, removeFile, reread } from "../lib/given.svelte";
  import { N_, t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { sure } from "../lib/sure.svelte";
  import type { CopyFile } from "../lib/types";
  import { local } from "../lib/when";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Switch from "./Switch.svelte";
  import Wait from "./Wait.svelte";

  /** The files AI tools can work with: what they see of each column, and where its values may go. */
  const KINDS: Record<string, string> = {
    email: N_("Email address"), phone: N_("Phone"), name: N_("Name"), group: N_("Group"), id: N_("ID"), value: N_("Value"), text: N_("Text"),
  };
  let error = $state("");
  let busy = $state(false);

  /** Runs one change at a time, and says why it did not work. */
  async function run(work: () => Promise<unknown>) {
    busy = true;
    error = "";
    try {
      await work();
    } catch (e) {
      error = (e as Error).message;
      await loadFiles().catch(() => {});
    } finally {
      busy = false;
    }
  }
  onMount(() => void run(loadFiles));

  function choose(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = "";
    if (file) void run(() => giveFile(file));
  }
  const show = (f: GivenFile, c: GivenColumn, on: boolean) => run(async () => {
    const now = await change(f.id, "column", { column: c.name, show: on });
    const is = now.sheets.flatMap((s) => s.columns).find((x) => x.name === c.name);
    if (on && !is?.shown) toast(t("{column} stays hidden: it can hold a password or a key, or a privacy setting covers it.", { column: c.name }), true);
  });
  const allow = (f: GivenFile, system: string, on: boolean) => run(() => change(f.id, "flow", { system, allow: on }));
  const save = (f: GivenFile, format: string) => run(async () => saveFile(await api<CopyFile>("POST", `/api/files/${encodeURIComponent(f.id)}/save`, { format }, true)));
  async function remove(f: GivenFile) {
    if (await sure(t("Remove {name}? Your own file stays where it is.", { name: f.name }), t("Remove"))) await run(() => removeFile(f.id));
  }
</script>

<section class="panel" aria-labelledby="given">
  <h2 id="given">{t("Files your AI can work with")}</h2>
  <p class="quiet">{t("Your AI can look rows up, count them and use them in tasks. It sees stand-ins for people's details. incentru keeps a copy on this computer for 24 hours.")}</p>
  <div class="buttons">
    <label class="pickfile">
      <input type="file" accept={FORMATS} onchange={choose} disabled={busy} />
      <span>{t("Choose a file")}</span>
    </label>
    <span class="quiet">{t("or drop it anywhere in this window")}</span>
  </div>
  <Wait on={busy} what={t("Working on the file")} kinds={["file"]} />
  {#if error}<ErrorBox text={error} />{/if}

  {#each given.now?.files ?? [] as f (f.id)}
    <details class="fold" open={given.open === f.id}>
      <summary>
        <span class="name">{f.name}</span>
        <span class="sub">{tn(f.rows, "{n} row", "{n} rows")} · {t("kept until {time}", { time: local(f.expires) })}{f.by_ai ? " · " + t("saved by your AI") : ""}</span>
      </summary>
      <div class="inside">
        {#if f.placed}<p class="quiet">{t("This file is from the folder of a system, so the privacy settings of that system count.")}</p>{/if}
        {#each f.sheets as s, i (i)}
          {#if f.sheets.length > 1}<h3>{s.name}</h3>{/if}
          <div class="scroll">
            <table class="t small stack">
              <thead><tr><th>{t("Column")}</th><th>{t("Kind")}</th><th>{t("Different values")}</th><th>{t("Empty cells")}</th><th>{t("Your AI sees it")}</th></tr></thead>
              <tbody>
                {#each s.columns as c (c.name)}
                  <tr>
                    <td data-label={t("Column")}><span>{c.name}</span></td>
                    <td data-label={t("Kind")}><span>{t(KINDS[c.kind] ?? KINDS.value)}</span></td>
                    <td data-label={t("Different values")}><span>{c.different}</span></td>
                    <td data-label={t("Empty cells")}><span>{c.empty}</span></td>
                    <td data-label={t("Your AI sees it")}><Switch label={t("Your AI sees {column}", { column: c.name })} on={c.shown} disabled={busy || f.placed} onchange={(on) => show(f, c, on)} /></td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/each}
        {#if canReread(f.id)}
          <label><input type="checkbox" checked={f.sheets.every((s) => s.no_header)} disabled={busy} onchange={(e) => { const on = e.currentTarget.checked; void run(() => reread(f.id, on)); }} /> {t("The first row is data, not the names of the columns")}</label>
        {/if}
        {#if !f.placed && given.now?.systems.length}
          <fieldset>
            <legend>{t("Your AI may use its hidden values in")}</legend>
            {#each given.now.systems as system (system)}
              <label><input type="checkbox" checked={f.systems.includes(system)} disabled={busy} onchange={(e) => allow(f, system, e.currentTarget.checked)} /> {system}</label>
            {/each}
          </fieldset>
        {/if}
        <div class="buttons">
          <Button disabled={busy} onclick={() => save(f, "xlsx")}>{t("Save as Excel")}</Button>
          {#if f.sheets.length === 1}<Button disabled={busy} onclick={() => save(f, "csv")}>{t("Save as CSV")}</Button>{/if}
          <Button disabled={busy} onclick={() => remove(f)}>{t("Remove")}</Button>
        </div>
      </div>
    </details>
  {/each}
</section>

<style>
  .panel{max-width:760px}
  summary{flex-wrap:wrap}
  .name{color:var(--t1);overflow-wrap:anywhere}
  .sub{font-weight:400}
  .inside{display:flex;flex-direction:column;gap:12px;padding:4px 0 12px}
  fieldset{display:flex;flex-wrap:wrap;gap:2px 16px;margin:0;padding:0;border:0}
  legend{padding:0;color:var(--t2)}
  label{display:inline-flex;align-items:center;gap:7px}
</style>
