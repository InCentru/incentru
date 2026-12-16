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
  .tile{display:flex;align-items:center;gap:16px;width:100%;min-height:88px;padding:16px 20px;border:1px solid var(--border);border-radius:16px;background:var(--surface);color:var(--text);text-align:left;text-decoration:none;cursor:pointer;transition:background .12s,border-color .12s}
  .tile:hover{border-color:var(--border-strong);background:var(--tile-over)}
  .tile:disabled{opacity:.6;cursor:default}
  .text{display:flex;flex-direction:column;gap:2px;min-width:0;overflow-wrap:anywhere}
  .title{font-size:18px;font-weight:600;line-height:1.3}
  .line{display:flex;align-items:center;gap:8px;font-size:14px;color:var(--text-2)}
  .small{gap:12px;min-height:68px;padding:12px 16px;border-radius:14px;background:transparent}
  .small .title{font-size:16px;font-weight:500}
</style>
