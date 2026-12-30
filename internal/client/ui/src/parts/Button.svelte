<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** One primary button per card or step. With href it is a link that looks like a button. */
  let { kind = "secondary", size = "medium", href, away = false, disabled = false, type = "button", label, haspopup = false, expanded, controls, onclick, children }: {
    kind?: "primary" | "secondary" | "quiet";
    size?: "medium" | "small";
    href?: string;
    /** The link leaves the app: it opens in a tab of its own that learns nothing about this one. */
    away?: boolean;
    disabled?: boolean;
    type?: "button" | "submit";
    /** What it does in full, when its words alone don't say, such as in a list. */
    label?: string;
    haspopup?: boolean;
    expanded?: boolean;
    /** The id of the pane it opens. */
    controls?: string;
    onclick?: (e: MouseEvent) => void;
    children: Snippet;
  } = $props();
</script>

{#if href}
  <a class={["button", kind, size]} {href} target={away ? "_blank" : undefined} rel={away ? "noopener noreferrer" : undefined} aria-label={label} {onclick}>{@render children()}</a>
{:else}
  <button class={["button", kind, size]} {type} {disabled} aria-label={label} aria-haspopup={haspopup || undefined} aria-expanded={expanded} aria-controls={controls} {onclick}>{@render children()}</button>
{/if}

<style>
  .button{display:inline-flex;align-items:center;justify-content:center;gap:6px;min-height:var(--ctl);padding:4px 11px;border:0;border-radius:var(--r);background:var(--btn);color:var(--t1);font-size:var(--f);font-weight:500;line-height:1.3;text-align:center;text-decoration:none;cursor:pointer;transition:background var(--fast),color var(--fast),transform .07s}
  .button:hover{background:var(--btnh)}
  .button:active{transform:translateY(1px)}
  .small{min-height:var(--ctl-s);padding:3px 9px;border-radius:var(--r-s);font-size:12.5px}
  .primary{background:var(--ac);color:var(--acx)}
  .primary:hover{background:var(--ach)}
  .quiet{padding-inline:8px;background:none;color:var(--t2)}
  .quiet:hover{background:var(--btn);color:var(--t1)}
  .button:disabled{background:var(--btn);color:var(--t3);cursor:default;transform:none}
  .quiet:disabled{background:none}
</style>
