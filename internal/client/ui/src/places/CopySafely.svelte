<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { copyText, readFile, saveFile, splitStandIns } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { CopyOpened, CopySummary, NamesBack, OwnWords, SafeText } from "../lib/types";
  import { when } from "../lib/when";
  import Back from "../parts/Back.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";

  let text = $state("");
  let safe = $state.raw<SafeText | null>(null);
  let answer = $state("");
  let back = $state.raw<NamesBack | null>(null);
  let from = $state("");
  let copied = $state("");
  let opened = $state.raw<CopyOpened | null>(null);
  let file = $state.raw<{ name: string; data: string } | null>(null);
  let list = $state.raw<CopySummary[]>([]);
  let own = $state("");
  let saved = $state.raw<OwnWords | null>(null);
  let anywhere = $state(false);
  let busy = $state(false);
  let error = $state<Record<string, string>>({});

  const load = () => get<CopySummary[]>("/api/copies").then((l) => (list = l || []), (e) => (error = { ...error, list: e.message }));
  onMount(() => {
    void load();
    get<OwnWords>("/api/copies/words").then(showWords, (e) => (error = { ...error, words: e.message }));
    get<{ desktop?: boolean }>("/api/machine").then((m) => (anywhere = !!m.desktop), () => undefined);
  });

  function showWords(w: OwnWords) {
    saved = w;
    own = w.words.join("\n");
  }

  async function run(key: string, f: () => Promise<void>) {
    busy = true;
    error = { ...error, [key]: "" };
    try {
      await f();
    } catch (e) {
      error = { ...error, [key]: (e as Error).message };
    } finally {
      busy = false;
    }
  }

  const makeSafe = () =>
    run("safe", async () => {
      safe = await post<SafeText>("/api/copies/text", { text });
      from = safe.copy;
      copied = "";
      await load();
    });

  const saveWords = () =>
    run("words", async () => {
      showWords(await put<OwnWords>("/api/copies/words", { words: own.split("\n") }));
      toast(t("Saved"));
    });

  const putBack = () =>
    run("back", async () => {
      back = await post<NamesBack>("/api/copies/names-back", { text: answer, copy: from || undefined });
      copied = "";
    });

  async function copy(key: string, value: string) {
    if (await copyText(value)) copied = key;
    else toast(t("Select the text and copy it yourself."), true);
  }

  async function choose(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const f = input.files?.[0];
    input.value = "";
    if (!f) return;
    await run("open", async () => {
      opened = null;
      file = { name: f.name, data: await readFile(f) };
      opened = await post<CopyOpened>("/api/copies/open", file);
    });
  }

  const saveWithNames = () =>
    run("open", async () => {
      if (!file) return;
      const got = await post<CopyOpened>("/api/copies/open", { ...file, file: true });
      if (got.file) {
        saveFile(got.file);
        toast(t("Saved in Downloads: {name}", { name: got.file.name }));
      }
    });

  const forget = (c: CopySummary) =>
    run("list", async () => {
      await api("DELETE", `/api/copies/${encodeURIComponent(c.id)}`);
      if (from === c.id) from = "";
      await load();
    });

  const kindWords = (c: CopySummary) =>
    c.kind === "text" ? t("Text") : c.kind === "list" ? t("List") : t("Page");
</script>

