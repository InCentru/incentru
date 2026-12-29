<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import Dot from "./Dot.svelte";
  /** One line under the bar of a page, from edge to edge, about something that is so right now. */
  let { state = "warn", role, children, buttons }: { state?: "warn" | "none"; role?: "status" | "note"; children: Snippet; buttons?: Snippet } = $props();
</script>

<div class={["strip", state]} {role}>
  <Dot {state} />
  <p>{@render children()}</p>
  {@render buttons?.()}
</div>

<style>
  .strip{display:flex;flex-wrap:wrap;align-items:center;gap:4px 9px;min-height:38px;margin:calc(-1 * var(--gap)) calc(-1 * var(--gut)) 0;padding:5px 14px 5px var(--gut);border-bottom:1px solid var(--ln)}
  .strip + :global(.strip){margin-top:calc(-1 * var(--gap))}
  .warn{background:var(--wa-w)}
  p{flex:1 1 240px;min-width:0;overflow-wrap:anywhere}
  p :global(strong){font-weight:600}
</style>
