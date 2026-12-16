<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** A titled part of a screen, with an optional word after it and a link to the whole of it. */
  let { id, title, note, more, children }: { id: string; title: string; note?: string; more?: { label: string; href: string }; children: Snippet } = $props();
</script>

<section aria-labelledby={id}>
  <div class="top">
    <h2 {id}>{title}{#if note}<span class="note">{note}</span>{/if}</h2>
    {#if more}<a href={more.href}>{more.label}</a>{/if}
  </div>
  {@render children()}
</section>

<style>
  section{display:flex;flex-direction:column;gap:14px;min-width:0}
  .top{display:flex;align-items:baseline;justify-content:space-between;gap:16px}
  h2{font-size:20px;font-weight:600}
  h2{overflow-wrap:anywhere}
  .note{margin-left:12px;font-size:15px;font-weight:400;color:var(--text-2)}
  a{font-size:15px;color:var(--text-2);text-underline-offset:3px}
  a:hover{color:var(--text)}
</style>
