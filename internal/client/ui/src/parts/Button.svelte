<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** One primary button per card or step. With href it is a link that looks like a button. */
  let { kind = "secondary", size = "medium", href, disabled = false, type = "button", label, onclick, children }: {
    kind?: "primary" | "secondary" | "quiet";
    size?: "large" | "medium";
    href?: string;
    disabled?: boolean;
    type?: "button" | "submit";
    /** What it does in full, when its words alone don't say, such as in a list. */
    label?: string;
    onclick?: (e: MouseEvent) => void;
    children: Snippet;
  } = $props();
</script>

{#if href}
  <a class={["button", kind, size]} {href} aria-label={label} {onclick}>{@render children()}</a>
{:else}
  <button class={["button", kind, size]} {type} {disabled} aria-label={label} {onclick}>{@render children()}</button>
{/if}

<style>
  .button{display:inline-flex;align-items:center;justify-content:center;gap:10px;min-height:52px;padding:8px 24px;border:1px solid transparent;border-radius:12px;font-size:16px;font-weight:600;line-height:1.25;text-align:center;text-decoration:none;cursor:pointer;transition:background .12s,border-color .12s}
  .large{min-height:64px;padding:8px 32px;border-radius:14px;font-size:18px}
  .primary{background:var(--primary);color:var(--on-primary)}
  .primary:hover{background:var(--primary-over)}
  .secondary{border-color:var(--border-strong);background:transparent;font-weight:500}
  .secondary:hover{background:var(--surface-2)}
  .quiet{background:transparent;color:var(--text-2);font-weight:500}
  .quiet:hover{background:var(--surface-2);color:var(--text)}
  .button:disabled{opacity:.55;cursor:default}
</style>
