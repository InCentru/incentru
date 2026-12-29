<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { put } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { setDraft, setSteps } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { keep, toast } from "../lib/store.svelte";
  import type { JobOffer, Routine } from "../lib/types";
  import { offer } from "../places/waiting";
  import Button from "./Button.svelte";
  import Card from "./Card.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  /** A job AI tools did several times, which incentru can do without AI. */
  let { from }: { from: JobOffer } = $props();
  const shown = $derived(offer({ offer: from })!);
  let busy = $state(false);
  let failed = $state("");

  const answer = (what: "shown" | "opened" | "no") => put("/api/ai-job-offer", { key: from.key, answer: what });
  // Nobody asked for the offer, so a problem with it is not worth a message.
  onMount(() => void answer("shown").catch(() => {}));
  async function open() {
    if (from.steps?.length) setSteps(from.steps);
    if (from.routine) setDraft($state.snapshot(from.routine) as Routine);
    const { href } = shown;
    await answer("opened").catch(() => {});
    keep({ offer: null });
    location.hash = href;
  }
  async function copyRequest(text: string) {
    toast((await copyText(text)) ? t("Copied") : t("Couldn't copy"), false);
  }
  async function no() {
    busy = true;
    failed = "";
    try {
      await answer("no");
      keep({ offer: null });
    } catch (e) {
      failed = (e as Error).message;
    }
    busy = false;
  }
</script>

<Card title={shown.title}>
  {#each shown.lines as line, i (i)}<p>{line}</p>{/each}
  {#if failed}<ErrorBox text={failed} />{/if}
  {#snippet buttons()}
    <Button disabled={busy} onclick={open}>{shown.button}</Button>
    {#if from.request}<Button onclick={() => copyRequest(from.request!)}>{t("Copy the request for your AI tool")}</Button>{/if}
    <Button kind="quiet" disabled={busy} onclick={no}>{t("No thanks")}</Button>
  {/snippet}
</Card>
