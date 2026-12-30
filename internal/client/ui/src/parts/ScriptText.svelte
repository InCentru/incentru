<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { scriptLines, type Mark, type ScriptView } from "../lib/script";
  import Value from "./Value.svelte";
  import Button from "./Button.svelte";

  let { view, hide, choose, ai = $bindable(true), scan = false, lit }: {
    view: ScriptView;
    choose: (mark: Mark) => void;
    hide: (value: string) => void;
    /** Whether the stand-ins are in sight, or the values they stand for. */
    ai?: boolean;
    /** A line reads the script from top to bottom. */
    scan?: boolean;
    /** The lines a step comes from. */
    lit?: ReadonlySet<number>;
  } = $props();
  const lines = $derived(scriptLines(view));
  let page = $state<HTMLElement>();
  let selected = $state("");
  function selection() {
    const s = document.getSelection();
    if (s && !s.isCollapsed && page?.contains(s.anchorNode) && page.contains(s.focusNode)) {
      selected = s.toString().trim();
    }
  }
</script>

<svelte:document onselectionchange={selection} />

{#if !view.ID}
  <div class="buttons tools">
    <Button kind="quiet" size="small" onclick={() => { ai = !ai; selected = ""; }}>{ai ? t("Show original values") : t("Show the AI copy")}</Button>
    {#if selected}<Button size="small" onclick={() => { hide(selected); selected = ""; }}>{t("Hide this")}</Button>{/if}
  </div>
{/if}
<section class="code" aria-label={t("Script")} bind:this={page}>
  {#if scan}<span class="scan" aria-hidden="true"></span>{/if}
  {#each lines as line, i (i)}
    <div class={["row", { off: line.off, lit: lit?.has(i + 1) }]}>
      <span class="num" aria-hidden="true">{i + 1}</span>
      <code>{#each line.parts as part, j (j)}{#if part.mark && !view.ID}{@const m = part.mark}<button class="mark" onclick={() => choose(m)}><Value real={m.Value} standin={part.text} {ai} at={i} tight="always" /></button>{:else if part.mark}<span class="standin">{part.text}</span>{:else}{part.text}{/if}{/each}</code>
    </div>
  {/each}
</section>

<style>
  .tools{padding:8px var(--gut) 0}
  .code{position:relative;padding:12px 0;font:12px/20px var(--mono)}
  .row{display:grid;grid-template-columns:44px minmax(0,1fr);gap:14px;padding-right:var(--gut);transition:background .25s}
  .num{color:var(--t3);font-size:11px;text-align:right;user-select:none}
  .off{color:var(--t3)}
  .lit{background:var(--sel)}
  code{white-space:pre-wrap;overflow-wrap:anywhere;min-width:0;font:inherit}
  .mark{display:inline;padding:0;text-align:left;border:0;color:var(--acl);background:none;font:inherit;cursor:pointer;max-width:100%;vertical-align:bottom}
  .mark :global(.alone),.mark :global(.h){font-size:1em}
  .standin{color:var(--acl)}
  @media (pointer:coarse){.mark{display:inline-block;min-height:44px}}
  .mark:hover{text-decoration:underline}
  .scan{position:absolute;left:0;right:0;top:0;height:20px;border-bottom:1px solid var(--ac);background:linear-gradient(180deg,transparent,var(--sel));pointer-events:none;animation:read 1.5s linear both}
  @keyframes read{0%{top:0;opacity:0}6%{opacity:1}94%{opacity:1}100%{top:min(100% - 20px,80vh);opacity:0}}
  @media (prefers-reduced-motion:reduce){.scan{display:none}}
</style>
