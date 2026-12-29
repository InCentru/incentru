<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The last question: an AI tool, or none. One invented record shows what choosing one means.
  import { t } from "../../lib/i18n";
  import { answers } from "../../lib/store.svelte";
  import Button from "../../parts/Button.svelte";
  import Slab from "../../parts/Slab.svelte";
  import { aiOptions, NO_AI, records, type Tool } from "../firstrun";
  import Row from "./Row.svelte";
  import { first } from "./state.svelte";

  let { tools, busy, onnext, onback }: { tools: Tool[]; busy: boolean; onnext: () => void; onback: () => void } = $props();
  let itSees = $state(false);
  const options = $derived(aiOptions(tools));
  const script = $derived(first.saved.job?.kind === "script");
  // An installation that had choices before may show the AI more than a new one does.
  const hidesAll = $derived(answers().overview?.hides_all !== false);
  const record = $derived(records(script));
</script>

<div class="words">
  <h1 id="title" tabindex="-1">{t("Do you use an AI tool?")}</h1>
  <p>
    {script ? t("It is the quickest way to turn a script into a task, and it works without one too. Your AI gets the script with its servers, sign-ins and passwords taken out.")
      : hidesAll ? t("You don't need one. If you use one, it can do this work for you. It sees no values until you show it one.")
      : t("You don't need one. If you use one, it can do this work for you. Privacy says what it sees.")}
  </p>
</div>
{#if script || hidesAll}
  <div class="record">
    <div class="who" role="group" aria-label={t("Who looks")}>
      <button type="button" aria-pressed={!itSees} onclick={() => (itSees = false)}>{t("What you see")}</button>
      <button type="button" aria-pressed={itSees} onclick={() => (itSees = true)}>{t("What your AI sees")}</button>
    </div>
    <div class="values" aria-live="polite">{#each record as [real, stand] (real)}<span class={{ stand: itSees }}>{itSees ? stand : real}</span>{/each}</div>
  </div>
{/if}
<div role="radiogroup" aria-label={t("Your AI tool")}>
  {#each options as o (o.id)}
    <Row title={o.name} end={o.hint} on={first.saved.ai === o.id} role="radio" onclick={() => (first.saved.ai = o.id)}>
      {#snippet picture()}<Slab state={first.saved.ai === o.id && o.id !== NO_AI ? "done" : "dim"} />{/snippet}
    </Row>
  {/each}
</div>
<div class="buttons">
  <Button kind="primary" disabled={!first.saved.ai || busy} onclick={onnext}>{busy ? t("Working…") : t("Open incentru")}</Button>
  <Button kind="quiet" disabled={busy} onclick={onback}>{t("Back")}</Button>
</div>

<style>
  .record{display:flex;flex-direction:column;gap:10px}
  .who{display:flex;gap:4px}
  .who button{min-height:var(--ctl-s);padding:3px 9px;border:0;border-radius:var(--r-s);background:var(--btn);color:var(--t1);font:inherit;font-weight:500;cursor:pointer}
  .who button[aria-pressed="true"]{background:var(--sel);color:var(--acl)}
  .values{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.5fr) minmax(0,.8fr);border-block:1px solid var(--ln)}
  .values span{display:flex;align-items:center;min-height:36px;padding-right:10px;overflow-wrap:anywhere}
  .stand{color:var(--acl);font-family:var(--mono)}
  .buttons{display:flex;flex-wrap:wrap;align-items:center;gap:6px}
  @media (pointer:coarse){.who button{min-height:44px}}
</style>
