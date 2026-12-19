<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import { onServer, serverApprovesOnly } from "../lib/target.svelte";
  import ServerBar from "./ServerBar.svelte";
  /** Every screen's title, with one plain line that says what the screen is for. */
  let { title, line, above, picture, children }: { title: string; line?: string; above?: string; picture?: Snippet; children?: Snippet } = $props();
</script>

<header>
  {@render picture?.()}
  <div class="words">
    {#if above}<p class="above">{above}</p>{/if}
    <h1 id="title" tabindex="-1">{title}</h1>
    {#if line}<p class="line">{line}</p>{/if}
  </div>
  {@render children?.()}
</header>
<!-- While only the approvals of a server are shown, the app draws the bar above every screen. -->
{#if onServer() && !serverApprovesOnly()}<ServerBar />{/if}

<style>
  header{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:16px 24px}
  .words{flex:1 1 320px;min-width:0;display:flex;flex-direction:column;gap:6px}
  h1{font-size:34px;font-weight:600;line-height:1.2;letter-spacing:-.01em;overflow-wrap:anywhere}
  .above{font-size:15px;color:var(--text-2)}
  .line{max-width:75ch;color:var(--text-2)}
  @media (max-width:640px){h1{font-size:27px}}
</style>
