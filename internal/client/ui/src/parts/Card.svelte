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
  .card{display:flex;flex-wrap:wrap;align-items:center;gap:16px 24px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .about{flex:1 1 300px;min-width:0;display:flex;flex-direction:column;gap:4px;color:var(--text-2);font-size:15px;line-height:1.55;overflow-wrap:anywhere}
  h3{font-size:18px;font-weight:600;line-height:1.35;color:var(--text)}
  .buttons{display:flex;flex-wrap:wrap;gap:10px}
  @media (max-width:640px){
    .card{align-items:flex-start;padding:18px}
    .card > :global(.dot){margin-top:7px}
    .about{flex-basis:calc(100% - 36px)}
    .buttons{width:100%}
    .buttons :global(.button){flex:1 1 auto}
  }
</style>
