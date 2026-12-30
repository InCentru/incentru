<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** With href it goes to a part of the place; otherwise it turns a filter on and off. */
  let { label, n, on = false, href, onclick }: { label: string; /** How many things are there. */ n?: number; on?: boolean; href?: string; onclick?: () => void } = $props();
</script>

{#if href}
  <a class="chip" class:on {href} aria-current={on ? "page" : undefined}>{label}{#if n !== undefined}{" "}<span class="n">{n}</span>{/if}</a>
{:else}
  <button class="chip" class:on type="button" aria-pressed={on} {onclick}>{label}</button>
{/if}

<style>
  .chip{display:inline-flex;align-items:center;white-space:nowrap;text-decoration:none;cursor:pointer;transition:background var(--fast),color var(--fast)}
  button{min-height:var(--ctl-s);padding:3px 9px;border:0;border-radius:var(--r-s);background:var(--btn);color:var(--t1);font-size:12.5px;font-weight:500}
  button:hover{background:var(--btnh)}
  button.on{background:var(--sel);color:var(--acl)}
  a{height:var(--head);padding:0 6px;border-bottom:1.5px solid transparent;color:var(--t3)}
  a:hover{color:var(--t1)}
  .n{margin-left:5px;color:var(--t3);font-variant-numeric:tabular-nums}
  a.on{border-color:var(--t1);color:var(--t1)}
</style>
