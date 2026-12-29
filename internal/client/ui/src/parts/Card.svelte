<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** A dot, what it is about, and its buttons: side by side, or stacked when there is no room. */
  let { dot, title, children, buttons }: { dot?: Snippet; title: string; children?: Snippet; buttons?: Snippet } = $props();
</script>

<article class="card">
  {@render dot?.()}
  <div class="about">
    <h3>{title}</h3>
    {@render children?.()}
  </div>
  {#if buttons}<div class="buttons">{@render buttons()}</div>{/if}
</article>

<style>
  .card{display:flex;flex-wrap:wrap;align-items:center;gap:6px 12px;min-height:var(--row);padding:8px 0;border-bottom:1px solid var(--ln)}
  .about{flex:1 1 300px;min-width:0;display:flex;flex-direction:column;gap:1px;color:var(--t2);overflow-wrap:anywhere}
  h3{font-weight:500;color:var(--t1)}
  @media (max-width:640px){
    .card{align-items:flex-start}
    .card > :global(.dot){margin-top:6px}
    .about{flex-basis:calc(100% - 60px)}
  }
</style>
