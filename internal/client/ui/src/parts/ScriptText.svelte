<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { t } from "../lib/i18n";
  import { scriptLines, type Mark, type ScriptView } from "../lib/script";
  import Value from "./Value.svelte";
  import Button from "./Button.svelte";

  let { view, choose, hide }: {
    view: ScriptView;
    choose: (mark: Mark) => void;
    hide: (value: string) => void;
  } = $props();
  const lines = $derived(scriptLines(view));
  let ai = $state(false);
  let page = $state<HTMLElement>();
  let selected = $state("");
  onMount(() => {
    const frame = requestAnimationFrame(() => (ai = true));
    return () => cancelAnimationFrame(frame);
  });
  function selection() {
    const s = document.getSelection();
    if (s && !s.isCollapsed && page?.contains(s.anchorNode) && page.contains(s.focusNode)) {
      selected = s.toString().trim();
    }
  }
</script>

<svelte:document onselectionchange={selection} />

{#if !view.ID}
  <div class="buttons">
    <Button size="small" onclick={() => { ai = !ai; selected = ""; }}>{ai ? t("Show original values") : t("Show the AI copy")}</Button>
    {#if selected}<Button size="small" onclick={() => { hide(selected); selected = ""; }}>{t("Hide this")}</Button>{/if}
  </div>
{/if}
<section class="code" aria-label={t("Script")} bind:this={page}>
  {#each lines as line, i (i)}
    <div class="row" class:off={line.off}>
      <span class="num" aria-hidden="true">{i + 1}</span>
      <code>{#each line.parts as part, j (j)}{#if part.mark && !view.ID}{@const m = part.mark}<button class="mark" onclick={() => choose(m)}><Value real={m.Value} standin={part.text} {ai} at={i} /></button>{:else}{part.text}{/if}{/each}</code>
    </div>
  {/each}
</section>

<style>
  .code{overflow:auto;max-height:64vh;padding:12px 0;background:var(--btn);border-radius:var(--r)}
  .row{display:grid;grid-template-columns:5ch 1fr;gap:12px;padding-right:10px;font:13px/1.8 var(--mono)}
  .num{color:var(--t3);text-align:right;user-select:none}
  .off{color:var(--t2);background:var(--up)}
  code{white-space:pre-wrap;overflow-wrap:anywhere;min-width:0;font:inherit}
  .mark{display:inline;padding:0 3px;text-align:left;border:0;border-radius:4px;color:inherit;background:var(--up);font:inherit;cursor:pointer;max-width:100%;vertical-align:bottom}
  @media (pointer:coarse){.mark{display:inline-block;min-height:44px}}
  .mark:hover{text-decoration:underline}
</style>
