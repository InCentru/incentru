<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import { detailOf } from "../lib/api";
  import Why from "./Why.svelte";
  /** What went wrong, in plain words. The technical text the answer came with is under Details. */
  let { text, detail, command }: { text: string; detail?: string; command?: Snippet } = $props();
  const why = $derived(detail || detailOf(text));
</script>

<div class="error">
  <p role="alert">
    {#if command}
      {#each text.split("`incentru`") as part, i (i)}{#if i}{@render command()}{/if}{part}{/each}
    {:else}{text}{/if}
  </p>
  <Why detail={why} />
</div>

<style>
  .error{padding:9px 12px;border-radius:var(--r);background:var(--ba-w);overflow-wrap:anywhere;animation:ic-in var(--in) var(--ease) both}
  p{color:var(--ba)}
</style>
