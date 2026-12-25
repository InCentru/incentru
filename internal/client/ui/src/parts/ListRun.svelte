<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { saveFile } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { CopyFile, ListRow, ListView } from "../lib/types";
  import { headline, ran, working } from "../places/lists";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import ListRows from "./ListRows.svelte";

  /** A list that runs or ran: how far it is, its result to save, and undoing it. */
  let { list = $bindable(), buttons = [] }: { list: ListView; buttons?: { label: string; href: string }[] } = $props();

  const path = () => `/api/lists/${encodeURIComponent(list.id)}`;
  let error = $state("");
  let busy = $state(false);
  let undo = $state.raw<{ rows: number[]; name: string }>();
  // The first result has the passwords, and incentru forgets them then: the file stays in this page,
  // so it can be saved again.
  let withPasswords = $state.raw<CopyFile>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;

  function follow() {
    clearTimeout(timer);
    if (gone || !working(list)) return;
    timer = setTimeout(async () => {
      try {
        const now = await get<ListView>(path() + "?rows=no");
        list = working(now) ? { ...now, rows: list.rows } : await get<ListView>(path());
      } catch {
        /* tried again next time */
      }
      follow();
    }, 1000);
  }
  onMount(follow);
  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
  });

  async function act(fn: () => Promise<void>) {
    busy = true;
    error = "";
    try {
      await fn();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  const stop = () => act(async () => {
    list = await post<ListView>(path() + "/stop");
    follow();
  });
  const doUndo = () => act(async () => {
    const rows = undo!.rows;
    undo = undefined;
    list = await post<ListView>(path() + "/undo", { rows });
    follow();
  });
  const save = () => act(async () => {
    const secret = !!list.passwords;
    const f = (list.state !== "undone" && withPasswords) || (await post<CopyFile>(path() + "/result", { format: list.format || "xlsx" }));
    saveFile(f);
    if (secret) {
      withPasswords = f;
      list = { ...list, passwords: false };
    }
    toast(t("Saved in Downloads: {name}", { name: f.name }));
  });

  const reached = $derived(list.state === "undoing" ? list.undone : list.ran);
  const undoRow = (r: ListRow) => (undo = { rows: [r.n], name: r.name });
</script>

{#if error}<ErrorBox text={error} />{/if}
<section class="panel">
  {#if working(list)}
    <h2 role="status">{list.state === "undoing" ? tn(reached, "{n} row undone", "{n} rows undone") : t("{done} of {n}", { done: reached, n: list.total })}</h2>
    {#if list.state === "running"}<progress max={list.total} value={reached} aria-label={t("Rows done")}></progress>{/if}
    {#if list.failed}<p class="problem"><Dot state="bad" />{tn(list.failed, "{n} row didn't work", "{n} rows didn't work")}</p>{/if}
    <p class="quiet">{t("You can leave this page: it goes on while incentru is open.")}</p>
    <div class="buttons"><Button disabled={busy} onclick={stop}>{t("Stop")}</Button></div>
  {:else}
    <h2 role="status">{headline(list)}</h2>
    {#if list.problem}<p class="problem"><Dot state="bad" />{list.problem}</p>{/if}
    {#if list.failed}<p class="quiet">{tn(list.failed, "{n} row didn't work", "{n} rows didn't work")}</p>{/if}
    {#if (list.passwords || withPasswords) && list.state !== "undone"}<p>{t("The passwords are only in this file. incentru doesn't keep them.")}</p>
    {:else if !list.format}<p class="quiet">{t("The spreadsheet itself is no longer here: the result has each row's number, name and what happened.")}</p>{/if}
    {#if list.cannot_undo}<p class="quiet">{tn(list.cannot_undo, "{n} row can't be undone.", "{n} rows can't be undone.")}</p>{/if}
    {#if undo}
      <div class="confirm" role="group" aria-label={t("Undo")}>
        <h3>{undo.rows.length ? t("Undo row {n}: {name}", { n: undo.rows[0], name: undo.name }) : tn(list.can_undo, "Undo {n} row", "Undo {n} rows")}</h3>
        <p class="quiet">{t("What these rows changed goes back to how it was.")}</p>
        <div class="buttons">
          <Button onclick={() => (undo = undefined)}>{t("Keep the changes")}</Button>
          <Button kind="primary" disabled={busy} onclick={doUndo}>{t("Undo them")}</Button>
        </div>
      </div>
    {/if}
    <div class="buttons">
      <Button kind="primary" size="large" disabled={busy} onclick={save}>{t("Save the result")}</Button>
      {#if list.can_undo && !undo}<Button disabled={busy} onclick={() => (undo = { rows: [], name: "" })}>{tn(list.can_undo, "Undo {n} row", "Undo {n} rows")}</Button>{/if}
      {#each buttons as b (b.href)}<Button href={b.href}>{b.label}</Button>{/each}
    </div>
  {/if}
</section>
{#if list.rows?.length && ran(list)}<ListRows rows={list.rows} onundo={list.can_undo ? undoRow : undefined} disabled={busy} />{/if}

<style>
  h2{font-size:20px;font-weight:600}
  h3{font-size:16px;font-weight:600}
  progress{width:100%;height:8px;accent-color:var(--primary)}
  .problem{display:flex;align-items:baseline;gap:8px}
  .confirm{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2)}
</style>
