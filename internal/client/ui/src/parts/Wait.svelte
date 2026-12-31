<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { doing, farWords, yours } from "../lib/doing.svelte";
  import Slab from "./Slab.svelte";

  /**
   * What a page says while it waits: which system, what for and how far. It shows only once the wait
   * takes longer than a moment. what is the sentence until incentru tells more about work of these
   * kinds. A screen reader hears that sentence once, and never each new number.
   */
  let { what, system, kinds = [], on = true }: {
    what: string;
    system?: string;
    kinds?: ("list" | "search" | "test" | "sample" | "file" | "plan" | "task" | "undo" | "call" | "install" | "integrations" | "update" | "check")[];
    on?: boolean;
  } = $props();

  const MOMENT = 300;
  let slow = $state(false);
  $effect(() => {
    if (!on) return void (slow = false);
    const timer = setTimeout(() => (slow = true), MOMENT);
    return () => clearTimeout(timer);
  });
  const work = $derived(slow && doing.view && kinds.length ? yours(kinds, system) : undefined);
  const far = $derived(work ? [work.step, farWords(work)].filter(Boolean).join(" · ") : "");
</script>

{#if on}
  <!-- There from the start, so a screen reader notices when the words arrive. -->
  <span class="sr" role="status">{slow ? what : ""}</span>
  {#if slow}
    <p class="wait" aria-hidden="true"><Slab state="run" /><span>{work?.what || what}{#if far}<span class="far">{far}</span>{/if}</span></p>
  {/if}
{/if}

<style>
  .wait{display:flex;align-items:center;gap:10px;min-height:var(--ctl-s);color:var(--t2);overflow-wrap:anywhere;animation:ic-fade var(--in) var(--ease) both}
  .far{color:var(--t3);font-variant-numeric:tabular-nums}
  .far::before{content:" · "}
</style>
