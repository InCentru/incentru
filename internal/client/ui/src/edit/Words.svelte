<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy } from "svelte";
  import { aiLine } from "../lib/aisees";
  import { api, getHere } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { tidy } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { t } from "../lib/i18n";
  import { overview, toast } from "../lib/store.svelte";
  import type { OwnTaskWords } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";

  /** Says a change in words: the request goes to the person's AI tool, which writes the task again. */
  let { e, id, about, onback }: {
    e: Editing;
    /** The task's id, or "" for one that is not saved yet. */
    id: string;
    /** The part the pane is about, so the words need not name it. */
    about: string;
    onback: (answer: OwnTaskWords) => void;
  } = $props();

  const box = $props.id();
  const line = $derived(aiLine(overview() || undefined));
  const tool = $derived(line && line.dot !== "none" ? line.name : "");
  let words = $state("");
  let sent = $state.raw<OwnTaskWords>();
  let copied = $state(false);
  let busy = $state(false);
  let error = $state("");
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));

  async function send() {
    busy = true;
    error = "";
    try {
      sent = await api<OwnTaskWords>("POST", "/api/own-tasks/words", { id, words: about ? `${about}: ${words}` : words, task: tidy(e.task) }, true);
      copied = await copyText(sent.request);
      if (copied) toast(t("Request copied."));
      wait();
    } catch (err) {
      error = (err as Error).message;
    } finally {
      busy = false;
    }
  }
  /** wait looks every few seconds whether the task is back. */
  function wait() {
    clearTimeout(timer);
    timer = setTimeout(async () => {
      if (!sent) return;
      try {
        const next = await getHere<OwnTaskWords>("/api/own-tasks/words/" + encodeURIComponent(sent.id));
        if (next.written && next.task) {
          sent = undefined;
          words = "";
          onback(next);
          return;
        }
      } catch (err) {
        error = (err as Error).message;
        sent = undefined;
        return;
      }
      wait();
    }, 3500);
  }
  function stop() {
    clearTimeout(timer);
    sent = undefined;
  }
</script>

<form class="words" onsubmit={(ev) => { ev.preventDefault(); if (words.trim() && !busy) void send(); }}>
  <label for={box}>{t("Or say it in words")}</label>
  {#if error}<ErrorBox text={error} />{/if}
  {#if sent}
    <p role="status">{copied ? t("The request is copied. Paste it into your AI tool.") : t("Copy this and paste it into your AI tool.")} {t("What it changes shows here before anything is kept.")}</p>
    {#if !copied}<textarea class="in" id={box} rows="4" readonly value={sent.request} onfocus={(ev) => ev.currentTarget.select()}></textarea>{/if}
    <div class="buttons"><Button size="small" onclick={async () => { if (sent && (copied = await copyText(sent.request))) toast(t("Request copied.")); }}>{t("Copy the request")}</Button><Button kind="quiet" size="small" onclick={stop}>{t("Stop waiting")}</Button></div>
  {:else}
    <div class="row"><input class="in" id={box} maxlength="2000" autocomplete="off" placeholder={e.task.steps.length || e.task.tables?.length ? t("What should be different?") : t("What should it do?")} bind:value={words} /><Button type="submit" disabled={busy || !words.trim()}>{t("Ask {tool}", { tool: tool || t("your AI tool") })}</Button></div>
  {/if}
</form>

<style>
  .words{display:flex;flex-direction:column;gap:7px}
  .words label{color:var(--t2)}
  .row{display:flex;gap:6px}
  .row :global(button){flex:none}
  .row .in{flex:1 1 auto;min-width:0}
  textarea{font-family:var(--mono);font-size:var(--f-2)}
</style>
