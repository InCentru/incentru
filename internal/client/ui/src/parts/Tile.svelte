<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** A big button that goes somewhere or starts something: a picture, a title and one line. */
  let { href, onclick, disabled = false, title, line, picture, small = false }: {
    href?: string;
    onclick?: () => void;
    disabled?: boolean;
    title: string;
    line?: Snippet;
    picture: Snippet;
    small?: boolean;
  } = $props();
</script>

{#snippet inside()}
  {@render picture()}
  <span class="text">
    <span class="title">{title}</span>
    {#if line}<span class="line">{@render line()}</span>{/if}
  </span>
{/snippet}

{#if href}
  <a class={["tile", small && "small"]} {href}>{@render inside()}</a>
{:else}
  <button class={["tile", small && "small"]} type="button" {disabled} {onclick}>{@render inside()}</button>
{/if}

<style>
  .tile{display:flex;align-items:center;gap:12px;width:100%;min-height:var(--row);padding:6px 8px;border:0;border-bottom:1px solid var(--ln);background:none;color:var(--t1);text-align:left;text-decoration:none;cursor:pointer;transition:background var(--fast)}
  .tile:hover{background:var(--hov)}
  .tile:focus-visible{outline-offset:-2px}
  .tile:disabled{opacity:.6;cursor:default}
  .text{display:flex;flex-direction:column;min-width:0;overflow-wrap:anywhere}
  .title{font-weight:500}
  .line{display:flex;align-items:center;gap:6px;font-size:var(--f-2);color:var(--t3)}
</style>
