<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** A sentence from tx, with snippets where it has something other than text. */
  let { parts }: { parts: (string | Snippet)[] } = $props();
</script>

{#each parts as part, i (i)}{#if typeof part === "string"}{part}{:else}{@render part()}{/if}{/each}
