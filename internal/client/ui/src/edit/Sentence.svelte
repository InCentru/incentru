<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Editing } from "../lib/editing.svelte";
  import { PANE } from "../lib/editing.svelte";
  import type { Word } from "../lib/editwords";
  import { tx } from "../lib/i18n";

  /** What a step does as a sentence. The parts that can change are underlined, and open in the pane. */
  let { e, step, text, parts }: { e: Editing; step: string; text: string; parts: Record<string, Word> } = $props();
</script>

{#each tx<Word>(text, parts) as p, i (i)}{#if typeof p === "string"}{p}{:else if !p.part}{p.words}{:else}{@const on = e.chosen?.step === step && e.chosen.part === p.part}<button type="button" class={["hole", on && "on", e.problemsOf(step, p.part).length && "wrong"]} aria-expanded={on} aria-controls={PANE} data-part={p.part}
      onclick={(ev) => { ev.stopPropagation(); e.choose(step, p.part!); }}>{p.words}</button>{/if}{/each}

<style>
  .hole{display:inline;max-width:100%;margin:0;padding:1px 1px 0;border:0;border-bottom:1px solid var(--ln2);background:none;color:inherit;font:inherit;font-weight:500;text-align:left;overflow-wrap:anywhere;cursor:pointer;transition:border-color .12s,background .12s}
  .hole:hover,.hole.on{border-color:var(--ac);background:var(--sel)}
  .wrong{border-color:var(--wa)}
  @media (pointer:coarse){.hole{padding-block:12px}}
</style>
