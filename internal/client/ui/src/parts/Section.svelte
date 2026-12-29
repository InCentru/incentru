<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { getContext, type Snippet } from "svelte";
  /** A titled part of a screen, with an optional word after it and a link to the whole of it. */
  let { id, title, note, more, children }: { id: string; title: string; note?: string; more?: { label: string; href: string }; children: Snippet } = $props();
  // The pane beside a page can show the same parts as the page: their ids then differ.
  const name = $derived((getContext<boolean>("side") ? "side-" : "") + id);
</script>

<section aria-labelledby={name}>
  <div class="top">
    <h2 id={name}>{title}{#if note}<span class="note">{note}</span>{/if}</h2>
    {#if more}<a href={more.href}>{more.label}</a>{/if}
  </div>
  {@render children()}
</section>

<style>
  section{display:flex;flex-direction:column;gap:8px;min-width:0}
  .top{display:flex;align-items:baseline;justify-content:space-between;gap:12px}
  .note{margin-left:8px;font-weight:400;color:var(--t3)}
  a{color:var(--acl);font-weight:500;text-decoration:none}
  a:hover{text-decoration:underline}
</style>