{#snippet shown(value: string)}
  <div class="shown">{#each splitStandIns(value) as part, i (i)}{#if part.standIn}<mark>{part.text}</mark>{:else}{part.text}{/if}{/each}</div>
{/snippet}

<Back to="#home" label={t("Home")} />
<PageHeader title={t("Copy safely")} line={t("Paste text with people's details. Get a copy to paste into any chat, email or forum, then paste the answer back to see the names again.")} />

{#if anywhere}
  <p class="note">{t("From any app: copy the text, then choose “Make what I copied safe” in the incentru menu.")} <a href="#settings">{t("Or use a shortcut")}</a></p>
{/if}

<Section id="safe" title={t("Your text")}>
  <textarea class="area" rows="6" bind:value={text} aria-label={t("Your text")}></textarea>
  <div class="buttons"><Button kind="primary" disabled={busy || !text.trim()} onclick={makeSafe}>{t("Make a safe copy")}</Button></div>
  {#if error.safe}<ErrorBox text={error.safe} />{/if}
  {#if safe}
    {@render shown(safe.text)}
    {#if safe.replaced.length}<p class="note">{t("Replaced: {list}", { list: safe.replaced.map((r) => r.words).join(", ") })}</p>{/if}
    <p class="note">{t("Read it before you send it. A name that is in no system and not in your own words stays in the text.")}</p>
    <div class="buttons"><Button onclick={() => copy("safe", safe!.text)}>{copied === "safe" ? t("Copied") : t("Copy")}</Button></div>
  {/if}
</Section>

<Section id="answer" title={t("Paste the answer")}>
  <textarea class="area" rows="6" bind:value={answer} aria-label={t("Paste the answer")}></textarea>
  {#if list.length}
    <label class="from">
      <span>{t("From")}</span>
      <select class="select" bind:value={from}>
        <option value="">{t("The copy that has these stand-ins")}</option>
        {#each list as c (c.id)}<option value={c.id}>{c.title} · {when(c.made)}</option>{/each}
      </select>
    </label>
  {/if}
  <div class="buttons"><Button kind="primary" disabled={busy || !answer.trim()} onclick={putBack}>{t("Put the names back")}</Button></div>
  {#if error.back}<ErrorBox text={error.back} />{/if}
  {#if back}
    {#if back.unknown.length}<p class="note">{t("These stand-ins are not from this copy: {list}", { list: back.unknown.join(", ") })}</p>{/if}
    <div class="shown">{back.text}</div>
    <div class="buttons"><Button onclick={() => copy("back", back!.text)}>{copied === "back" ? t("Copied") : t("Copy")}</Button></div>
  {/if}
</Section>

<Section id="words" title={t("Your own words")}>
  <p class="note">{t("Names of clients, projects or places that are always replaced, in every copy, list and report you make without names. One on each line. Add other forms of a name on their own line.")}</p>
  <textarea class="area" rows="5" bind:value={own} aria-label={t("Your own words")} disabled={!saved}></textarea>
  {#if saved?.clients}<p class="note">{t("The names of your clients are replaced too.")}</p>{/if}
  <p class="note">{t("What your AI tools read from your systems follows Privacy, not this list.")}</p>
  {#if error.words}<ErrorBox text={error.words} />{/if}
  <div class="buttons"><Button disabled={busy || !saved || own === saved.words.join("\n")} onclick={saveWords}>{t("Save")}</Button></div>
</Section>

<Section id="open" title={t("Open a copy you saved")}>
  <p class="note">{t("A spreadsheet, CSV or PDF file saved without names, also one someone changed and sent back.")}</p>
  <div class="buttons">
    <label class="pick">
      <input type="file" accept=".csv,.xlsx,.pdf,text/csv,application/pdf,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={busy} />
      <span>{t("Choose a file")}</span>
    </label>
  </div>
  {#if error.open}<ErrorBox text={error.open} />{/if}
  {#if opened}
    {#if opened.title}<h3>{opened.title}</h3>{/if}
    {#if opened.unknown.length}<p class="note">{t("These stand-ins are not from this copy: {list}", { list: opened.unknown.join(", ") })}</p>{/if}
    {#each opened.sections as sec, s (s)}
      {#if sec.title}<h4>{sec.title}</h4>{/if}
      <div class="table">
        <table>
          <thead><tr>{#each sec.columns as c, i (i)}<th>{c}</th>{/each}</tr></thead>
          <tbody>{#each sec.rows as row, r (r)}<tr>{#each row as cell, i (i)}<td>{cell}</td>{/each}</tr>{/each}</tbody>
        </table>
      </div>
    {/each}
    <div class="buttons"><Button disabled={busy} onclick={saveWithNames}>{t("Save with names")}</Button></div>
    <p class="note">{t("Keep the file with names on this computer.")}</p>
  {/if}
</Section>

<Section id="copies" title={t("Your copies")}>
  <p class="note">{t("What each stand-in stands for stays on this computer, locked, until you forget the copy.")}</p>
  {#if error.list}<ErrorBox text={error.list} />{/if}
  {#if list.length}
    <ul class="copies">
      {#each list as c (c.id)}
        <li>
          <div class="about">
            <strong>{c.title}</strong>
            <span>{[kindWords(c), when(c.made), ...c.replaced.map((r) => r.words)].filter(Boolean).join(" · ")}</span>
          </div>
          <Button kind="quiet" disabled={busy} onclick={() => forget(c)}>{t("Forget")}</Button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="note">{t("No copies yet.")}</p>
  {/if}
</Section>

<style>
  .area{width:100%;padding:12px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2);color:var(--text);font:inherit;resize:vertical}
  .select{height:48px;padding:0 12px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2);color:var(--text);font:inherit;max-width:100%}
  .buttons{display:flex;flex-wrap:wrap;gap:10px;margin-top:12px}
  .note{margin-top:12px;color:var(--text-2);font-size:15px}
  .shown{margin-top:12px;padding:14px 16px;border:1px solid var(--border);border-radius:12px;background:var(--surface);white-space:pre-wrap;overflow-wrap:anywhere}
  mark{padding:0 3px;border-radius:4px;background:var(--surface-2);color:inherit;font-weight:600}
  .from{display:flex;flex-wrap:wrap;align-items:center;gap:10px;margin-top:12px}
  .pick{display:inline-flex;align-items:center;min-height:52px;padding:8px 24px;border:1px solid var(--border-strong);border-radius:12px;font-size:16px;font-weight:500;cursor:pointer}
  .pick:focus-within{outline:2px solid var(--focus, currentColor);outline-offset:2px}
  .pick input{position:absolute;width:1px;height:1px;opacity:0}
  h3{margin-top:16px;font-size:17px;font-weight:600}
  h4{margin-top:14px;font-size:15px;font-weight:600}
  .table{margin-top:8px;overflow-x:auto;border:1px solid var(--border);border-radius:10px}
  table{border-collapse:collapse;font-size:13px;min-width:100%}
  th,td{padding:6px 10px;text-align:left;vertical-align:top;border-bottom:1px solid var(--border)}
  th{font-weight:600}
  tr:last-child td{border-bottom:0}
  .copies{display:flex;flex-direction:column;gap:8px;margin-top:12px;list-style:none;padding:0}
  .copies li{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 16px;padding:12px 16px;border:1px solid var(--border);border-radius:12px;background:var(--surface)}
  .about{display:flex;flex-direction:column;gap:2px;min-width:0;flex:1 1 240px}
  .about strong{overflow-wrap:anywhere}
  .about span{color:var(--text-2);font-size:14px}
</style>
