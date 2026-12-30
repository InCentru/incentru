<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  let { text, command }: { text: string; command?: Snippet } = $props();
</script>

<p class="error" role="alert">
  {#if command}
    {#each text.split("`incentru`") as part, i (i)}{#if i}{@render command()}{/if}{part}{/each}
  {:else}{text}{/if}
</p>

<style>
  .error{padding:9px 12px;border-radius:var(--r);background:var(--ba-w);color:var(--ba);overflow-wrap:anywhere;animation:ic-in var(--in) var(--ease) both}
</style>
