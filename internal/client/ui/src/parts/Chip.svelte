<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** With href it goes to a part of the place; otherwise it turns a filter on and off. */
  let { label, on = false, href, onclick }: { label: string; on?: boolean; href?: string; onclick?: () => void } = $props();
</script>

{#if href}
  <a class="chip" class:on {href} aria-current={on ? "page" : undefined}>{label}</a>
{:else}
  <button class="chip" class:on type="button" aria-pressed={on} {onclick}>{label}</button>
{/if}

<style>
  .chip{display:inline-flex;align-items:center;height:44px;padding:0 18px;border:1px solid var(--border);border-radius:22px;background:transparent;color:var(--text-2);font-size:15px;font-weight:500;text-decoration:none;white-space:nowrap;cursor:pointer}
  .chip:hover{background:var(--surface-2);color:var(--text)}
  .on,.on:hover{border-color:var(--primary);background:var(--primary);color:var(--on-primary)}
</style>
